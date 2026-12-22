package scheduler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/netconfighub/netconfighub/internal/apperr"
	"github.com/netconfighub/netconfighub/internal/baseline"
	"github.com/netconfighub/netconfighub/internal/collector"
	"github.com/netconfighub/netconfighub/internal/config"
	"github.com/netconfighub/netconfighub/internal/crypto"
	"github.com/netconfighub/netconfighub/internal/gitstore"
	"github.com/netconfighub/netconfighub/internal/model"
	"github.com/netconfighub/netconfighub/internal/notifier"
	"github.com/netconfighub/netconfighub/internal/repository"
	"github.com/netconfighub/netconfighub/internal/service"
	"github.com/robfig/cron/v3"
)

type RetryConfig struct {
	MaxRetries int           `yaml:"max_retries"`
	RetryDelay time.Duration `yaml:"retry_delay"`
}

// backupJob is a queued unit of work. taskID == 0 means "create a new task";
// taskID > 0 means "retry this existing task in place" (no new row).
type backupJob struct {
	deviceID  uint
	taskID    uint
	automatic bool
}

type Scheduler struct {
	queueMu        sync.Mutex
	active         map[uint]struct{}
	wake           chan struct{}
	interval       func() time.Duration
	cron           *cron.Cron
	cfg            *config.SchedulerConfig
	deviceRepo     repository.DeviceRepository
	backupTaskRepo repository.BackupTaskRepository
	baselineRepo   repository.BaselineRepository
	deviationRepo  repository.DeviationRepository
	collector      *collector.UnifiedCollector
	gitStore       *gitstore.Store
	baselineEngine baseline.Engine
	alertService   service.AlertService
	auditService   service.AuditService
	notifier       notifier.Notifier
	hookService    service.HookService
	ingest         service.ConfigIngestService
	workerPoolSize int
	taskQueue      chan backupJob
	stopCh         chan struct{}
	stopOnce       sync.Once
	wg             sync.WaitGroup
	cancel         context.CancelFunc
	encryptionKey  string
	maxRetries     int
	retryDelay     time.Duration
	taskTimeout    time.Duration
}

// SchedulerDeps groups the scheduler's dependencies into a single parameter
// object; the previously unused db dependency is removed.
type SchedulerDeps struct {
	DefaultInterval func() time.Duration
	Cfg             *config.SchedulerConfig
	DeviceRepo      repository.DeviceRepository
	BackupTaskRepo  repository.BackupTaskRepository
	BaselineRepo    repository.BaselineRepository
	DeviationRepo   repository.DeviationRepository
	Collector       *collector.UnifiedCollector
	GitStore        *gitstore.Store
	BaselineEngine  baseline.Engine
	AlertService    service.AlertService
	Notifier        notifier.Notifier
	EncryptionKey   string
	HookService     service.HookService
	AuditService    service.AuditService
	// Ingest is the shared configuration ingest pipeline. When nil the
	// scheduler falls back to its legacy in-line write path (logged at startup)
	// so the change can be rolled out in steps.
	Ingest service.ConfigIngestService
}

