package repository

import (
	"context"
	"errors"

	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"gorm.io/gorm"
)

func (r *analyticsRepository) detailLink(ctx context.Context, query service.AnalyticsQuery, write bool) (*model.ShortLink, error) {
	var link model.ShortLink
	if err := r.db.WithContext(ctx).Where("code = ?", query.Code).First(&link).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, service.ErrAnalyticsLinkNotFound
		}
		return nil, err
	}
	if link.UserID != query.UserID && (write || query.Role != model.RoleAdmin) {
		return nil, service.ErrAnalyticsLinkNotFound
	}
	return &link, nil
}

func (r *analyticsRepository) ListEvents(ctx context.Context, query service.AnalyticsQuery, page, pageSize int) (*service.AnalyticsEventPage, error) {
	base, err := r.analyticsBase(ctx, query)
	if err != nil {
		return nil, err
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, err
	}
	events := make([]model.LinkClickEvent, 0)
	if err := base.Order("clicked_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&events).Error; err != nil {
		return nil, err
	}
	return &service.AnalyticsEventPage{
		Data:       events,
		Pagination: service.LinkPagination{Page: page, PageSize: pageSize, Total: total, TotalPages: (total + int64(pageSize) - 1) / int64(pageSize)},
	}, nil
}

func (r *analyticsRepository) TagBreakdown(ctx context.Context, query service.AnalyticsQuery) ([]service.AnalyticsTagBreakdown, error) {
	join := "LEFT JOIN link_click_events AS e ON e.short_link_id = l.id AND e.clicked_at >= ? AND e.clicked_at <= ?"
	args := []interface{}{query.From, query.To}
	if query.HumanOnly {
		join += " AND e.is_human = ?"
		args = append(args, true)
	}
	base := r.db.WithContext(ctx).Table("short_links AS l").
		Joins("JOIN link_tags AS t ON t.short_link_id = l.id").
		Joins(join, args...)
	if query.Role != model.RoleAdmin {
		base = base.Where("l.user_id = ?", query.UserID)
	}
	results := make([]service.AnalyticsTagBreakdown, 0)
	err := base.Select("t.key, t.value, COUNT(e.id) AS clicks").
		Group("t.key, t.value").Order("clicks DESC, t.key, t.value").Scan(&results).Error
	return results, err
}

func (r *analyticsRepository) ListTags(ctx context.Context, query service.AnalyticsQuery) ([]model.LinkTag, error) {
	link, err := r.detailLink(ctx, query, false)
	if err != nil {
		return nil, err
	}
	tags := make([]model.LinkTag, 0)
	err = r.db.WithContext(ctx).Where("short_link_id = ?", link.ID).Order("key, value, id").Find(&tags).Error
	return tags, err
}

func (r *analyticsRepository) CreateTag(ctx context.Context, query service.AnalyticsQuery, key, value string) (*model.LinkTag, error) {
	link, err := r.detailLink(ctx, query, true)
	if err != nil {
		return nil, err
	}
	tag := &model.LinkTag{ShortLinkID: link.ID, Key: key, Value: value}
	if err := r.db.WithContext(ctx).Create(tag).Error; err != nil {
		if isUniqueViolation(err) {
			return nil, service.ErrAnalyticsTagExists
		}
		return nil, err
	}
	return tag, nil
}

func (r *analyticsRepository) UpdateTag(ctx context.Context, query service.AnalyticsQuery, id, key, value string) (*model.LinkTag, error) {
	link, err := r.detailLink(ctx, query, true)
	if err != nil {
		return nil, err
	}
	result := r.db.WithContext(ctx).Model(&model.LinkTag{}).Where("id = ? AND short_link_id = ?", id, link.ID).
		Updates(map[string]interface{}{"key": key, "value": value})
	if isUniqueViolation(result.Error) {
		return nil, service.ErrAnalyticsTagExists
	}
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, service.ErrAnalyticsTagNotFound
	}
	var tag model.LinkTag
	if err := r.db.WithContext(ctx).Where("id = ? AND short_link_id = ?", id, link.ID).First(&tag).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, service.ErrAnalyticsTagNotFound
		}
		return nil, err
	}
	return &tag, nil
}

func (r *analyticsRepository) DeleteTag(ctx context.Context, query service.AnalyticsQuery, id string) error {
	link, err := r.detailLink(ctx, query, true)
	if err != nil {
		return err
	}
	result := r.db.WithContext(ctx).Where("id = ? AND short_link_id = ?", id, link.ID).Delete(&model.LinkTag{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return service.ErrAnalyticsTagNotFound
	}
	return nil
}
