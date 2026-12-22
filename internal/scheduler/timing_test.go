package scheduler

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/netconfighub/netconfighub/internal/collector"
	"github.com/netconfighub/netconfighub/internal/model"
	"github.com/netconfighub/netconfighub/internal/repository"
	"github.com/netconfighub/netconfighub/internal/service"
)

func TestScheduleDeadlineAndDuplicateProtection(t *testing.T) {
	ctx := context.Background()
	db := newIngestPathTestDB(t)
	s := newIngestPathScheduler(t, db, nil, "")
	d := createIngestPathDevice(t, db)
	base := time.Date(2026, 12, 31, 23, 59, 59, 0, time.FixedZone("UTC+8", 8*3600))
	if err := db.Model(d).Updates(map[string]any{"last_backup_at": base, "backup_interval": "2s"}).Error; err != nil {
		t.Fatal(err)
	}
	due := base.UTC().Add(2 * time.Second)
	if got := s.scheduleNext(ctx, due.Add(-time.Nanosecond)); !got.Equal(due) || len(s.taskQueue) != 0 {
		t.Fatalf("ran early or wrong deadline %v", got)
	}
	s.scheduleNext(ctx, due)
	s.scheduleNext(ctx, due.Add(time.Second))
	if len(s.taskQueue) != 1 || s.SubmitDevice(d.ID) == nil {
		t.Fatal("missing job or duplicate allowed")
	}
	job := <-s.taskQueue
	if job.deviceID != d.ID || !job.automatic {
		t.Fatalf("invalid job %#v", job)
	}
	if s.SubmitDevice(9999) == nil {
		t.Fatal("unknown device accepted")
	}
	if err := db.Model(d).Update("collection_mode", model.CollectionModeSFTPPush).Error; err != nil {
		t.Fatal(err)
	}
	s.executeBackup(ctx, d.ID, true)
	if _, n, err := s.backupTaskRepo.List(ctx, nil, nil, 0, 5); err != nil || n != 0 {
		t.Fatalf("pulled a push device: %d %v", n, err)
	}
}

func TestRetryDeadlineAndTerminalTimeout(t *testing.T) {
	ctx := context.Background()
	db := newIngestPathTestDB(t)
	s := newIngestPathScheduler(t, db, nil, "")
	s.alertService = service.NewAlertService(repository.NewAlertRepository(db))
	d := createIngestPathDevice(t, db)
	task := createIngestPathTask(t, db, d.ID)
	task.MaxRetries = 2
	before := time.Now()
	s.handleTimeout(ctx, task, d)
	if task.RetryAt == nil || task.RetryAt.Before(before.Add(s.retryDelay)) || task.FinishedAt != nil || task.Status != model.BackupStatusRetrying {
		t.Fatalf("invalid retry %#v", task)
	}
	if err := s.SubmitDevice(d.ID); err == nil {
		t.Fatal("manual retry overlapped")
	}
	s.scheduleNext(ctx, task.RetryAt.Add(-time.Nanosecond))
	if len(s.taskQueue) != 0 {
		t.Fatal("retry started early")
	}
	s.scheduleNext(ctx, *task.RetryAt)
	if len(s.taskQueue) != 1 || (<-s.taskQueue).taskID != task.ID {
		t.Fatal("retry missing")
	}
	s.handleTimeout(ctx, task, d)
	var alerts []model.Alert
	if err := db.Find(&alerts).Error; err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 1 || alerts[0].Type != "backup_timeout" {
		t.Fatalf("alerts %#v", alerts)
	}
	if task.Status != model.BackupStatusTimeout || task.FinishedAt == nil || task.RetryAt != nil || task.RetryCount != 2 {
		t.Fatalf("bad timeout %#v", task)
	}
	reloaded, err := s.deviceRepo.FindByID(ctx, d.ID)
	if err != nil || !reloaded.LastBackupAt.Equal(*task.FinishedAt) {
		t.Fatalf("completion timestamps diverged %v", err)
	}
}

func TestCollectorTimeoutClosesConnection(t *testing.T) {
	db := newIngestPathTestDB(t)
	s := newIngestPathScheduler(t, db, nil, "")
	s.taskTimeout = 250 * time.Millisecond
	s.collector = collector.NewCollector()
	d := createIngestPathDevice(t, db)
	task := createIngestPathTask(t, db, d.ID)
	task.MaxRetries = 1
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	d.IP = "127.0.0.1"
	d.Port = ln.Addr().(*net.TCPAddr).Port
	d.Protocol = model.ConnProtocolTelnet
	closed := make(chan bool, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		_, err = conn.Read(make([]byte, 1))
		if n, ok := err.(net.Error); ok && n.Timeout() {
			closed <- false
			return
		}
		closed <- err != nil
	}()
	s.runTask(context.Background(), task, d)
	if task.Status != model.BackupStatusTimeout || task.FinishedAt == nil || task.StartedAt != nil && task.FinishedAt.Before(*task.StartedAt) {
		t.Fatalf("expected timeout, got %#v", task)
	}
	select {
	case ok := <-closed:
		if !ok {
			t.Fatal("collector connection leaked")
		}
	case <-time.After(time.Second):
		t.Fatal("unresponsive device remained connected")
	}
}

func TestSSHTrustPolicyFailureIsNotATimeout(t *testing.T) {
	t.Setenv("NCH_SSH_KNOWN_HOSTS", "")
	t.Setenv("NCH_SSH_ALLOW_INSECURE", "")
	db := newIngestPathTestDB(t)
	s := newIngestPathScheduler(t, db, nil, "")
	s.collector = collector.NewCollector()
	d := createIngestPathDevice(t, db)
	d.IP = "127.0.0.1"
	task := createIngestPathTask(t, db, d.ID)
	s.runTask(context.Background(), task, d)
	if task.Status != model.BackupStatusFailed || task.RetryCount != 1 || task.RetryAt != nil || task.FinishedAt == nil || task.ErrorType != "ssh_host_key" {
		t.Fatalf("missing trust policy recorded incorrectly: %v %s", task.Status, task.ErrorType)
	}
}

func TestWrongEncryptionKeyNeverReachesTheDevice(t *testing.T) {
	db := newIngestPathTestDB(t)
	s := newIngestPathScheduler(t, db, nil, "")
	s.collector = collector.NewCollector()
	s.encryptionKey = "different-fixture-key"
	d := createIngestPathDevice(t, db)
	d.IP = "127.0.0.1"
	d.Protocol = model.ConnProtocolTelnet
	task := createIngestPathTask(t, db, d.ID)
	s.runTask(context.Background(), task, d)
	if task.Status != model.BackupStatusFailed || task.ErrorType != "credential_decrypt" || task.RetryAt != nil || task.FinishedAt == nil {
		t.Fatal(task.Status, task.ErrorType, task.RetryAt, task.FinishedAt)
	}
}