func NewScheduler(deps SchedulerDeps) *Scheduler {
	cfg := deps.Cfg
	maxRetries := cfg.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}
	retryDelay, err := time.ParseDuration(cfg.RetryDelay)
	if err != nil || retryDelay <= 0 {
		retryDelay = 30 * time.Second
	}
	taskTimeout, err := time.ParseDuration(cfg.TaskTimeout)
	if err != nil || taskTimeout <= 0 {
		taskTimeout = 5 * time.Minute
	}
	if deps.Ingest == nil {
		// Rollout safety: without the shared ingest service the scheduler keeps
		// its legacy in-line path. That path now propagates Git failures too.
		log.Println("警告: 未注入 ConfigIngestService，调度器使用内置入库路径")
	}

	if deps.DefaultInterval == nil {
		deps.DefaultInterval = func() time.Duration { d, _ := config.BackupInterval(cfg.DefaultInterval); return d }
	}
	return &Scheduler{
		wake:           make(chan struct{}, 1),
		interval:       deps.DefaultInterval,
		cron:           cron.New(cron.WithSeconds()),
		cfg:            cfg,
		deviceRepo:     deps.DeviceRepo,
		backupTaskRepo: deps.BackupTaskRepo,
		baselineRepo:   deps.BaselineRepo,
		deviationRepo:  deps.DeviationRepo,
		collector:      deps.Collector,
		gitStore:       deps.GitStore,
		baselineEngine: deps.BaselineEngine,
		alertService:   deps.AlertService,
		auditService:   deps.AuditService,
		notifier:       deps.Notifier,
		hookService:    deps.HookService,
		ingest:         deps.Ingest,
		workerPoolSize: cfg.WorkerPoolSize,
		taskQueue:      make(chan backupJob, max(0, cfg.WorkerPoolSize*2)),
		stopCh:         make(chan struct{}),
		encryptionKey:  deps.EncryptionKey,
		maxRetries:     maxRetries,
		retryDelay:     retryDelay,
		taskTimeout:    taskTimeout,
	}
}

func (s *Scheduler) Start() error {
	if s.workerPoolSize < 1 || s.interval() < time.Second {
		return fmt.Errorf("无效的调度间隔或工作线程数")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel

	if s.backupTaskRepo != nil {
		// 只终结无法恢复的拉取任务，保留重试截止时间及 SFTP 归档队列。
		if n, err := s.backupTaskRepo.FinalizeStaleTasks(context.Background()); err != nil {
			log.Printf("归并遗留未完成任务失败: %v", err)
		} else if n > 0 {
			log.Printf("已归并遗留未完成任务 %d 条为 failed", n)
		}
		// 启动时同步清理一次（在开始服务前完成，避免高峰期大表写锁阻塞请求）。
		if deleted, err := s.backupTaskRepo.PruneHistory(context.Background(), s.cfg.HistoryRetentionDays, s.cfg.HistoryKeepSuccessPerDevice, s.cfg.HistoryKeepFailedPerDevice); err != nil {
			log.Printf("启动清理备份历史失败: %v", err)
		} else if deleted > 0 {
			log.Printf("已清理备份历史 %d 条（每设备保留最近 %d 条成功 + %d 条其它）", deleted, s.cfg.HistoryKeepSuccessPerDevice, s.cfg.HistoryKeepFailedPerDevice)
		}
		if _, err := s.cron.AddFunc("@daily", func() {
			if _, err := s.backupTaskRepo.PruneHistory(context.Background(), s.cfg.HistoryRetentionDays, s.cfg.HistoryKeepSuccessPerDevice, s.cfg.HistoryKeepFailedPerDevice); err != nil {
				log.Printf("每日清理备份历史失败: %v", err)
			}
		}); err != nil {
			log.Printf("注册每日清理任务失败: %v", err)
		}
	}

	for i := 0; i < s.workerPoolSize; i++ {
		s.wg.Add(1)
		go s.worker(ctx, i)
	}

	s.wg.Add(1)
	go s.scheduleLoop(ctx)
	s.cron.Start()
	return nil
}

// Stop signals all workers and the retry loop to exit and waits for them.
// The task queue is deliberately NOT closed: closing a channel while other
// goroutines can still send on it is a panic hazard. stopCh is closed once,
// so Stop is idempotent and safe to call concurrently with SubmitDevice.
func (s *Scheduler) Stop() {
	s.stopOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		close(s.stopCh)
	})
	<-s.cron.Stop().Done()
	s.wg.Wait()
}

// Wake coalesces changes to devices, policy and task deadlines.
func (s *Scheduler) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) enqueue(job backupJob) error {
	s.queueMu.Lock()
	defer s.queueMu.Unlock()
	select {
	case <-s.stopCh:
		return fmt.Errorf("调度器已停止")
	default:
	}
	if s.active == nil {
		s.active = make(map[uint]struct{})
	}
	if _, busy := s.active[job.deviceID]; busy {
		return fmt.Errorf("该设备已有排队或执行中的备份任务")
	}
	select {
	case s.taskQueue <- job:
		s.active[job.deviceID] = struct{}{}
		return nil
	default:
		return fmt.Errorf("备份队列已满，请稍后重试")
	}
}

