package service

import (
	"context"
	"errors"
	"time"
)

var ErrAnalyticsLinkNotFound = errors.New("analytics link not found")

var validAnalyticsIntervals = map[string]bool{"hour": true, "day": true, "week": true}

var ErrInvalidAnalyticsInterval = errors.New("invalid analytics interval")

type AnalyticsQuery struct {
	Code      string
	UserID    string
	Role      string
	From      time.Time
	To        time.Time
	Interval  string
	HumanOnly bool
}

type AnalyticsOverview struct {
	TotalClicks        int64      `json:"totalClicks"`
	HumanClicks        int64      `json:"humanClicks"`
	BotClicks          int64      `json:"botClicks"`
	UniqueClicks       int64      `json:"uniqueClicks"`
	FirstClickedAt     *time.Time `json:"firstClickedAt,omitempty"`
	TimeToFirstSeconds *int64     `json:"timeToFirstSeconds,omitempty"`
}

type AnalyticsTimePoint struct {
	Bucket       time.Time `json:"bucket"`
	TotalClicks  int64     `json:"totalClicks"`
	HumanClicks  int64     `json:"humanClicks"`
	BotClicks    int64     `json:"botClicks"`
	UniqueClicks int64     `json:"uniqueClicks"`
}

type AnalyticsDimension struct {
	Name   string `json:"name"`
	Clicks int64  `json:"clicks"`
}

type AnalyticsRepository interface {
	Overview(ctx context.Context, query AnalyticsQuery) (*AnalyticsOverview, error)
	TimeSeries(ctx context.Context, query AnalyticsQuery) ([]AnalyticsTimePoint, error)
	Channels(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error)
	UTM(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error)
	Geo(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error)
	Devices(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error)
}

type AnalyticsService interface {
	Overview(ctx context.Context, query AnalyticsQuery) (*AnalyticsOverview, error)
	TimeSeries(ctx context.Context, query AnalyticsQuery) ([]AnalyticsTimePoint, error)
	Channels(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error)
	UTM(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error)
	Geo(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error)
	Devices(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error)
}

type analyticsService struct {
	repository AnalyticsRepository
}

func NewAnalyticsService(repository AnalyticsRepository) AnalyticsService {
	return &analyticsService{repository: repository}
}

func (s *analyticsService) Overview(ctx context.Context, query AnalyticsQuery) (*AnalyticsOverview, error) {
	return s.repository.Overview(ctx, query)
}

func (s *analyticsService) TimeSeries(ctx context.Context, query AnalyticsQuery) ([]AnalyticsTimePoint, error) {
	if query.Interval == "" {
		query.Interval = "day"
	}
	if !validAnalyticsIntervals[query.Interval] {
		return nil, ErrInvalidAnalyticsInterval
	}
	return s.repository.TimeSeries(ctx, query)
}

func (s *analyticsService) Channels(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error) {
	return s.repository.Channels(ctx, query)
}

func (s *analyticsService) UTM(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error) {
	return s.repository.UTM(ctx, query)
}

func (s *analyticsService) Geo(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error) {
	return s.repository.Geo(ctx, query)
}

func (s *analyticsService) Devices(ctx context.Context, query AnalyticsQuery) ([]AnalyticsDimension, error) {
	return s.repository.Devices(ctx, query)
}
