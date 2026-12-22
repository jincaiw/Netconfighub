package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/netconfighub/netconfighub/internal/apperr"
	"github.com/netconfighub/netconfighub/internal/model"
	"github.com/netconfighub/netconfighub/internal/repository"
)

// SFTPUploadService records inbound uploads and archives them through the
// shared ingest pipeline. Reception and archiving are deliberately separate:
// a completed transfer is recorded as "received" and only becomes a successful
// backup once the Git write and downstream side effects have completed.
type SFTPUploadService interface {
	// RecordReceived persists a received upload and its pending backup task.
	RecordReceived(ctx context.Context, upload ReceivedFile) (*model.SFTPUpload, error)
	ListByDevice(ctx context.Context, deviceID uint, offset, limit int) ([]model.SFTPUpload, int64, error)
	GetByID(ctx context.Context, id uint) (*model.SFTPUpload, error)
	// Retry re-queues a failed upload for archiving.
	Retry(ctx context.Context, uploadID uint) error
	// StartArchiveWorkers launches the bounded archive workers.
	StartArchiveWorkers(ctx context.Context)
	// Stop waits for in-flight archive work to finish.
	Stop(ctx context.Context) error
	// RecoverPending re-queues uploads left in received/archiving state.
	RecoverPending(ctx context.Context) (int, error)
}

// ReceivedFile is what the SFTP server hands over after a transfer completes.
type ReceivedFile struct {
	DeviceID       uint
	AccountID      uint
	StagingPath    string
	Bytes          int64
	Hash           string
	ClientFilename string
	RemoteAddr     string
	ReceivedAt     time.Time
}

// SFTPUploadDeps groups the archive pipeline dependencies.
type SFTPUploadDeps struct {
	UploadRepo     repository.SFTPUploadRepository
	DeviceRepo     repository.DeviceRepository
	BackupTaskRepo repository.BackupTaskRepository
	Ingest         ConfigIngestService
	Workers        int
	MaxRetries     int
	RetryDelay     time.Duration
}

type sftpUploadServiceImpl struct {
	uploadRepo     repository.SFTPUploadRepository
	deviceRepo     repository.DeviceRepository
	backupTaskRepo repository.BackupTaskRepository
	ingest         ConfigIngestService
	workers        int
	maxRetries     int
	retryDelay     time.Duration

	queue    chan uint
	stopOnce sync.Once
	stopCh   chan struct{}
	wg       sync.WaitGroup
	started  bool
	mu       sync.Mutex

	// A device can have multiple receipts pending, but its Git commits and
	// device state updates must be applied in order by one worker at a time.
	inflightMu sync.Mutex
	inflight   map[uint]struct{}
}

func NewSFTPUploadService(deps SFTPUploadDeps) SFTPUploadService {
	workers := deps.Workers
	if deps.RetryDelay <= 0 {
		deps.RetryDelay = 30 * time.Second
	}
	if workers <= 0 {
		workers = 2
	}
	maxRetries := deps.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}
	return &sftpUploadServiceImpl{
		uploadRepo:     deps.UploadRepo,
		deviceRepo:     deps.DeviceRepo,
		backupTaskRepo: deps.BackupTaskRepo,
		ingest:         deps.Ingest,
		workers:        workers,
		maxRetries:     maxRetries,
		retryDelay:     deps.RetryDelay,
		queue:          make(chan uint, workers*64),
		stopCh:         make(chan struct{}),
		inflight:       make(map[uint]struct{}),
	}
}

// RecordReceived stores the upload as received and creates the pending backup
// task. It never marks anything successful.
func (s *sftpUploadServiceImpl) RecordReceived(ctx context.Context, file ReceivedFile) (*model.SFTPUpload, error) {
	if file.DeviceID == 0 {
		return nil, fmt.Errorf("上传缺少设备归属")
	}
	if file.StagingPath == "" {
		return nil, fmt.Errorf("上传缺少暂存文件")
	}

	if file.ReceivedAt.IsZero() {
		file.ReceivedAt = time.Now()
	}
	task := &model.BackupTask{
		DeviceID:   file.DeviceID,
		Status:     model.BackupStatusPending,
		MaxRetries: s.maxRetries,
		Source:     model.BackupSourceSFTPPush,
	}
	upload := &model.SFTPUpload{
		DeviceID:       file.DeviceID,
		AccountID:      file.AccountID,
		Stage:          model.SFTPUploadStageReceived,
		ReceivedAt:     file.ReceivedAt,
		ReceivedBytes:  file.Bytes,
		ReceivedHash:   file.Hash,
		StoredPath:     file.StagingPath,
		ClientFilename: file.ClientFilename,
		RemoteAddr:     file.RemoteAddr,
	}
	if err := s.uploadRepo.CreateWithTask(ctx, upload, task); err != nil {
		return nil, fmt.Errorf("记录上传失败: %w", err)
	}

	s.enqueue(upload.ID)
	return upload, nil
}