func (s *Scheduler) SubmitDevice(deviceID uint) error {
	if s.deviceRepo != nil {
		device, err := s.deviceRepo.FindByID(context.Background(), deviceID)
		if err != nil || device == nil {
			return apperr.Wrap(apperr.ErrDeviceNotFound, "设备不存在")
		}
		if !device.IsPullable() {
			return apperr.Wrapf(apperr.ErrDeviceNotPullable, "设备 %s 使用 SFTP 上传模式，不支持平台主动拉取", device.Name)
		}
		if !device.Enabled {
			return fmt.Errorf("设备已禁用")
		}
		if device.LastBackupStatus == string(model.BackupStatusRetrying) {
			return fmt.Errorf("设备正在等待自动重试")
		}
	}
	return s.enqueue(backupJob{deviceID: deviceID})
}

func (s *Scheduler) SubmitGroup(groupID uint) error {
	if s.deviceRepo == nil {
		return fmt.Errorf("设备仓库未初始化")
	}
	devices, err := s.deviceRepo.FindByGroupID(context.Background(), groupID)
	if err != nil {
		return fmt.Errorf("查询分组设备失败")
	}
	if len(devices) == 0 {
		return apperr.Wrap(apperr.ErrGroupNoDevices, "分组下没有设备")
	}
	submitted, eligible := 0, 0
	for _, d := range devices {
		if !d.Enabled || !d.IsPullable() {
			continue
		}
		eligible++
		if d.LastBackupStatus != string(model.BackupStatusRetrying) && s.enqueue(backupJob{deviceID: d.ID}) == nil {
			submitted++
		}
	}
	if eligible == 0 {
		return fmt.Errorf("分组内没有启用的拉取设备")
	}
	if submitted != eligible {
		return fmt.Errorf("已提交 %d/%d 台设备，其余设备已有任务或队列已满", submitted, eligible)
	}
	return nil
}

func (s *Scheduler) worker(ctx context.Context, id int) {
	defer s.wg.Done()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ctx.Done():
			return
		case job, ok := <-s.taskQueue:
			if !ok {
				return
			}
			if job.taskID > 0 {
				s.retryExistingTask(ctx, job)
			} else {
				s.executeBackup(ctx, job.deviceID, job.automatic)
			}
			s.queueMu.Lock()
			delete(s.active, job.deviceID)
			s.queueMu.Unlock()
			s.Wake()
		}
	}
}

func (s *Scheduler) executeBackup(ctx context.Context, deviceID uint, automatic bool) {
	if s.deviceRepo == nil {
		log.Printf("deviceRepo 未初始化，跳过设备 %d", deviceID)
		return
	}

	device, err := s.deviceRepo.FindByID(ctx, deviceID)
	if err != nil {
		log.Printf("查询设备失败 [deviceID=%d]: %v", deviceID, err)
		return
	}

	if !device.IsPullable() || device.LastBackupStatus == string(model.BackupStatusRetrying) || (automatic && time.Now().Before(s.nextDue(*device))) {
		return
	}
	if !device.Enabled {
		now := time.Now()
		task := &model.BackupTask{
			DeviceID:   deviceID,
			Status:     model.BackupStatusSkipped,
			CreatedAt:  now,
			StartedAt:  &now,
			MaxRetries: s.maxRetries,
		}
		task.FinishedAt = &now
		task.FailureReason = "设备已禁用"
		task.ErrorType = "device_disabled"
		if s.backupTaskRepo != nil {
			if err := s.backupTaskRepo.Create(ctx, task); err != nil {
				log.Printf("创建跳过任务失败 [deviceID=%d]: %v", deviceID, err)
			}
		}
		log.Printf("设备已禁用，跳过备份 [deviceID=%d]", deviceID)
		return
	}

	now := time.Now()
	task := &model.BackupTask{
		DeviceID:   deviceID,
		Status:     model.BackupStatusRunning,
		CreatedAt:  now,
		StartedAt:  &now,
		MaxRetries: s.maxRetries,
	}
	if s.backupTaskRepo == nil {
		log.Printf("backupTaskRepo 未初始化，跳过设备 %d", deviceID)
		return
	}
	if err := s.backupTaskRepo.Create(ctx, task); err != nil {
		log.Printf("创建备份任务失败 [deviceID=%d]: %v", deviceID, err)
		return
	}

	s.runTask(ctx, task, device)
}

