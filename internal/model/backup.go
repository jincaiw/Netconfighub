package model

import (
	"time"
)

type BackupStatus string

const (
	BackupStatusPending   BackupStatus = "pending"
	BackupStatusRunning   BackupStatus = "running"
	BackupStatusSuccess   BackupStatus = "success"
	BackupStatusFailed    BackupStatus = "failed"
	BackupStatusRetrying  BackupStatus = "retrying"
	BackupStatusTimeout   BackupStatus = "timeout"
	BackupStatusCancelled BackupStatus = "cancelled"
	BackupStatusSkipped   BackupStatus = "skipped"
)

// Backup source values distinguish a configuration pulled by the platform from
// one pushed by a device over SFTP.
const (
	BackupSourcePull     = "pull"
	BackupSourceSFTPPush = "sftp_push"
)

type BackupTask struct {
	ID            uint         `gorm:"primarykey" json:"id"`
	DeviceID      uint         `gorm:"index;not null" json:"device_id"`
	Device        Device       `gorm:"foreignKey:DeviceID" json:"device,omitempty"`
	DeviceName    string       `gorm:"-" json:"device_name,omitempty"`
	Status        BackupStatus `gorm:"size:32;not null;default:pending" json:"status"`
	Source        string       `gorm:"size:16;default:pull" json:"source"`
	StartedAt     *time.Time   `json:"started_at"`
	RetryAt       *time.Time   `gorm:"index" json:"retry_at,omitempty"`
	FinishedAt    *time.Time   `gorm:"index" json:"finished_at"`
	FailureReason string       `gorm:"size:512" json:"failure_reason"`
	ErrorType     string       `gorm:"size:64" json:"error_type"`
	RetryCount    int          `gorm:"default:0" json:"retry_count"`
	MaxRetries    int          `gorm:"default:3" json:"max_retries"`
	GitRevision   string       `gorm:"size:40" json:"git_revision,omitempty"`
	ConfigVendor  string       `gorm:"size:32" json:"-"`
	ConfigDevice  string       `gorm:"size:128" json:"-"`
	ConfigHash    string       `gorm:"size:64" json:"config_hash"`
	CreatedAt     time.Time    `gorm:"index" json:"created_at"`
}

func (BackupTask) TableName() string {
	return "backup_tasks"
}

// BackupDay is a calendar-day aggregate for the operator's time zone.
type BackupDay struct {
	Date    string `json:"date"`
	Success int    `json:"success"`
	Failed  int    `json:"failed"`
}
