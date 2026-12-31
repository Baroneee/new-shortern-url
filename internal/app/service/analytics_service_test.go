package service

import (
	"context"
	"testing"
	"time"
)

type analyticsTestRepo struct{ points []AnalyticsTimePoint }

func (*analyticsTestRepo) Overview(context.Context, AnalyticsQuery) (*AnalyticsOverview, error) {
	return nil, nil
}
func (r *analyticsTestRepo) TimeSeries(context.Context, AnalyticsQuery) ([]AnalyticsTimePoint, error) {
	return r.points, nil
}
func (*analyticsTestRepo) Channels(context.Context, AnalyticsQuery) ([]AnalyticsDimension, error) {
	return nil, nil
}
func (*analyticsTestRepo) UTM(context.Context, AnalyticsQuery) ([]AnalyticsDimension, error) {
	return nil, nil
}
func (*analyticsTestRepo) Geo(context.Context, AnalyticsQuery) ([]AnalyticsDimension, error) {
	return nil, nil
}
func (*analyticsTestRepo) Devices(context.Context, AnalyticsQuery) ([]AnalyticsDimension, error) {
	return nil, nil
}

func TestTimeSeriesFillsUTCBuckets(t *testing.T) {
	start := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	repo := &analyticsTestRepo{points: []AnalyticsTimePoint{{Bucket: start.Add(time.Hour), TotalClicks: 3}}}
	got, err := NewAnalyticsService(repo).TimeSeries(context.Background(), AnalyticsQuery{
		From: start, To: start.Add(2 * time.Hour), Interval: "hour",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].TotalClicks != 0 || got[1].TotalClicks != 3 || got[2].TotalClicks != 0 {
		t.Fatalf("unexpected filled points: %+v", got)
	}
}

func TestTimeSeriesRejectsExcessiveBuckets(t *testing.T) {
	now := time.Now().UTC()
	_, err := NewAnalyticsService(&analyticsTestRepo{}).TimeSeries(context.Background(), AnalyticsQuery{
		From: now.Add(-10000 * time.Hour), To: now, Interval: "hour",
	})
	if err != ErrAnalyticsRangeTooLarge {
		t.Fatalf("got %v, want range error", err)
	}
}