func (s *Scheduler) runTask(ctx context.Context, task *model.BackupTask, device *model.Device) {
	if s.collector == nil {
		s.handleBackupFailure(ctx, task, device, fmt.Errorf("采集器未初始化"))
		return
	}

	// Never present an encrypted credential to a device as a login attempt.
	if err := s.decryptDeviceCredentials(device); err != nil {
		s.handleBackupFailure(ctx, task, device, err)
		return
	}
	backupCtx, cancel := context.WithTimeout(ctx, s.taskTimeout)
	defer cancel()

	content, err := s.collector.CollectContext(backupCtx, device)
	// Finalize even if the shutdown context has already been cancelled.
	finishCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer stop()
	switch backupCtx.Err() {
	case context.DeadlineExceeded:
		s.handleTimeout(finishCtx, task, device)
	case context.Canceled:
		now := time.Now()
		task.Status = model.BackupStatusCancelled
		task.FinishedAt = &now
		task.FailureReason = "采集已取消"
		if err := s.backupTaskRepo.Update(finishCtx, task); err != nil {
			log.Printf("取消备份任务失败: %v", err)
		}
		if device.LastBackupStatus == string(model.BackupStatusRetrying) {
			_ = s.deviceRepo.UpdateBackupState(finishCtx, device.ID, repository.BackupStateUpdate{Status: string(task.Status), At: &now, FailureReason: task.FailureReason})
		}
	default:
		if err != nil {
			s.handleBackupFailure(finishCtx, task, device, err)
		} else {
			s.handleBackupSuccess(finishCtx, task, device, content)
		}
	}
}

// retryExistingTask re-runs an existing retrying task in place. It first claims
// the task via an atomic conditional update so a task is never executed
// concurrently, and it never creates a new row (bounded retries).
func (s *Scheduler) retryExistingTask(ctx context.Context, job backupJob) {
	if s.backupTaskRepo == nil {
		return
	}
	claimed, err := s.backupTaskRepo.ClaimRetryingTask(ctx, job.taskID)
	if err != nil {
		log.Printf("认领重试任务失败 [taskID=%d]: %v", job.taskID, err)
		return
	}
	if !claimed {
		return
	}
	task, err := s.backupTaskRepo.FindByID(ctx, job.taskID)
	if err != nil {
		log.Printf("查询重试任务失败 [taskID=%d]: %v", job.taskID, err)
		return
	}
	if s.deviceRepo == nil {
		return
	}
	device, err := s.deviceRepo.FindByID(ctx, task.DeviceID)
	if err != nil || device == nil {
		now := time.Now()
		task.Status = model.BackupStatusFailed
		task.ErrorType = "device_not_found"
		task.FailureReason = "设备不存在"
		task.FinishedAt = &now
		_ = s.backupTaskRepo.Update(ctx, task)
		return
	}
	if !device.Enabled || !device.IsPullable() {
		now := time.Now()
		task.Status = model.BackupStatusSkipped
		task.FinishedAt = &now
		task.ErrorType = "device_disabled"
		task.FailureReason = "设备已禁用"
		if !device.IsPullable() {
			task.ErrorType = "device_not_pullable"
			task.FailureReason = "设备已改为 SFTP 上传模式"
		}
		_ = s.backupTaskRepo.Update(ctx, task)
		if device.LastBackupStatus == string(model.BackupStatusRetrying) {
			_ = s.deviceRepo.UpdateBackupState(ctx, device.ID, repository.BackupStateUpdate{Status: string(task.Status), At: &now, FailureReason: task.FailureReason})
		}
		return
	}
	s.runTask(ctx, task, device)
}

