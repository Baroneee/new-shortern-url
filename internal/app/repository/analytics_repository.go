package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type analyticsRepository struct {
	db *gorm.DB
}

func NewAnalyticsRepository(db *gorm.DB) *analyticsRepository {
	return &analyticsRepository{db: db}
}

func (r *analyticsRepository) analyticsBase(ctx context.Context, query service.AnalyticsQuery) (*gorm.DB, error) {
	var link model.ShortLink
	err := r.db.WithContext(ctx).Where("code = ?", query.Code).First(&link).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, service.ErrAnalyticsLinkNotFound
	}
	if err != nil {
		return nil, err
	}
	if query.Role != model.RoleAdmin && link.UserID != query.UserID {
		return nil, service.ErrAnalyticsLinkNotFound
	}

	base := r.db.WithContext(ctx).Model(&model.LinkClickEvent{}).Where("short_link_id = ?", link.ID)
	if !query.From.IsZero() {
		base = base.Where("clicked_at >= ?", query.From)
	}
	if !query.To.IsZero() {
		base = base.Where("clicked_at <= ?", query.To)
	}
	if query.HumanOnly {
		base = base.Where("is_human = ?", true)
	}
	return base, nil
}

func (r *analyticsRepository) Overview(ctx context.Context, query service.AnalyticsQuery) (*service.AnalyticsOverview, error) {
	base, err := r.analyticsBase(ctx, query)
	if err != nil {
		return nil, err
	}
	overview := &service.AnalyticsOverview{}
	if err := base.Count(&overview.TotalClicks).Error; err != nil {
		return nil, err
	}
	if err := base.Session(&gorm.Session{}).Where("is_human = ?", true).Count(&overview.HumanClicks).Error; err != nil {
		return nil, err
	}
	overview.BotClicks = overview.TotalClicks - overview.HumanClicks
	if err := base.Distinct("visitor_hash").Count(&overview.UniqueClicks).Error; err != nil {
		return nil, err
	}

	var first struct {
		ClickedAt time.Time
	}
	if err := base.Select("clicked_at").Order("clicked_at ASC").Limit(1).Scan(&first).Error; err != nil {
		return nil, err
	}
	if !first.ClickedAt.IsZero() {
		overview.FirstClickedAt = &first.ClickedAt
		overview.FirstClickInRange = &first.ClickedAt
		var link model.ShortLink
		if err := r.db.WithContext(ctx).Where("code = ?", query.Code).Select("created_at").First(&link).Error; err != nil {
			return nil, err
		}
		seconds := int64(first.ClickedAt.Sub(link.CreatedAt).Seconds())
		if seconds >= 0 {
			overview.TimeToFirstSeconds = &seconds
		}
	}
	allTimeQuery := query
	allTimeQuery.From = time.Time{}
	allTimeQuery.To = time.Time{}
	allTime, err := r.analyticsBase(ctx, allTimeQuery)
	if err != nil {
		return nil, err
	}
	var earliest struct{ ClickedAt time.Time }
	if err := allTime.Select("clicked_at").Order("clicked_at ASC").Limit(1).Scan(&earliest).Error; err != nil {
		return nil, err
	}
	if !earliest.ClickedAt.IsZero() {
		overview.FirstClickEver = &earliest.ClickedAt
		var link model.ShortLink
		if err := r.db.WithContext(ctx).Where("code = ?", query.Code).Select("created_at").First(&link).Error; err != nil {
			return nil, err
		}
		if seconds := int64(earliest.ClickedAt.Sub(link.CreatedAt).Seconds()); seconds >= 0 {
			overview.TimeToFirstEverSeconds = &seconds
		}
	}
	return overview, nil
}

func (r *analyticsRepository) TimeSeries(ctx context.Context, query service.AnalyticsQuery) ([]service.AnalyticsTimePoint, error) {
	base, err := r.analyticsBase(ctx, query)
	if err != nil {
		return nil, err
	}
	bucketInterval := map[string]string{"hour": "hour", "day": "day", "week": "week"}[query.Interval]
	if bucketInterval == "" {
		bucketInterval = "day"
	}

	var points []service.AnalyticsTimePoint
	selectExpression := "date_trunc('" + bucketInterval + "', clicked_at AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS bucket, " +
		"COUNT(*) AS total_clicks, " +
		"COUNT(*) FILTER (WHERE is_human = TRUE) AS human_clicks, " +
		"COUNT(*) FILTER (WHERE is_human = FALSE) AS bot_clicks, " +
		"COUNT(DISTINCT visitor_hash) AS unique_clicks"
	if err := base.Select(selectExpression).Group("bucket").Order("bucket ASC").Scan(&points).Error; err != nil {
		return nil, err
	}
	return points, nil
}

func (r *analyticsRepository) Channels(ctx context.Context, query service.AnalyticsQuery) ([]service.AnalyticsDimension, error) {
	return r.dimension(ctx, query, "COALESCE(NULLIF(channel, ''), 'direct')")
}