func (s *sftpUploadServiceImpl) ListByDevice(ctx context.Context, deviceID uint, offset, limit int) ([]model.SFTPUpload, int64, error) {
	return s.uploadRepo.ListByDevice(ctx, deviceID, offset, limit)
}

func (s *sftpUploadServiceImpl) GetByID(ctx context.Context, id uint) (*model.SFTPUpload, error) {
	upload, err := s.uploadRepo.FindByID(ctx, id)
	if err != nil || upload == nil {
		return nil, fmt.Errorf("上传记录不存在")
	}
	return upload, nil
}

// Retry clears the failure and re-queues the upload for another archive attempt.
func (s *sftpUploadServiceImpl) Retry(ctx context.Context, uploadID uint) error {
	upload, err := s.uploadRepo.FindByID(ctx, uploadID)
	if err != nil || upload == nil {
		return apperr.Wrap(apperr.ErrUploadNotFound, "上传记录不存在")
	}
	if !upload.CanRetry() {
		return fmt.Errorf("仅归档失败的上传可重试")
	}
	affected, err := s.uploadRepo.UpdateStage(ctx, upload.ID,
		[]string{model.SFTPUploadStageFailed},
		map[string]interface{}{
			"stage":          model.SFTPUploadStageReceived,
			"retry_at":       nil,
			"error_type":     "",
			"failure_reason": "",
		})
	if err != nil {
		return fmt.Errorf("重置上传状态失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("上传记录状态已变化，无法重试")
	}

	s.enqueue(upload.ID)
	return nil
}

func (s *sftpUploadServiceImpl) StartArchiveWorkers(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.wg.Add(s.workers + 1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(max(100*time.Millisecond, min(time.Second, s.retryDelay)))
		defer ticker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := s.RecoverPending(ctx); err != nil && ctx.Err() == nil {
					log.Printf("SFTP 恢复扫描失败: %v", err)
				}
			}
		}
	}()

	for i := 0; i < s.workers; i++ {
		go s.worker(ctx, i)
	}
}

func (s *sftpUploadServiceImpl) worker(ctx context.Context, id int) {
	defer s.wg.Done()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ctx.Done():
			return
		case uploadID, ok := <-s.queue:
			if !ok {
				return
			}
			s.archive(ctx, uploadID)
		}
	}
}

