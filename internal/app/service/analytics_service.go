package service

import (
	"context"
	"errors"
	"time"
)

var ErrAnalyticsLinkNotFound = errors.New("analytics link not found")

var validAnalyticsIntervals = map[string]bool{"hour": true, "day": true, "week": true}

var ErrInvalidAnalyticsInterval = errors.New("invalid analytics interval")
var ErrAnalyticsRangeTooLarge = errors.New("analytics range has too many buckets")

type AnalyticsQuery struct {
	Code         string
	UserID       string
	Role         string
	From         time.Time
	To           time.Time
	Interval     string
	HumanOnly    bool
	UTMDimension string
}

type AnalyticsOverview struct {
	TotalClicks            int64      `json:"totalClicks"`
	HumanClicks            int64      `json:"humanClicks"`
	BotClicks              int64      `json:"botClicks"`
	UniqueClicks           int64      `json:"uniqueClicks"`
	FirstClickedAt         *time.Time `json:"firstClickedAt,omitempty"`
	TimeToFirstSeconds     *int64     `json:"timeToFirstSeconds,omitempty"`
	FirstClickInRange      *time.Time `json:"firstClickInRange,omitempty"`
	FirstClickEver         *time.Time `json:"firstClickEver,omitempty"`
	TimeToFirstEverSeconds *int64     `json:"timeToFirstEverSeconds,omitempty"`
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
	start := query.From.UTC().Truncate(time.Hour)
	end := query.To.UTC().Truncate(time.Hour)
	step := time.Hour
	if query.Interval != "hour" {
		start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
		end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
		step = 24 * time.Hour
	}
	if query.Interval == "week" {
		start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
		end = end.AddDate(0, 0, -(int(end.Weekday())+6)%7)
		step = 7 * 24 * time.Hour
	}
	if end.Sub(start)/step >= 10000 {
		return nil, ErrAnalyticsRangeTooLarge
	}
	points, err := s.repository.TimeSeries(ctx, query)
	if err != nil {
		return nil, err
	}
	byBucket := make(map[time.Time]AnalyticsTimePoint, len(points))
	for _, point := range points {
		byBucket[point.Bucket.UTC()] = point
	}
	filled := make([]AnalyticsTimePoint, 0, int(end.Sub(start)/step)+1)
	for bucket := start; !bucket.After(end); bucket = bucket.Add(step) {
		point, ok := byBucket[bucket]
		if !ok {
			point.Bucket = bucket
		}
		filled = append(filled, point)
	}
	return filled, nil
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

//
