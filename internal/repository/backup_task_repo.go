package repository

import (
	"context"
	"time"

	"github.com/netconfighub/netconfighub/internal/model"
	"gorm.io/gorm"
)

type backupTaskRepoImpl struct {
	db *gorm.DB
}

func NewBackupTaskRepository(db *gorm.DB) BackupTaskRepository {
	return &backupTaskRepoImpl{db: db}
}

func (r *backupTaskRepoImpl) Create(ctx context.Context, task *model.BackupTask) error {
	return r.db.WithContext(ctx).Create(task).Error
}

func (r *backupTaskRepoImpl) FindByID(ctx context.Context, id uint) (*model.BackupTask, error) {
	var task model.BackupTask
	if err := r.db.WithContext(ctx).Preload("Device").First(&task, id).Error; err != nil {
		return nil, err
	}
	return &task, nil
}

func (r *backupTaskRepoImpl) List(ctx context.Context, deviceID *uint, status *model.BackupStatus, offset, limit int) ([]model.BackupTask, int64, error) {
	var tasks []model.BackupTask
	var total int64

	countQuery := r.db.WithContext(ctx).Model(&model.BackupTask{})
	if deviceID != nil {
		countQuery = countQuery.Where("device_id = ?", *deviceID)
	}
	if status != nil {
		countQuery = countQuery.Where("status = ?", *status)
	}
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	findQuery := r.db.WithContext(ctx).Model(&model.BackupTask{})
	if deviceID != nil {
		findQuery = findQuery.Where("device_id = ?", *deviceID)
	}
	if status != nil {
		findQuery = findQuery.Where("status = ?", *status)
	}
	if err := findQuery.Preload("Device").Offset(offset).Limit(limit).Order(newestFirst(r.db, "created_at")).Find(&tasks).Error; err != nil {
		return nil, 0, err
	}
	fillDeviceName(tasks)

	return tasks, total, nil
}

func (r *backupTaskRepoImpl) Update(ctx context.Context, task *model.BackupTask) error {
	return r.db.WithContext(ctx).Omit("Device").Save(task).Error
}

func (r *backupTaskRepoImpl) UpdateStatus(ctx context.Context, id uint, status model.BackupStatus, failureReason string, errorType string) error {
	updates := map[string]interface{}{
		"status": status,
	}
	if failureReason != "" {
		updates["failure_reason"] = failureReason
	}
	if errorType != "" {
		updates["error_type"] = errorType
	}
	return r.db.WithContext(ctx).Model(&model.BackupTask{}).Where("id = ?", id).Updates(updates).Error
}

func (r *backupTaskRepoImpl) FindByStatus(ctx context.Context, status model.BackupStatus) ([]model.BackupTask, error) {
	var tasks []model.BackupTask
	if err := r.db.WithContext(ctx).Where("status = ?", status).Find(&tasks).Error; err != nil {
		return nil, err
	}
	return tasks, nil
}

func fillDeviceName(tasks []model.BackupTask) {
	for i := range tasks {
		if tasks[i].Device.Name != "" {
			tasks[i].DeviceName = tasks[i].Device.Name
		}
	}
}

// FindRetryableTasks returns up to limit retrying tasks that still have retries
// left, oldest first. Bounding the query prevents the retry loop from loading
// the entire history into memory on every tick.
func (r *backupTaskRepoImpl) FindRetryableTasks(ctx context.Context, limit int) ([]model.BackupTask, error) {
	var tasks []model.BackupTask
	q := r.db.WithContext(ctx).Where("status = ? AND source = ? AND retry_count < max_retries", model.BackupStatusRetrying, model.BackupSourcePull).Order("retry_at ASC, id ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	if err := q.Find(&tasks).Error; err != nil {
		return nil, err
	}
	return tasks, nil
}

