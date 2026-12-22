package repository

import (
	"context"
	"time"

	"github.com/netconfighub/netconfighub/internal/model"
	"gorm.io/gorm"
)

type sftpUploadRepoImpl struct {
	db *gorm.DB
}

func NewSFTPUploadRepository(db *gorm.DB) SFTPUploadRepository {
	return &sftpUploadRepoImpl{db: db}
}

func (r *sftpUploadRepoImpl) Create(ctx context.Context, upload *model.SFTPUpload) error {
	return r.db.WithContext(ctx).Create(upload).Error
}

// Record both halves in one transaction. A crash cannot leave an orphan
// SFTP task which would never be picked up by the pull scheduler.
func (r *sftpUploadRepoImpl) CreateWithTask(ctx context.Context, upload *model.SFTPUpload, task *model.BackupTask) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(task).Error; err != nil {
			return err
		}
		upload.BackupTaskID = &task.ID
		return tx.Create(upload).Error
	})
}

// One transfer per device is permitted. The receipt ID is the durable order
// even when several receipts share a timestamp or the system clock moves.
func (r *sftpUploadRepoImpl) ArchiveOrder(ctx context.Context, upload *model.SFTPUpload, now time.Time) (blocked, superseded bool, err error) {
	db := r.db.WithContext(ctx)
	var count int64
	err = db.Model(&model.SFTPUpload{}).Where("device_id = ? AND id < ? AND stage IN ?", upload.DeviceID, upload.ID, []string{model.SFTPUploadStageReceived, model.SFTPUploadStageArchiving}).
		Where("retry_at IS NULL OR retry_at <= ?", now.UTC()).Count(&count).Error
	if err != nil || count > 0 {
		return count > 0, false, err
	}
	err = db.Model(&model.SFTPUpload{}).Where("device_id = ? AND id > ?", upload.DeviceID, upload.ID).
		Where("stage = ? OR EXISTS (SELECT 1 FROM backup_tasks WHERE id = sftp_uploads.backup_task_id AND status = ?)", model.SFTPUploadStageArchived, model.BackupStatusSuccess).
		Count(&count).Error
	return false, count > 0, err
}

func (r *sftpUploadRepoImpl) SkipSuperseded(ctx context.Context, upload *model.SFTPUpload, reason string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.SFTPUpload{}).Where("id = ? AND stage = ?", upload.ID, model.SFTPUploadStageArchiving).Updates(map[string]any{
			"stage": model.SFTPUploadStageRejected, "retry_at": nil, "error_type": "superseded", "failure_reason": reason})
		if res.Error != nil || res.RowsAffected == 0 || upload.BackupTaskID == nil {
			return res.Error
		}
		return tx.Model(&model.BackupTask{}).Where("id = ? AND status <> ?", *upload.BackupTaskID, model.BackupStatusSuccess).
			Updates(map[string]any{"status": model.BackupStatusSkipped, "finished_at": time.Now(), "retry_at": nil, "error_type": "superseded", "failure_reason": reason}).Error
	})
}

func (r *sftpUploadRepoImpl) FindByID(ctx context.Context, id uint) (*model.SFTPUpload, error) {
	var upload model.SFTPUpload
	if err := r.db.WithContext(ctx).First(&upload, id).Error; err != nil {
		return nil, err
	}
	return &upload, nil
}

func (r *sftpUploadRepoImpl) ListByDevice(ctx context.Context, deviceID uint, offset, limit int) ([]model.SFTPUpload, int64, error) {
	var uploads []model.SFTPUpload
	var total int64

	countQuery := r.db.WithContext(ctx).Model(&model.SFTPUpload{}).Where("device_id = ?", deviceID)
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	findQuery := r.db.WithContext(ctx).Model(&model.SFTPUpload{}).Where("device_id = ?", deviceID)
	if err := findQuery.Order(newestFirst(r.db, "received_at")).Offset(offset).Limit(limit).Find(&uploads).Error; err != nil {
		return nil, 0, err
	}

	return uploads, total, nil
}

func (r *sftpUploadRepoImpl) ListByStage(ctx context.Context, stages []string, limit int) ([]model.SFTPUpload, error) {
	if len(stages) == 0 {
		return nil, nil
	}
	query := r.db.WithContext(ctx).Where("stage IN ?", stages).Order("id ASC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	var uploads []model.SFTPUpload
	if err := query.Find(&uploads).Error; err != nil {
		return nil, err
	}
	return uploads, nil
}

// UpdateStage applies updates only when the row is still in one of fromStages.
// The returned count lets callers detect that another archiver already moved
// the row, so the same upload is never archived twice.
func (r *sftpUploadRepoImpl) UpdateStage(ctx context.Context, id uint, fromStages []string, updates map[string]interface{}) (int64, error) {
	if len(fromStages) == 0 {
		return 0, nil
	}
	result := r.db.WithContext(ctx).Model(&model.SFTPUpload{}).
		Where("id = ? AND stage IN ?", id, fromStages).
		Updates(updates)
	return result.RowsAffected, result.Error
}

func (r *sftpUploadRepoImpl) IncrementRetry(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Model(&model.SFTPUpload{}).
		Where("id = ?", id).
		UpdateColumn("retry_count", gorm.Expr("retry_count + 1")).Error
}

// ListDue is bounded and excludes delayed retries so they cannot starve a
// fresh upload. Recovery scans run throughout the service lifetime.
func (r *sftpUploadRepoImpl) ListDue(ctx context.Context, now time.Time, limit int) ([]model.SFTPUpload, error) {
	var rows []model.SFTPUpload
	err := r.db.WithContext(ctx).Select("id").
		Where("stage IN ?", []string{model.SFTPUploadStageReceived, model.SFTPUploadStageArchiving}).
		Where("retry_at IS NULL OR retry_at <= ?", now.UTC()).
		Order("id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}