func (s *sftpUploadServiceImpl) Stop(ctx context.Context) error {
	s.stopOnce.Do(func() {
		close(s.stopCh)
	})

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// RecoverPending re-queues uploads that were interrupted mid-flight.
func (s *sftpUploadServiceImpl) RecoverPending(ctx context.Context) (int, error) {
	uploads, err := s.uploadRepo.ListDue(ctx, time.Now(), cap(s.queue))
	if err != nil {
		return 0, fmt.Errorf("扫描待归档上传失败: %w", err)
	}
	queued := 0
	for _, upload := range uploads {
		if !s.enqueue(upload.ID) {
			break
		}
		queued++
	}
	return queued, nil
}

// A full queue leaves the record for the next recovery scan.
func (s *sftpUploadServiceImpl) enqueue(id uint) bool {
	select {
	case <-s.stopCh:
		return false
	case s.queue <- id:
		return true
	default:
		return false
	}
}

// archive moves one received upload through the shared ingest pipeline.
func (s *sftpUploadServiceImpl) archive(ctx context.Context, uploadID uint) {
	receipt, err := s.uploadRepo.FindByID(ctx, uploadID)
	if err != nil || receipt == nil || !s.claimInflight(receipt.DeviceID) {
		return
	}
	defer s.releaseInflight(receipt.DeviceID)
	// Re-read after taking the device slot. A duplicate queue entry may
	// have been processed while the worker was looking up its owner.
	upload, err := s.uploadRepo.FindByID(ctx, uploadID)
	if err != nil || upload == nil {
		return
	}
	if upload.Stage != model.SFTPUploadStageReceived && upload.Stage != model.SFTPUploadStageArchiving {
		return
	}
	if upload.RetryAt != nil && time.Now().Before(*upload.RetryAt) {
		return
	}

	blocked, superseded, err := s.uploadRepo.ArchiveOrder(ctx, upload, time.Now())
	if err != nil {
		log.Printf("检查 SFTP 归档顺序失败 [uploadID=%d]: %v", uploadID, err)
		return
	}
	if blocked {
		return
	} // the recovery scan picks this up after the older receipt
	// Move a fresh row into "archiving" so the stage reflects reality while the
	// Git write and downstream side effects run.
	if upload.Stage != model.SFTPUploadStageArchiving {
		claimed, err := s.uploadRepo.UpdateStage(ctx, uploadID,
			[]string{model.SFTPUploadStageReceived},
			map[string]interface{}{"stage": model.SFTPUploadStageArchiving, "retry_at": nil})
		if err != nil {
			log.Printf("SFTP 归档认领失败 [uploadID=%d]: %v", uploadID, err)
			return
		}
		if claimed == 0 {
			// Another process changed the row first.
			return
		}
	}

	if upload.BackupTaskID != nil {
		task, err := s.backupTaskRepo.FindByID(ctx, *upload.BackupTaskID)
		if err != nil {
			s.fail(ctx, upload, model.SFTPUploadErrorDB, err)
			return
		}
		if task.Status == model.BackupStatusSuccess && task.ConfigHash != "" {
			// The process exited after commit but before marking the upload.
			// Do not emit duplicate baseline comparisons, hooks or alerts.
			s.finishArchive(ctx, upload, task.ConfigHash)
			return
		}
		if superseded {
			s.skipSuperseded(ctx, upload)
			return
		}
		start := time.Now()
		task.StartedAt = &start
		task.Status = model.BackupStatusRunning
		task.FinishedAt = nil
		task.RetryAt = nil
		task.FailureReason = ""
		task.ErrorType = ""
		if err := s.backupTaskRepo.Update(ctx, task); err != nil {
			s.fail(ctx, upload, model.SFTPUploadErrorDB, err)
			return
		}
	}

	if superseded {
		s.skipSuperseded(ctx, upload)
		return
	}
	device, err := s.deviceRepo.FindByID(ctx, upload.DeviceID)
	if err != nil || device == nil {
		s.fail(ctx, upload, model.SFTPUploadErrorDB, fmt.Errorf("设备不存在"))
		return
	}

	if !device.Enabled || device.CollectionMode != model.CollectionModeSFTPPush {
		s.fail(ctx, upload, model.SFTPUploadErrorContent, fmt.Errorf("设备已禁用或不再使用 SFTP 上传"))
		return
	}
	content, err := os.ReadFile(upload.StoredPath)
	if err != nil {
		s.fail(ctx, upload, model.SFTPUploadErrorContent, fmt.Errorf("读取暂存文件失败: %w", err))
		return
	}
	if len(content) == 0 {
		s.fail(ctx, upload, model.SFTPUploadErrorContent, fmt.Errorf("暂存文件为空"))
		return
	}

	// Verify the bytes on disk still match what was received.
	sum := sha256.Sum256(content)
	if upload.ReceivedHash != "" && hex.EncodeToString(sum[:]) != upload.ReceivedHash {
		s.fail(ctx, upload, model.SFTPUploadErrorContent, fmt.Errorf("暂存文件哈希不匹配"))
		return
	}

	taskID := uint(0)
	if upload.BackupTaskID != nil {
		taskID = *upload.BackupTaskID
	}

	result, err := s.ingest.Ingest(ctx, IngestRequest{
		Device:   device,
		Content:  string(content),
		Source:   model.BackupSourceSFTPPush,
		TaskID:   taskID,
		UploadID: &upload.ID,
	})
	if err != nil {
		s.fail(ctx, upload, classifyIngestError(err), err)
		return
	}

	s.finishArchive(ctx, upload, result.ConfigHash)
}

func (s *sftpUploadServiceImpl) skipSuperseded(ctx context.Context, upload *model.SFTPUpload) {
	if err := s.uploadRepo.SkipSuperseded(ctx, upload, "已有更新的配置归档，已跳过旧上传并保留暂存文件"); err != nil {
		log.Printf("跳过旧上传失败 [uploadID=%d]: %v", upload.ID, err)
	}
}

func (s *sftpUploadServiceImpl) finishArchive(ctx context.Context, upload *model.SFTPUpload, hash string) {
	now := time.Now()
	if n, err := s.uploadRepo.UpdateStage(ctx, upload.ID,
		[]string{model.SFTPUploadStageArchiving},
		map[string]interface{}{
			"stage":          model.SFTPUploadStageArchived,
			"config_hash":    hash,
			"archived_at":    &now,
			"error_type":     "",
			"failure_reason": "",
		}); err != nil || n != 1 {
		log.Printf("SFTP 归档状态更新失败 [uploadID=%d]: %v", upload.ID, err)
		return
	}

	// The configuration now lives in Git; the staging copy is no longer needed.
	if err := os.Remove(upload.StoredPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("删除暂存文件失败 [path=%s]: %v", upload.StoredPath, err)
	}
}

// Only transient storage failures are retried automatically. Invalid
// content is left intact for an operator to inspect.
func (s *sftpUploadServiceImpl) fail(ctx context.Context, upload *model.SFTPUpload, errorType string, cause error) {
	if ctx.Err() != nil {
		return
	} // leave archiving rows recoverable on restart
	upload.RetryCount++
	upload.RetryAt = nil
	stage := model.SFTPUploadStageFailed
	if errorType != model.SFTPUploadErrorContent && upload.RetryCount < s.maxRetries {
		at := time.Now().UTC().Add(s.retryDelay)
		upload.RetryAt = &at
		stage = model.SFTPUploadStageReceived
	}
	s.markTaskFailed(ctx, upload, errorType, cause)
	if _, err := s.uploadRepo.UpdateStage(ctx, upload.ID, []string{model.SFTPUploadStageArchiving}, map[string]interface{}{
		"stage": stage, "error_type": errorType, "failure_reason": truncateReason(cause.Error()),
		"retry_count": upload.RetryCount, "retry_at": upload.RetryAt,
	}); err != nil {
		log.Printf("SFTP 归档失败状态写入失败 [uploadID=%d]: %v", upload.ID, err)
	}
	log.Printf("SFTP 归档失败 [uploadID=%d, deviceID=%d]: %v", upload.ID, upload.DeviceID, cause)
}

// claimInflight reserves the archive slot for one device.
func (s *sftpUploadServiceImpl) claimInflight(deviceID uint) bool {
	s.inflightMu.Lock()
	defer s.inflightMu.Unlock()
	if _, busy := s.inflight[deviceID]; busy {
		return false
	}
	s.inflight[deviceID] = struct{}{}
	return true
}

func (s *sftpUploadServiceImpl) releaseInflight(deviceID uint) {
	s.inflightMu.Lock()
	defer s.inflightMu.Unlock()
	delete(s.inflight, deviceID)
}

// markTaskFailed records the failure on the related backup task so task history
// reflects what actually happened.
func (s *sftpUploadServiceImpl) markTaskFailed(ctx context.Context, upload *model.SFTPUpload, errorType string, cause error) {
	if s.backupTaskRepo == nil || upload.BackupTaskID == nil {
		return
	}
	task, err := s.backupTaskRepo.FindByID(ctx, *upload.BackupTaskID)
	if err != nil || task == nil {
		return
	}
	now := time.Now()
	task.Status = model.BackupStatusFailed
	task.FinishedAt = &now
	task.RetryAt = upload.RetryAt
	task.RetryCount = upload.RetryCount
	if task.RetryAt != nil {
		task.Status = model.BackupStatusRetrying
		task.FinishedAt = nil
	}
	task.ErrorType = errorType
	task.FailureReason = truncateReason(cause.Error())
	if err := s.backupTaskRepo.Update(ctx, task); err != nil {
		log.Printf("更新归档任务失败 [taskID=%d]: %v", task.ID, err)
	}
	device, err := s.deviceRepo.FindByID(ctx, upload.DeviceID)
	if err == nil && device.CollectionMode == model.CollectionModeSFTPPush && (device.LastBackupAt == nil || !device.LastBackupAt.After(upload.ReceivedAt) || device.LastBackupStatus == string(model.BackupStatusRetrying)) {
		if err = s.deviceRepo.UpdateBackupState(ctx, upload.DeviceID, repository.BackupStateUpdate{Status: string(task.Status), At: &now, FailureReason: task.FailureReason, RetryCount: task.RetryCount}); err != nil {
			log.Printf("更新归档设备状态失败: %v", err)
		}
	}
}

func classifyIngestError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, apperr.ErrConfigEmpty) {
		return model.SFTPUploadErrorContent
	}
	msg := err.Error()
	switch {
	case errors.Is(err, apperr.ErrGitCommit), containsAny(msg, "Git", "git"):
		return model.SFTPUploadErrorGitCommit
	default:
		return model.SFTPUploadErrorDB
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if len(sub) > 0 && len(s) >= len(sub) {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
		}
	}
	return false
}

func truncateReason(reason string) string {
	const maxLen = 500
	if len(reason) <= maxLen {
		return reason
	}
	return strings.ToValidUTF8(reason[:maxLen], "")
}