func (s *Scheduler) handleBackupSuccess(ctx context.Context, task *model.BackupTask, device *model.Device, configContent string) {
	if s.ingest != nil {
		result, err := s.ingest.Ingest(ctx, service.IngestRequest{
			Device:  device,
			Content: configContent,
			Source:  service.IngestSourcePull,
			TaskID:  task.ID,
		})
		if err != nil {
			// A failed Git write (or a failed state update) must never be reported
			// as a successful backup: route it through the failure path.
			log.Printf("配置入库失败 [device=%s]: %v", device.Name, err)
			s.handleBackupFailure(ctx, task, device, err)
			return
		}
		log.Printf("备份成功 [device=%s, configHash=%s, changed=%t]", device.Name, result.ConfigHash, result.Changed)
		return
	}

	s.handleBackupSuccessLegacy(ctx, task, device, configContent)
}

// handleBackupSuccessLegacy keeps the pre-ingest behaviour for callers that did
// not inject a ConfigIngestService. It is only reachable when SchedulerDeps.Ingest
// is nil; the Git write failure is now propagated instead of only logged.
func (s *Scheduler) handleBackupSuccessLegacy(ctx context.Context, task *model.BackupTask, device *model.Device, configContent string) {
	now := time.Now()

	if s.gitStore != nil {
		vendor, name := device.ConfigLocation()
		if _, err := s.gitStore.WriteConfig(vendor, name, configContent); err != nil {
			log.Printf("写入 Git 存储失败 [device=%s]: %v", device.Name, err)
			s.handleBackupFailure(ctx, task, device, fmt.Errorf("写入 Git 存储失败: %w", err))
			return
		}
	}

	if s.baselineEngine != nil && s.baselineRepo != nil {
		b := s.findBaselineForDevice(ctx, device)
		if b != nil {
			result, err := s.baselineEngine.Compare(ctx, b.Content, configContent, b.ID)
			if err != nil {
				log.Printf("基线比对失败 [deviceID=%d]: %v", device.ID, err)
			} else if result != nil && result.HasDeviation {
				log.Printf("检测到配置偏差 [deviceID=%d]: added=%d, removed=%d", device.ID, result.AddedLines, result.RemovedLines)
				if s.deviationRepo != nil {
					deviation := &model.Deviation{
						BackupTaskID: task.ID,
						BaselineID:   b.ID,
						DiffContent:  result.DiffContent,
						DetectedAt:   now,
					}
					if err := s.deviationRepo.Create(ctx, deviation); err != nil {
						log.Printf("创建偏差记录失败 [deviceID=%d]: %v", device.ID, err)
					}
				}
				if s.alertService != nil {
					alert := &model.Alert{
						Type:       "baseline_deviation",
						DeviceID:   &device.ID,
						DeviceName: device.Name,
						Title:      fmt.Sprintf("设备 %s 检测到配置偏差", device.Name),
						Message:    fmt.Sprintf("新增 %d 行，删除 %d 行", result.AddedLines, result.RemovedLines),
						Severity:   "warning",
					}
					if err := s.alertService.Create(ctx, alert); err != nil {
						log.Printf("创建告警失败 [deviceID=%d]: %v", device.ID, err)
					}
				}
				if s.notifier != nil {
					subject := fmt.Sprintf("NetConfigHub 告警: 设备 %s 配置偏差", device.Name)
					body := fmt.Sprintf("设备 %s 检测到配置偏差: 新增 %d 行，删除 %d 行", device.Name, result.AddedLines, result.RemovedLines)
					if err := s.notifier.Send(ctx, subject, body); err != nil {
						log.Printf("发送通知失败 [deviceID=%d]: %v", device.ID, err)
					}
				}
				if s.hookService != nil {
					s.hookService.ExecuteHooks(ctx, "baseline_deviation", map[string]interface{}{
						"event":         "baseline_deviation",
						"device_id":     device.ID,
						"device_name":   device.Name,
						"added_lines":   result.AddedLines,
						"removed_lines": result.RemovedLines,
						"timestamp":     now.Format(time.RFC3339),
					})
				}
				if s.auditService != nil {
					s.auditService.Log(ctx, 0, "system", "baseline_deviation", "device", device.ID,
						fmt.Sprintf("设备 %s 检测到配置偏差: 新增 %d 行，删除 %d 行", device.Name, result.AddedLines, result.RemovedLines), "")
				}
			}
		}
	}

	hash := sha256.Sum256([]byte(configContent))
	configHash := hex.EncodeToString(hash[:])

	task.Status = model.BackupStatusSuccess
	task.ConfigHash = configHash
	finishedAt := time.Now()
	task.FinishedAt = &finishedAt
	if err := s.backupTaskRepo.Update(ctx, task); err != nil {
		log.Printf("更新备份任务失败 [taskID=%d]: %v", task.ID, err)
	}

	// Partial update by ID: the in-memory device holds decrypted credentials, so
	// writing the whole row would persist plaintext or double-encrypt them.
	if err := s.deviceRepo.UpdateBackupState(ctx, device.ID, repository.BackupStateUpdate{
		Status:        string(model.BackupStatusSuccess),
		At:            &now,
		FailureReason: "",
		RetryCount:    0,
	}); err != nil {
		log.Printf("更新设备状态失败 [deviceID=%d]: %v", device.ID, err)
	}

	if s.hookService != nil {
		s.hookService.ExecuteHooks(ctx, "backup_success", map[string]interface{}{
			"event":       "backup_success",
			"device_id":   device.ID,
			"device_name": device.Name,
			"timestamp":   now.Format(time.RFC3339),
		})
	}

	if s.auditService != nil {
		s.auditService.Log(ctx, 0, "system", "backup_success", "device", device.ID,
			fmt.Sprintf("设备 %s 备份成功", device.Name), "")
	}
}