// ClaimRetryingTask atomically transitions a retrying task to running. It returns
// true only when this caller won the claim, making retry execution idempotent and
// preventing duplicate concurrent retries of the same task.
func (r *backupTaskRepoImpl) ClaimRetryingTask(ctx context.Context, id uint) (bool, error) {
	now := time.Now()
	res := r.db.WithContext(ctx).Model(&model.BackupTask{}).
		Where("id = ? AND status = ? AND retry_count < max_retries AND source = ?", id, model.BackupStatusRetrying, model.BackupSourcePull).
		Where("retry_at IS NULL OR retry_at <= ?", now.UTC()).
		Updates(map[string]interface{}{
			"status":      model.BackupStatusRunning,
			"started_at":  now,
			"finished_at": nil,
			"retry_at":    nil,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *backupTaskRepoImpl) ListSince(ctx context.Context, since time.Time, limit int) ([]model.BackupTask, error) {
	var tasks []model.BackupTask
	q := r.db.WithContext(ctx).Order(newestFirst(r.db, "created_at"))
	q = q.Where(instantColumn(r.db, "created_at")+" >= ?", instantValue(r.db, since))
	if limit > 0 {
		q = q.Limit(limit)
	}
	if err := q.Preload("Device").Find(&tasks).Error; err != nil {
		return nil, err
	}
	fillDeviceName(tasks)
	return tasks, nil
}

// Summary streams only the three required columns. The SQL lower bound is
// deliberately conservative for old records written with mixed UTC offsets.
// Go applies exact nanosecond boundaries and each day's real DST offset.
func (r *backupTaskRepoImpl) Summary(ctx context.Context, now time.Time) ([]model.BackupDay, error) {
	const count = 30
	loc := now.Location()
	// Generate Gregorian labels independently of local clock transitions.
	// A local midnight can be skipped or mapped to the previous day.
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start := today.AddDate(0, 0, 1-count)
	days := make([]model.BackupDay, count)
	index := make(map[string]int, count)
	for i := range days {
		days[i].Date = start.AddDate(0, 0, i).Format(time.DateOnly)
		index[days[i].Date] = i
	}
	lower := start.Add(-36 * time.Hour)
	rows, err := r.db.WithContext(ctx).Model(&model.BackupTask{}).
		Select("status, finished_at, created_at").
		Where("status IN ?", []model.BackupStatus{model.BackupStatusSuccess, model.BackupStatusFailed, model.BackupStatusTimeout}).
		Where("finished_at >= ? OR (finished_at IS NULL AND created_at >= ?)", lower, lower).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status model.BackupStatus
		var finished *time.Time
		var at time.Time
		if err := rows.Scan(&status, &finished, &at); err != nil {
			return nil, err
		}
		if finished != nil {
			at = *finished
		}
		if at.After(now) {
			continue
		}
		if i, ok := index[at.In(loc).Format(time.DateOnly)]; ok {
			if status == model.BackupStatusSuccess {
				days[i].Success++
			} else {
				days[i].Failed++
			}
		}
	}
	return days, rows.Err()
}

// History is kept throughout the reporting window and the newest N terminal
// rows per device are retained even after that. Only unreferenced, completed
// jobs are eligible. A zero day setting disables automatic pruning.
func (r *backupTaskRepoImpl) PruneHistory(ctx context.Context, keepDays, keepSuccess, keepFailed int) (int64, error) {
	if keepDays <= 0 {
		return 0, nil
	}
	db := r.db.WithContext(ctx)
	cutoff := instantValue(db, time.Now().AddDate(0, 0, -keepDays))
	older := instantColumn(db, "COALESCE(finished_at, created_at)") + " < ?"
	var ids []uint
	if err := db.Model(&model.BackupTask{}).Where(older, cutoff).Distinct().Pluck("device_id", &ids).Error; err != nil {
		return 0, err
	}
	hasDeviations := db.Migrator().HasTable(&model.Deviation{})
	hasUploads := db.Migrator().HasTable(&model.SFTPUpload{})
	var removed int64
	for _, id := range ids {
		for _, set := range []struct {
			statuses []model.BackupStatus
			keep     int
		}{
			{[]model.BackupStatus{model.BackupStatusSuccess}, keepSuccess},
			{[]model.BackupStatus{model.BackupStatusFailed, model.BackupStatusTimeout, model.BackupStatusCancelled, model.BackupStatusSkipped}, keepFailed},
		} {
			base := func() *gorm.DB {
				return db.Model(&model.BackupTask{}).Where("device_id = ? AND status IN ?", id, set.statuses)
			}
			query := base().Where(older, cutoff)
			if set.keep > 0 {
				var kept []uint
				if err := base().Order(newestFirst(r.db, "COALESCE(finished_at, created_at)")).Limit(set.keep).Pluck("id", &kept).Error; err != nil {
					return removed, err
				}
				if len(kept) < set.keep {
					continue
				}
				query = query.Where("id NOT IN ?", kept)
			}
			if hasDeviations {
				query = query.Where("NOT EXISTS (SELECT 1 FROM deviations WHERE backup_task_id = backup_tasks.id)")
			}
			if hasUploads {
				query = query.Where("NOT EXISTS (SELECT 1 FROM sftp_uploads WHERE backup_task_id = backup_tasks.id)")
			}
			res := query.Delete(&model.BackupTask{})
			if res.Error != nil {
				return removed, res.Error
			}
			removed += res.RowsAffected
		}
	}
	return removed, nil
}

// Resume persisted retry deadlines and let the SFTP archive worker recover
// its own queue. A pull interrupted during execution cannot be resumed.
func (r *backupTaskRepoImpl) FinalizeStaleTasks(ctx context.Context) (int64, error) {
	now := time.Now()
	reason := "系统重启前任务未完成"
	var affected int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		stale := func() *gorm.DB {
			return tx.Model(&model.BackupTask{}).Where("source <> ?", model.BackupSourceSFTPPush).
				Where("status IN ? OR (status = ? AND (retry_at IS NULL OR retry_count >= max_retries))",
					[]model.BackupStatus{model.BackupStatusPending, model.BackupStatusRunning}, model.BackupStatusRetrying)
		}
		if err := tx.Model(&model.Device{}).Where("id IN (?)", stale().Select("device_id").
			Where("NOT EXISTS (SELECT 1 FROM backup_tasks newer WHERE newer.device_id = backup_tasks.device_id AND newer.id > backup_tasks.id)")).
			Updates(map[string]interface{}{"last_backup_status": model.BackupStatusFailed, "last_failure_reason": reason, "last_backup_at": now}).Error; err != nil {
			return err
		}
		res := stale().Updates(map[string]interface{}{"status": model.BackupStatusFailed, "failure_reason": reason, "error_type": "stale_interrupted", "finished_at": now, "retry_at": nil})
		affected = res.RowsAffected
		return res.Error
	})
	return affected, err
}
