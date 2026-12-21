package repository

import (
	"context"
	"errors"

	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"gorm.io/gorm"
)

func (r *shortLinkRepository) Create(ctx context.Context, link *model.ShortLink) error {
	err := r.db.WithContext(ctx).Create(link).Error
	if isUniqueViolation(err) {
		return service.ErrShortLinkCodeAlreadyExists
	}
	return err
}

func (r *shortLinkRepository) GetByCode(ctx context.Context, code string) (*model.ShortLink, error) {
	var link model.ShortLink
	err := r.db.WithContext(ctx).Where("code = ?", code).First(&link).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, service.ErrUrlDoesNotExist
	}
	if err != nil {
		return nil, err
	}
	return &link, nil
}

func (r *shortLinkRepository) Search(ctx context.Context, input service.LinkSearchInput) ([]model.ShortLink, int64, error) {
	base := r.db.WithContext(ctx).Model(&model.ShortLink{})
	if input.Role != model.RoleAdmin {
		base = base.Where("user_id = ?", input.UserID)
	}
	if input.Code != "" {
		base = base.Where("code ILIKE ?", "%"+input.Code+"%")
	}
	if input.Label != "" {
		base = base.Where("label ILIKE ?", "%"+input.Label+"%")
	}
	if input.URL != "" {
		base = base.Where("original_url ILIKE ?", "%"+input.URL+"%")
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	links := make([]model.ShortLink, 0)
	if err := base.Order("created_at DESC, id DESC").Limit(input.PageSize).Offset((input.Page - 1) * input.PageSize).Find(&links).Error; err != nil {
		return nil, 0, err
	}
	return links, total, nil
}

func (r *shortLinkRepository) Update(ctx context.Context, currentCode, userID string, updates map[string]interface{}) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.ShortLink{}).
		Where("code = ? AND user_id = ?", currentCode, userID).Updates(updates)
	if isUniqueViolation(result.Error) {
		return false, service.ErrShortLinkCodeAlreadyExists
	}
	return result.RowsAffected > 0, result.Error
}