func (s *Scheduler) handleBackupFailure(ctx context.Context, task *model.BackupTask, device *model.Device, backupErr error) {
	now := time.Now()

	errorType := classifyError(backupErr)

	task.RetryCount = task.RetryCount + 1
	task.ErrorType = errorType
	task.FailureReason = backupErr.Error()

	task.FinishedAt = &now
	task.RetryAt = nil
	requiresConfig := errors.Is(backupErr, apperr.ErrSSHHostKey) || errors.Is(backupErr, apperr.ErrCredentialDecrypt)
	if task.RetryCount < task.MaxRetries && !requiresConfig {
		task.Status = model.BackupStatusRetrying
		retryAt := now.Add(s.retryDelay).UTC()
		task.RetryAt = &retryAt
		task.FinishedAt = nil
	} else if errors.Is(backupErr, apperr.ErrCommandTimeout) || errors.Is(backupErr, apperr.ErrConnectTimeout) || errors.Is(backupErr, apperr.ErrPromptTimeout) {
		task.Status = model.BackupStatusTimeout
	} else {
		task.Status = model.BackupStatusFailed
	}
	if err := s.backupTaskRepo.Update(ctx, task); err != nil {
		log.Printf("更新备份任务失败 [taskID=%d]: %v", task.ID, err)
	}

	// Partial update by ID instead of Save(device) + encryptDeviceCredentials:
	// the in-memory device holds decrypted credentials.
	if err := s.deviceRepo.UpdateBackupState(ctx, device.ID, repository.BackupStateUpdate{
		Status:        string(task.Status),
		At:            &now,
		FailureReason: backupErr.Error(),
		RetryCount:    task.RetryCount,
	}); err != nil {
		log.Printf("更新设备状态失败 [deviceID=%d]: %v", device.ID, err)
	}

	if task.Status == model.BackupStatusFailed || task.Status == model.BackupStatusTimeout {
		if s.alertService != nil {
			alert := &model.Alert{
				Type:       "backup_failed",
				DeviceID:   &device.ID,
				DeviceName: device.Name,
				Title:      fmt.Sprintf("设备 %s 备份失败", device.Name),
				Message:    fmt.Sprintf("错误类型: %s, 原因: %s", errorType, backupErr.Error()),
				Severity:   "error",
			}
			if task.Status == model.BackupStatusTimeout {
				alert.Type = "backup_timeout"
				alert.Title = fmt.Sprintf("设备 %s 备份超时", device.Name)
				alert.Severity = "warning"
			}
			if err := s.alertService.Create(ctx, alert); err != nil {
				log.Printf("创建告警失败 [deviceID=%d]: %v", device.ID, err)
			}
		}

		if s.notifier != nil {
			subject := fmt.Sprintf("NetConfigHub 告警: 设备 %s 备份失败", device.Name)
			body := fmt.Sprintf("设备 %s 备份失败: %s", device.Name, backupErr.Error())
			if err := s.notifier.Send(ctx, subject, body); err != nil {
				log.Printf("发送通知失败 [deviceID=%d]: %v", device.ID, err)
			}
		}

		if s.hookService != nil {
			s.hookService.ExecuteHooks(ctx, "backup_failed", map[string]interface{}{
				"event":       "backup_failed",
				"device_id":   device.ID,
				"device_name": device.Name,
				"error":       backupErr.Error(),
				"error_type":  errorType,
				"timestamp":   now.Format(time.RFC3339),
			})
		}

		if s.auditService != nil {
			s.auditService.Log(ctx, 0, "system", "backup_failed", "device", device.ID,
				fmt.Sprintf("设备 %s 备份失败: [%s] %s", device.Name, errorType, backupErr.Error()), "")
		}
	}
}

