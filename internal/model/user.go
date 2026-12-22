package model

import (
	"time"
)

// Admin 管理员模型
type Admin struct {
	ID             uint      `gorm:"primarykey" json:"id"`
	Username       string    `gorm:"uniqueIndex;size:64;not null" json:"username"`
	SessionVersion uint64    `gorm:"not null;default:0" json:"-"`
	PasswordHash   string    `gorm:"size:255;not null" json:"-"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// TableName 指定表名
func (Admin) TableName() string {
	return "admins"
}

// APIToken API 令牌模型
type APIToken struct {
	ID         uint       `gorm:"primarykey" json:"id"`
	Name       string     `gorm:"size:128;not null" json:"name"`
	TokenHash  string     `gorm:"size:255;uniqueIndex;not null" json:"-"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	AdminID    uint       `gorm:"index;not null" json:"admin_id"`
	Admin      Admin      `gorm:"foreignKey:AdminID" json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
}

// TableName 指定表名
func (APIToken) TableName() string {
	return "api_tokens"
}

// Expiry is an exclusive boundary, independent of the client's time zone.
func (t *APIToken) ExpiredAt(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

// A logout revokes one login, including refreshes of that login. Password and
// username changes invalidate all sessions via the account version instead.
type RevokedSession struct {
	ID        string `gorm:"primaryKey;size:64"`
	ExpiresAt int64  `gorm:"index;not null"`
}
