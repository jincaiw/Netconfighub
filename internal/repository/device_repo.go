package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/netconfighub/netconfighub/internal/model"
	"gorm.io/gorm"
)

type deviceRepoImpl struct {
	db *gorm.DB
}

func NewDeviceRepository(db *gorm.DB) DeviceRepository {
	return &deviceRepoImpl{db: db}
}

func (r *deviceRepoImpl) Create(ctx context.Context, device *model.Device) error {
	// Retain the original Git path for upgrades. A reused name must not
	// inherit a renamed or deleted device's history.
	enabled := device.Enabled
	device.ConfigVendor = string(device.Vendor)
	device.ConfigDevice = strings.TrimSpace(device.Name)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owned int64
		if err := tx.Unscoped().Model(&model.Device{}).Where(
			"(config_vendor = ? AND config_device = ?) OR ((config_device IS NULL OR config_device = '') AND vendor = ? AND TRIM(name) = ?)",
			device.ConfigVendor, device.ConfigDevice, device.Vendor, device.ConfigDevice).Count(&owned).Error; err != nil {
			return err
		}
		if err := tx.Create(device).Error; err != nil {
			return err
		}
		changes := map[string]any{}
		if owned > 0 {
			// The synthetic first component cannot collide with a vendor.
			changes["config_vendor"] = fmt.Sprintf("%s~%d", device.Vendor, device.ID)
		}
		if !enabled {
			changes["enabled"] = false
		}
		if len(changes) == 0 {
			return nil
		}
		return tx.Model(device).Updates(changes).Error
	})
}

func (r *deviceRepoImpl) FindByID(ctx context.Context, id uint) (*model.Device, error) {
	var device model.Device
	if err := r.db.WithContext(ctx).Preload("Group").First(&device, id).Error; err != nil {
		return nil, err
	}
	return &device, nil
}

func (r *deviceRepoImpl) FindByName(ctx context.Context, name string) (*model.Device, error) {
	var device model.Device
	if err := r.db.WithContext(ctx).Where("name = ?", name).First(&device).Error; err != nil {
		return nil, err
	}
	return &device, nil
}

func (r *deviceRepoImpl) FindByIP(ctx context.Context, ip string) (*model.Device, error) {
	var device model.Device
	if err := r.db.WithContext(ctx).Where("ip = ?", ip).First(&device).Error; err != nil {
		return nil, err
	}
	return &device, nil
}

func (r *deviceRepoImpl) List(ctx context.Context, groupID *uint, vendor *string, status *string, search *string, offset, limit int) ([]model.Device, int64, error) {
	var devices []model.Device
	var total int64

	countQuery := r.db.WithContext(ctx).Model(&model.Device{})
	if groupID != nil {
		countQuery = countQuery.Where("group_id = ?", *groupID)
	}
	if vendor != nil && *vendor != "" {
		countQuery = countQuery.Where("vendor = ?", *vendor)
	}
	if status != nil && *status != "" {
		countQuery = countQuery.Where("last_backup_status = ?", *status)
	}
	if search != nil && *search != "" {
		countQuery = countQuery.Where("name LIKE ? OR ip LIKE ?", "%"+*search+"%", "%"+*search+"%")
	}
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	findQuery := r.db.WithContext(ctx).Model(&model.Device{})
	if groupID != nil {
		findQuery = findQuery.Where("group_id = ?", *groupID)
	}
	if vendor != nil && *vendor != "" {
		findQuery = findQuery.Where("vendor = ?", *vendor)
	}
	if status != nil && *status != "" {
		findQuery = findQuery.Where("last_backup_status = ?", *status)
	}
	if search != nil && *search != "" {
		findQuery = findQuery.Where("name LIKE ? OR ip LIKE ?", "%"+*search+"%", "%"+*search+"%")
	}
	if err := findQuery.Preload("Group").Order("id ASC").Offset(offset).Limit(limit).Find(&devices).Error; err != nil {
		return nil, 0, err
	}

	return devices, total, nil
}

func (r *deviceRepoImpl) Update(ctx context.Context, device *model.Device) error {
	// Save can insert a new row when an edit races with deletion. Only update
	// editable fields, leaving the scheduler's last result intact.
	return r.db.WithContext(ctx).Model(device).Select("Name", "IP", "Vendor", "Model", "Protocol", "Port", "Username", "Password", "SSHKey", "EnablePassword", "Enabled", "CollectionMode", "GroupID", "BackupInterval", "ConfigVendor", "ConfigDevice", "UpdatedAt").Updates(device).Error
}

func (r *deviceRepoImpl) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&model.Device{}, id).Error
}

func (r *deviceRepoImpl) FindByGroupID(ctx context.Context, groupID uint) ([]model.Device, error) {
	var devices []model.Device
	if err := r.db.WithContext(ctx).Where("group_id = ?", groupID).Find(&devices).Error; err != nil {
		return nil, err
	}
	return devices, nil
}

func (r *deviceRepoImpl) ListFailed(ctx context.Context, offset, limit int) ([]model.Device, int64, error) {
	var devices []model.Device
	var total int64

	if err := r.db.WithContext(ctx).Model(&model.Device{}).Where("last_backup_status IN ?", []string{"failed", "timeout", "retrying"}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if err := r.db.WithContext(ctx).Preload("Group").Where("last_backup_status IN ?", []string{"failed", "timeout", "retrying"}).Order(newestFirst(r.db, "last_backup_at")).Offset(offset).Limit(limit).Find(&devices).Error; err != nil {
		return nil, 0, err
	}

	return devices, total, nil
}

// UpdateBackupState updates only the backup-related columns of one device.
// It deliberately avoids Save/Update on the whole row: the scheduler's copy of
// the device holds decrypted credentials, so writing the whole row would either
// re-encrypt already-encrypted values or persist plaintext.
func (r *deviceRepoImpl) UpdateBackupState(ctx context.Context, id uint, state BackupStateUpdate) error {
	updates := map[string]interface{}{
		"last_backup_status":  state.Status,
		"last_failure_reason": state.FailureReason,
		"retry_count":         state.RetryCount,
	}
	if state.At != nil {
		updates["last_backup_at"] = *state.At
	}
	return r.db.WithContext(ctx).Model(&model.Device{}).Where("id = ?", id).Updates(updates).Error
}

// ListSchedules never preloads credentials or associations into the scheduler.
func (r *deviceRepoImpl) ListSchedules(ctx context.Context, after uint, limit int) ([]model.Device, error) {
	var devices []model.Device
	err := r.db.WithContext(ctx).Select("id, created_at, last_backup_at, backup_interval, last_backup_status").
		Where("id > ? AND enabled = ? AND collection_mode <> ?", after, true, model.CollectionModeSFTPPush).
		Order("id ASC").Limit(limit).Find(&devices).Error
	return devices, err
}