func (s *Scheduler) handleTimeout(ctx context.Context, task *model.BackupTask, device *model.Device) {
	s.handleBackupFailure(ctx, task, device, apperr.Wrapf(apperr.ErrCommandTimeout, "采集超时，已超过 %v", s.taskTimeout))
}

// classifyError maps an error to the stable error_type string persisted in the
// backup task and surfaced in alerts. Typed sentinel errors are matched first;
// the legacy text matching is retained as a fallback for untyped errors so the
// mapping (and existing behaviour) is preserved byte-for-byte.
func classifyError(err error) string {
	switch {
	case errors.Is(err, apperr.ErrCredentialDecrypt):
		return "credential_decrypt"
	case errors.Is(err, apperr.ErrSSHHostKey):
		return "ssh_host_key"
	case errors.Is(err, apperr.ErrConnectFailed):
		return "connect_failed"
	case errors.Is(err, apperr.ErrConnectTimeout):
		return "connect_timeout"
	case errors.Is(err, apperr.ErrAuthFailed):
		return "auth_failed"
	case errors.Is(err, apperr.ErrPromptTimeout):
		return "prompt_timeout"
	case errors.Is(err, apperr.ErrCommandRejected):
		return "command_rejected"
	case errors.Is(err, apperr.ErrCommandTimeout):
		return "command_timeout"
	case errors.Is(err, apperr.ErrModelNotFound):
		return "model_not_found"
	case errors.Is(err, apperr.ErrGitCommit):
		return "git_commit_failed"
	case errors.Is(err, apperr.ErrConfigEmpty):
		return "config_empty"
	}

	msg := err.Error()
	switch {
	case strings.Contains(msg, "连接超时") || strings.Contains(msg, "连接失败"):
		return "connect_timeout"
	case strings.Contains(msg, "认证失败") || strings.Contains(msg, "password"):
		return "auth_failed"
	case strings.Contains(msg, "提示符超时") || strings.Contains(msg, "prompt"):
		return "prompt_timeout"
	case strings.Contains(msg, "命令执行超时") || strings.Contains(msg, "超时"):
		return "command_timeout"
	case strings.Contains(msg, "模型不存在") || strings.Contains(msg, "厂商"):
		return "model_not_found"
	case strings.Contains(msg, "Git"):
		return "git_commit_failed"
	case strings.Contains(msg, "配置为空"):
		return "config_empty"
	default:
		return "unknown_error"
	}
}

