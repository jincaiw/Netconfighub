package repository

import (
	"context"
	"time"

	"github.com/netconfighub/netconfighub/internal/model"
	"gorm.io/gorm"
)

type deviceSFTPAccountRepoImpl struct {
	db *gorm.DB
}

func NewDeviceSFTPAccountRepository(db *gorm.DB) DeviceSFTPAccountRepository {
	return &deviceSFTPAccountRepoImpl{db: db}
}

func (r *deviceSFTPAccountRepoImpl) Create(ctx context.Context, account *model.DeviceSFTPAccount) error {
	return r.db.WithContext(ctx).Create(account).Error
}

func (r *deviceSFTPAccountRepoImpl) FindByUsername(ctx context.Context, username string) (*model.DeviceSFTPAccount, error) {
	var account model.DeviceSFTPAccount
	if err := r.db.WithContext(ctx).Where("username = ?", username).First(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

func (r *deviceSFTPAccountRepoImpl) FindByDeviceID(ctx context.Context, deviceID uint) (*model.DeviceSFTPAccount, error) {
	var account model.DeviceSFTPAccount
	if err := r.db.WithContext(ctx).Where("device_id = ?", deviceID).First(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

// Update just the requested fields. A stale management form must never undo a
// newer login, revert a password rotation or recreate a revoked credential.
func (r *deviceSFTPAccountRepoImpl) SetStatus(ctx context.Context, id uint, status string) error {
	return r.db.WithContext(ctx).Model(&model.DeviceSFTPAccount{}).Where("id = ?", id).Update("status", status).Error
}

func (r *deviceSFTPAccountRepoImpl) ResetPassword(ctx context.Context, id uint, hash string) error {
	res := r.db.WithContext(ctx).Model(&model.DeviceSFTPAccount{}).Where("id = ?", id).
		Updates(map[string]any{"password_hash": hash, "status": model.SFTPAccountStatusActive})
	if res.Error == nil && res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return res.Error
}

// Revoke removes the device's account. The row is hard-deleted rather than
// soft-deleted so the (device_id) and (username) unique indexes stay free for a
// replacement account; a revoked credential must never authenticate again, and
// the audit log keeps the history of who revoked it.
func (r *deviceSFTPAccountRepoImpl) Revoke(ctx context.Context, deviceID uint) error {
	return r.db.WithContext(ctx).
		Unscoped().
		Where("device_id = ?", deviceID).
		Delete(&model.DeviceSFTPAccount{}).Error
}

func (r *deviceSFTPAccountRepoImpl) ListByDeviceID(ctx context.Context, deviceID uint) ([]model.DeviceSFTPAccount, error) {
	var accounts []model.DeviceSFTPAccount
	if err := r.db.WithContext(ctx).Where("device_id = ?", deviceID).Find(&accounts).Error; err != nil {
		return nil, err
	}
	return accounts, nil
}

func (r *deviceSFTPAccountRepoImpl) MarkUsed(ctx context.Context, id uint, at time.Time) error {
	return r.db.WithContext(ctx).Model(&model.DeviceSFTPAccount{}).Where("id = ?", id).
		Where("last_used_at IS NULL OR "+instantColumn(r.db, "last_used_at")+" < ?", instantValue(r.db, at)).
		UpdateColumn("last_used_at", at.UTC()).Error
}
