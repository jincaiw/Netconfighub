package repository

import (
	"context"
	"gorm.io/gorm/clause"
	"time"

	"github.com/netconfighub/netconfighub/internal/model"
	"gorm.io/gorm"
)

type adminRepoImpl struct {
	db *gorm.DB
}

func NewAdminRepository(db *gorm.DB) AdminRepository {
	return &adminRepoImpl{db: db}
}

func (r *adminRepoImpl) Create(ctx context.Context, admin *model.Admin) error {
	return r.db.WithContext(ctx).Create(admin).Error
}

func (r *adminRepoImpl) FindByID(ctx context.Context, id uint) (*model.Admin, error) {
	var admin model.Admin
	if err := r.db.WithContext(ctx).First(&admin, id).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *adminRepoImpl) FindByUsername(ctx context.Context, username string) (*model.Admin, error) {
	var admin model.Admin
	if err := r.db.WithContext(ctx).Where("username = ?", username).First(&admin).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *adminRepoImpl) List(ctx context.Context, offset, limit int) ([]model.Admin, int64, error) {
	var admins []model.Admin
	var total int64
	if err := r.db.WithContext(ctx).Model(&model.Admin{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := r.db.WithContext(ctx).Offset(offset).Limit(limit).Find(&admins).Error; err != nil {
		return nil, 0, err
	}
	return admins, total, nil
}

func (r *adminRepoImpl) Update(ctx context.Context, admin *model.Admin) error {
	res := r.db.WithContext(ctx).Model(admin).Where("session_version = ?", admin.SessionVersion).Updates(map[string]any{
		"username": admin.Username, "password_hash": admin.PasswordHash, "session_version": gorm.Expr("session_version + 1"),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	admin.SessionVersion++
	return nil
}

func (r *adminRepoImpl) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("admin_id = ?", id).Delete(&model.APIToken{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Admin{}, id).Error
	})
}

func (r *adminRepoImpl) SessionValid(ctx context.Context, id uint, username string, version uint64, sessionID string) bool {
	var count int64
	revoked := r.db.Model(&model.RevokedSession{}).Select("1").Where("id = ?", sessionID)
	err := r.db.WithContext(ctx).Model(&model.Admin{}).
		Where("id = ? AND username = ? AND session_version = ?", id, username, version).
		Where("NOT EXISTS (?)", revoked).Count(&count).Error
	return err == nil && count == 1
}
func (r *adminRepoImpl) RevokeSession(ctx context.Context, id string, until int64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("expires_at <= ?", time.Now().Unix()).Delete(&model.RevokedSession{}).Error; err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.RevokedSession{ID: id, ExpiresAt: until}).Error
	})
}
