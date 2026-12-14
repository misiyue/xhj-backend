package repo

import (
	"context"
	"errors"

	"github.com/gzydong/go-chat/internal/repository/model"
	"gorm.io/gorm"
)

type AppDict struct {
	db *gorm.DB
}

func NewAppDict(db *gorm.DB) *AppDict {
	return &AppDict{db: db}
}

// ListEnabledByKeys 按 key 批量查询且仅 status=1（启用）
func (r *AppDict) ListEnabledByKeys(ctx context.Context, keys []string) ([]model.AppDict, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	var rows []model.AppDict
	err := r.db.WithContext(ctx).Where("`key` IN ? AND status = ?", keys, 1).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// FindByKey 按 key 查询字典项，不存在时返回 nil。
func (r *AppDict) FindByKey(ctx context.Context, key string) (*model.AppDict, error) {
	var row model.AppDict
	err := r.db.WithContext(ctx).Where("`key` = ?", key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}
