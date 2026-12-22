package repository

import (
	"context"
	"fmt"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/netconfighub/netconfighub/internal/model"
)

func TestSummaryUsesLocalFinishDateAndAllRows(t *testing.T) {
	ctx := context.Background()
	db := setupRepoTestDB(t)
	repo := NewBackupTaskRepository(db)
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 9, 1, 30, 0, 0, loc)
	midnight := time.Date(2026, 3, 9, 0, 0, 0, 0, loc)
	previous := midnight.AddDate(0, 0, -1)
	if midnight.Sub(previous) != 23*time.Hour {
		t.Fatal("expected spring transition")
	}
	var tasks []model.BackupTask
	add := func(status model.BackupStatus, finish time.Time) {
		tasks = append(tasks, model.BackupTask{DeviceID: 1, CreatedAt: now.AddDate(0, 0, -45), FinishedAt: &finish, Status: status})
	}
	for i := 0; i < 1020; i++ {
		add(model.BackupStatusSuccess, midnight.UTC())
	}
	add(model.BackupStatusTimeout, midnight.Add(-time.Nanosecond).In(time.FixedZone("UTC+8", 8*3600)))
	add(model.BackupStatusSuccess, previous.UTC())
	add(model.BackupStatusFailed, now)
	add(model.BackupStatusFailed, now.Add(time.Second))
	add(model.BackupStatusFailed, midnight.AddDate(0, 0, -29).Add(-time.Second))
	add(model.BackupStatusSuccess, midnight.AddDate(0, 0, -29))
	for _, status := range []model.BackupStatus{model.BackupStatusPending, model.BackupStatusRunning, model.BackupStatusRetrying, model.BackupStatusCancelled, model.BackupStatusSkipped} {
		add(status, midnight)
	}
	tasks = append(tasks, model.BackupTask{DeviceID: 1, CreatedAt: previous.UTC(), Status: model.BackupStatusSuccess})
	if err := db.CreateInBatches(tasks, 50).Error; err != nil {
		t.Fatal(err)
	}
	days, err := repo.Summary(ctx, now)
	if err != nil || len(days) != 30 {
		t.Fatalf("summary %d %v", len(days), err)
	}
	if days[29].Success != 1020 || days[29].Failed != 1 || days[28].Success != 2 || days[28].Failed != 1 || days[0].Success != 1 || days[0].Failed != 0 {
		t.Fatalf("incorrect local days %#v", days)
	}
}