func (r *analyticsRepository) UTM(ctx context.Context, query service.AnalyticsQuery) ([]service.AnalyticsDimension, error) {
	expressions := map[string]string{
		"source":   "COALESCE(NULLIF(utm_source, ''), 'Unknown')",
		"medium":   "COALESCE(NULLIF(utm_medium, ''), 'Unknown')",
		"campaign": "COALESCE(NULLIF(utm_campaign, ''), 'Unknown')",
		"term":     "COALESCE(NULLIF(utm_term, ''), 'Unknown')",
		"content":  "COALESCE(NULLIF(utm_content, ''), 'Unknown')",
	}
	expression := "CONCAT_WS('/', NULLIF(utm_source, ''), NULLIF(utm_medium, ''), NULLIF(utm_campaign, ''))"
	if query.UTMDimension != "" {
		var ok bool
		expression, ok = expressions[query.UTMDimension]
		if !ok {
			return nil, errors.New("invalid UTM dimension")
		}
	}
	return r.dimension(ctx, query, expression)
}

func (r *analyticsRepository) Geo(ctx context.Context, query service.AnalyticsQuery) ([]service.AnalyticsDimension, error) {
	return r.dimension(ctx, query, "COALESCE(NULLIF(country_code, ''), 'Unknown')")
}

func (r *analyticsRepository) Devices(ctx context.Context, query service.AnalyticsQuery) ([]service.AnalyticsDimension, error) {
	return r.dimension(ctx, query, "CONCAT_WS('/', NULLIF(device_type, ''), NULLIF(operating_system, ''), NULLIF(browser, ''))")
}

func (r *analyticsRepository) dimension(ctx context.Context, query service.AnalyticsQuery, expression string) ([]service.AnalyticsDimension, error) {
	base, err := r.analyticsBase(ctx, query)
	if err != nil {
		return nil, err
	}
	var dimensions []service.AnalyticsDimension
	if err := base.Select(expression+" AS name", "COUNT(*) AS clicks").Group("name").Order("clicks DESC").Scan(&dimensions).Error; err != nil {
		return nil, err
	}
	return dimensions, nil
}

func (r *analyticsRepository) RecordRedirect(ctx context.Context, event *model.LinkClickEvent) error {
	seenDate := time.Date(event.ClickedAt.UTC().Year(), event.ClickedAt.UTC().Month(), event.ClickedAt.UTC().Day(), 0, 0, 0, 0, time.UTC)
	visitor := model.LinkUniqueVisitor{
		ShortLinkID: event.ShortLinkID,
		VisitorHash: event.VisitorHash,
		SeenDate:    seenDate,
		FirstSeenAt: event.ClickedAt,
		LastSeenAt:  event.ClickedAt,
	}

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&visitor)
		if result.Error != nil {
			return result.Error
		}
		event.IsUnique = result.RowsAffected == 1
		if !event.IsUnique {
			if err := tx.Model(&model.LinkUniqueVisitor{}).
				Where("short_link_id = ? AND visitor_hash = ? AND seen_date = ?", visitor.ShortLinkID, visitor.VisitorHash, seenDate).
				Updates(map[string]interface{}{
					"first_seen_at": gorm.Expr("LEAST(first_seen_at, ?)", event.ClickedAt),
					"last_seen_at":  gorm.Expr("GREATEST(last_seen_at, ?)", event.ClickedAt),
				}).Error; err != nil {
				return err
			}
		}

		if err := tx.Create(event).Error; err != nil {
			return err
		}

		humanDelta := int64(0)
		botDelta := int64(0)
		if event.IsHuman {
			humanDelta = 1
		} else {
			botDelta = 1
		}
		uniqueDelta := int64(0)
		if event.IsUnique {
			uniqueDelta = 1
		}

		metric := model.LinkDailyMetric{
			ShortLinkID:    event.ShortLinkID,
			Date:           seenDate,
			TotalClicks:    1,
			HumanClicks:    humanDelta,
			BotClicks:      botDelta,
			UniqueClicks:   uniqueDelta,
			FirstClickedAt: &event.ClickedAt,
		}
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "short_link_id"}, {Name: "date"}},
			DoUpdates: clause.Assignments(map[string]interface{}{
				"total_clicks":     gorm.Expr("link_daily_metrics.total_clicks + ?", 1),
				"human_clicks":     gorm.Expr("link_daily_metrics.human_clicks + ?", humanDelta),
				"bot_clicks":       gorm.Expr("link_daily_metrics.bot_clicks + ?", botDelta),
				"unique_clicks":    gorm.Expr("link_daily_metrics.unique_clicks + ?", uniqueDelta),
				"first_clicked_at": gorm.Expr("CASE WHEN link_daily_metrics.first_clicked_at IS NULL THEN EXCLUDED.first_clicked_at ELSE LEAST(link_daily_metrics.first_clicked_at, EXCLUDED.first_clicked_at) END"),
				"updated_at":       event.ClickedAt,
			}),
		}).Create(&metric).Error
	})
}

//