// A single timer follows the nearest device or retry deadline. Re-evaluate
// after edits/completions, and at least once per minute for clock adjustments.
func (s *Scheduler) scheduleLoop(ctx context.Context) {
	defer s.wg.Done()
	for ctx.Err() == nil {
		now := time.Now()
		next := s.scheduleNext(ctx, now)
		timer := time.NewTimer(max(50*time.Millisecond, time.Until(next)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-s.wake:
			timer.Stop()
			// Batch worker completions and bulk imports.
			select {
			case <-ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		case <-timer.C:
		}
	}
}

func (s *Scheduler) nextDue(d model.Device) time.Time {
	delay, err := config.BackupInterval(d.BackupInterval)
	if err != nil {
		delay = s.interval()
	}
	start := d.CreatedAt
	if d.LastBackupAt != nil {
		start = *d.LastBackupAt
	}
	return start.Add(delay)
}

func (s *Scheduler) scheduleNext(ctx context.Context, now time.Time) time.Time {
	next := now.Add(time.Minute)
	submit := func(due time.Time, job backupJob) {
		if !due.After(now) {
			if err := s.enqueue(job); err == nil {
				return
			}
			due = now.Add(time.Second)
		}
		if due.Before(next) {
			next = due
		}
	}
	if s.backupTaskRepo != nil {
		tasks, err := s.backupTaskRepo.FindRetryableTasks(ctx, 500)
		if err != nil {
			log.Printf("查询重试任务失败: %v", err)
		}
		for _, task := range tasks {
			due := now
			if task.RetryAt != nil {
				due = *task.RetryAt
			} else if task.FinishedAt != nil {
				due = task.FinishedAt.Add(s.retryDelay)
			}
			submit(due, backupJob{deviceID: task.DeviceID, taskID: task.ID})
		}
	}
	if s.deviceRepo == nil {
		return next
	}
	const batch = 500
	var after uint
	for ctx.Err() == nil {
		devices, err := s.deviceRepo.ListSchedules(ctx, after, batch)
		if err != nil {
			log.Printf("查询设备调度计划失败: %v", err)
			break
		}
		for _, d := range devices {
			if d.LastBackupStatus != string(model.BackupStatusRetrying) {
				submit(s.nextDue(d), backupJob{deviceID: d.ID, automatic: true})
			}
			after = d.ID
		}
		if len(devices) < batch {
			break
		}
	}
	return next
}

func (s *Scheduler) findBaselineForDevice(ctx context.Context, device *model.Device) *model.Baseline {
	baselines, err := s.baselineRepo.FindByDeviceID(ctx, device.ID)
	if err == nil && len(baselines) > 0 {
		return &baselines[0]
	}
	if device.GroupID != nil {
		groupBaselines, err := s.baselineRepo.FindByGroupID(ctx, *device.GroupID)
		if err == nil && len(groupBaselines) > 0 {
			return &groupBaselines[0]
		}
	}
	return nil
}

func (s *Scheduler) AddCronJob(spec string, cmd func()) error {
	_, err := s.cron.AddFunc(spec, cmd)
	if err != nil {
		return fmt.Errorf("添加 cron 任务失败 [%s]: %w", spec, err)
	}
	return nil
}

func (s *Scheduler) decryptDeviceCredentials(device *model.Device) error {
	for _, field := range []*string{&device.Password, &device.SSHKey, &device.EnablePassword} {
		if *field == "" {
			continue
		}
		decoded, err := crypto.Decrypt(*field, s.encryptionKey)
		if err != nil {
			return apperr.WrapCause(apperr.ErrCredentialDecrypt, err, "设备凭据解密失败，请核对 NCH_ENCRYPTION_KEY 或重新保存凭据")
		}
		*field = decoded
	}
	return nil
}