func TestPruneAndRecoveryProtectActiveRecentAndLinkedTasks(t *testing.T) {
	ctx := context.Background()
	db := setupRepoTestDB(t)
	repo := NewBackupTaskRepository(db)
	dev := model.Device{Name: "d", LastBackupStatus: "retrying"}
	if err := db.Create(&dev).Error; err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -80)
	next := time.Now().Add(time.Hour).UTC()
	items := []model.BackupTask{
		{Status: model.BackupStatusRunning, CreatedAt: old},
		{Status: model.BackupStatusRetrying, RetryAt: &next, CreatedAt: old},
		{Status: model.BackupStatusPending, CreatedAt: old, Source: model.BackupSourceSFTPPush},
		{Status: model.BackupStatusSuccess, CreatedAt: old},
		{Status: model.BackupStatusFailed, CreatedAt: old},
		{Status: model.BackupStatusSuccess},
		{Status: model.BackupStatusSuccess},
		{Status: model.BackupStatusTimeout},
	}
	for i := range items {
		items[i].DeviceID = dev.ID
		if err := repo.Create(ctx, &items[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.SFTPUpload{DeviceID: dev.ID, BackupTaskID: &items[3].ID, Stage: "archived"}).Error; err != nil {
		t.Fatal(err)
	}
	if n, err := repo.PruneHistory(ctx, 0, 0, 0); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := repo.PruneHistory(ctx, 30, 1, 1); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := repo.FinalizeStaleTasks(ctx); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if claimed, err := repo.ClaimRetryingTask(ctx, items[1].ID); err != nil || claimed {
		t.Fatal("claimed future retry")
	}
	if task, err := repo.FindByID(ctx, items[2].ID); err != nil || task.Status != "pending" {
		t.Fatal("SFTP task lost")
	}
	if task, err := repo.FindByID(ctx, items[0].ID); err != nil || task.Status != "failed" || task.FinishedAt == nil {
		t.Fatal("interrupted pull left active")
	}
	if task, err := repo.FindByID(ctx, items[3].ID); err != nil || task.Status != "success" {
		t.Fatal("linked task pruned")
	}
}

func TestListSinceIncludesSameInstantAcrossOffsets(t *testing.T) {
	db := setupRepoTestDB(t)
	repo := NewBackupTaskRepository(db)
	ctx := context.Background()
	midnight := time.Date(2028, 2, 29, 0, 0, 0, 0, time.FixedZone("UTC+8", 28800))
	for _, at := range []time.Time{midnight.UTC(), midnight.Add(-time.Second), midnight.Add(time.Second).In(time.FixedZone("UTC-8", -28800))} {
		if err := repo.Create(ctx, &model.BackupTask{DeviceID: 1, Status: "success", CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := repo.ListSince(ctx, midnight, 10)
	if err != nil || len(rows) != 2 || !rows[0].CreatedAt.Equal(midnight.Add(time.Second)) {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
}

func TestCrashUpdatesLastDeviceAttemptOnly(t *testing.T) {
	db := setupRepoTestDB(t)
	ctx := context.Background()
	repo := NewBackupTaskRepository(db)
	for i, interrupted := range []bool{true, false} {
		last := time.Now().Add(-time.Hour)
		d := model.Device{Name: fmt.Sprintf("cut-%t", interrupted), IP: fmt.Sprintf("192.0.2.%d", i+1), Enabled: true, LastBackupAt: &last, LastBackupStatus: "success"}
		if err := db.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
		job := model.BackupTask{DeviceID: d.ID, Status: "running", Source: "pull"}
		if err := repo.Create(ctx, &job); err != nil {
			t.Fatal(err)
		}
		if !interrupted {
			if err := repo.Create(ctx, &model.BackupTask{DeviceID: d.ID, Status: "success"}); err != nil {
				t.Fatal(err)
			}
		}
		if n, err := repo.FinalizeStaleTasks(ctx); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		got, err := NewDeviceRepository(db).FindByID(ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if interrupted && (got.LastBackupStatus != "failed" || !got.LastBackupAt.After(last)) {
			t.Fatal("last interrupted attempt not reported")
		}
		if !interrupted && got.LastBackupStatus != "success" {
			t.Fatal("older attempt replaced a later success")
		}
	}
}

func TestCalendarDaysWithMidnightGap(t *testing.T) {
	db := setupRepoTestDB(t)
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2018, 11, 4, 13, 0, 0, 0, loc) // summer time started at midnight
	at := time.Date(2018, 11, 4, 1, 0, 0, 0, loc)
	if err := db.Create(&model.BackupTask{DeviceID: 1, Status: "success", CreatedAt: at}).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := NewBackupTaskRepository(db).Summary(context.Background(), now)
	if err != nil || len(rows) != 30 || rows[29].Date != "2018-11-04" || rows[29].Success != 1 || rows[28].Date != "2018-11-03" {
		t.Fatal(rows, err)
	}
}

func TestAuditAndFailureOrderAcrossOffsets(t *testing.T) {
	db := setupRepoTestDB(t)
	if err := db.AutoMigrate(&model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	at := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	repo := NewBackupTaskRepository(db)
	for i, stamp := range []time.Time{at.Add(time.Second).In(time.FixedZone("UTC-8", -28800)), at, at.Add(-time.Nanosecond).In(time.FixedZone("UTC+8", 28800))} {
		d := model.Device{Name: fmt.Sprint(i), LastBackupAt: &stamp, LastBackupStatus: "failed"}
		if err := db.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.AuditLog{Action: d.Name, CreatedAt: stamp}).Error; err != nil {
			t.Fatal(err)
		}
		if err := repo.Create(ctx, &model.BackupTask{DeviceID: d.ID, Status: "failed", CreatedAt: stamp}); err != nil {
			t.Fatal(err)
		}
	}
	failed, _, err := NewDeviceRepository(db).ListFailed(ctx, 0, 10)
	if err != nil || len(failed) != 3 || failed[0].Name != "0" || failed[1].Name != "1" {
		t.Errorf("failure order %v %v", failed, err)
	}
	logs, _, err := NewAuditLogRepository(db).List(ctx, 0, 10)
	if err != nil || len(logs) != 3 || logs[0].Action != "0" || logs[1].Action != "1" {
		t.Errorf("audit order %v %v", logs, err)
	}
	tasks, err := repo.ListSince(ctx, at, 10)
	if err != nil || len(tasks) != 2 || !tasks[1].CreatedAt.Equal(at) {
		t.Errorf("cutoff %v %v", tasks, err)
	}
}

func TestSFTPCreationIsAtomic(t *testing.T) {
	db := setupRepoTestDB(t)
	ctx := context.Background()
	if err := db.Exec("CREATE TRIGGER fail_upload BEFORE INSERT ON sftp_uploads BEGIN SELECT RAISE(ABORT, 'test failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	repo := NewSFTPUploadRepository(db)
	if err := repo.CreateWithTask(ctx, &model.SFTPUpload{DeviceID: 1, Stage: "received"}, &model.BackupTask{DeviceID: 1, Source: "sftp_push"}); err == nil {
		t.Fatal("should fail")
	}
	var count int64
	if err := db.Model(&model.BackupTask{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("orphan task", err, count)
	}
}

func TestHookEventNamesAreExact(t *testing.T) {
	db := setupRepoTestDB(t)
	if err := db.AutoMigrate(&model.Hook{}); err != nil {
		t.Fatal(err)
	}
	repo := NewHookRepository(db)
	ctx := context.Background()
	for i, events := range []string{"backup_success", "backup_failed, backup_success", `["backup_success","baseline_deviation"]`, "backup_success_test", "backupXsuccess", "backup_success"} {
		if err := repo.Create(ctx, &model.Hook{Name: fmt.Sprint(i), Events: events, Enabled: i != 5}); err != nil {
			t.Fatal(err)
		}
	}
	items, err := repo.FindEnabledByEvent(ctx, "backup_success")
	if err != nil || len(items) != 3 {
		t.Fatalf("unexpected hooks %v %v", items, err)
	}
}

func TestConcurrentEditCannotRestoreDeletedDevice(t *testing.T) {
	db := setupRepoTestDB(t)
	ctx := context.Background()
	repo := NewDeviceRepository(db)
	device := model.Device{Name: "stale", Vendor: "cisco", IP: "192.0.2.25", Enabled: true}
	if err := repo.Create(ctx, &device); err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, device.ID); err != nil {
		t.Fatal(err)
	}
	device.Name = "late"
	if err := repo.Update(ctx, &device); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindByID(ctx, device.ID); err == nil {
		t.Fatal("deleted device restored by delayed edit")
	}
}
