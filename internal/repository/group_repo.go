package repository

import (
	"context"
	"fmt"

	"github.com/netconfighub/netconfighub/internal/model"
	"gorm.io/gorm"
)

type groupRepoImpl struct {
	db *gorm.DB
}

func NewGroupRepository(db *gorm.DB) GroupRepository {
	return &groupRepoImpl{db: db}
}

func (r *groupRepoImpl) Create(ctx context.Context, group *model.Group) error {
	return r.db.WithContext(ctx).Create(group).Error
}

func (r *groupRepoImpl) FindByID(ctx context.Context, id uint) (*model.Group, error) {
	var group model.Group
	if err := r.db.WithContext(ctx).First(&group, id).Error; err != nil {
		return nil, err
	}
	return &group, nil
}

// maxGroupLookupCaps the bounded one-shot group lookup used by CSV import.
const maxGroupLookupCap = 10000

func (r *groupRepoImpl) List(ctx context.Context, offset, limit int) ([]model.Group, int64, error) {
	var groups []model.Group
	var total int64
	if err := r.db.WithContext(ctx).Model(&model.Group{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > maxGroupLookupCap {
		limit = maxGroupLookupCap
	}
	if err := r.db.WithContext(ctx).Order("id").Offset(offset).Limit(limit).Find(&groups).Error; err != nil {
		return nil, 0, err
	}
	return groups, total, nil
}

// ListAllNames returns only the fields needed to build a name→ID map, capped so
// an unbounded table scan cannot happen. CSV import calls this once per request.
func (r *groupRepoImpl) ListAllNames(ctx context.Context, limit int) ([]model.Group, error) {
	if limit <= 0 || limit > maxGroupLookupCap {
		limit = maxGroupLookupCap
	}
	var groups []model.Group
	if err := r.db.WithContext(ctx).Select("id", "name").Limit(limit).Find(&groups).Error; err != nil {
		return nil, err
	}
	return groups, nil
}

func (r *groupRepoImpl) Update(ctx context.Context, group *model.Group) error {
	return r.db.WithContext(ctx).Save(group).Error
}

func (r *groupRepoImpl) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&model.Baseline{}).Where("group_id = ?", id).Count(&count).Error; err != nil {
			return fmt.Errorf("检查分组基线失败")
		}
		if count != 0 {
			return fmt.Errorf("分组存在关联基线，无法删除")
		}
		// A soft-deleted device may still reference the group via a foreign key.
		if err := tx.Unscoped().Model(&model.Device{}).Where("group_id = ? AND deleted_at IS NOT NULL", id).UpdateColumn("group_id", nil).Error; err != nil {
			return fmt.Errorf("清理已删除设备的分组关联失败")
		}
		if err := tx.Delete(&model.Group{}, id).Error; err != nil {
			return fmt.Errorf("分组仍在使用，无法删除")
		}
		return nil
	})
}
