package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/gin-gonic/gin"
)

type analyticsTestService struct{ query service.AnalyticsQuery }

func (s *analyticsTestService) Overview(_ context.Context, q service.AnalyticsQuery) (*service.AnalyticsOverview, error) {
	s.query = q
	return &service.AnalyticsOverview{}, nil
}
func (*analyticsTestService) TimeSeries(context.Context, service.AnalyticsQuery) ([]service.AnalyticsTimePoint, error) {
	return nil, nil
}
func (*analyticsTestService) Channels(context.Context, service.AnalyticsQuery) ([]service.AnalyticsDimension, error) {
	return nil, nil
}
func (*analyticsTestService) UTM(context.Context, service.AnalyticsQuery) ([]service.AnalyticsDimension, error) {
	return nil, nil
}
func (*analyticsTestService) Geo(context.Context, service.AnalyticsQuery) ([]service.AnalyticsDimension, error) {
	return nil, nil
}
func (*analyticsTestService) Devices(context.Context, service.AnalyticsQuery) ([]service.AnalyticsDimension, error) {
	return nil, nil
}

func TestAnalyticsQueryValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	svc := &analyticsTestService{}
	router := gin.New()
	router.GET("/links/:code", NewAnalyticsHandler(svc).Overview)
	tests := []struct {
		query  string
		status int
	}{
		{"?from=invalid", 400},
		{"?to=", 400},
		{"?from=2025-01-02T00:00:00Z&to=2025-01-01T00:00:00Z", 400},
		{"?humanOnly=maybe", 400},
		{"?utmDimension=invalid", 400},
		{"?from=2025-01-01T00:00:00Z&to=2025-01-02T00:00:00Z&humanOnly=false", 200},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/links/code"+tt.query, nil))
			if recorder.Code != tt.status {
				t.Fatalf("status = %d, want %d; body %s", recorder.Code, tt.status, recorder.Body)
			}
		})
	}
	if svc.query.HumanOnly || !svc.query.From.Equal(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected query: %+v", svc.query)
	}
}

func TestUserAgentAndAttribution(t *testing.T) {
	device, osName, osVersion, browser, browserVersion := parseUserAgent("Mozilla/5.0 (Linux; Android 13; Mobile) Chrome/120.0.1")
	if device != "mobile" || osName != "Android" || osVersion != "13" || browser != "Chrome" || browserVersion != "120.0.1" {
		t.Fatalf("unexpected UA: %s %s %s %s %s", device, osName, osVersion, browser, browserVersion)
	}
	device, _, _, _, _ = parseUserAgent("")
	if device != "unknown" {
		t.Fatalf("unknown UA device = %s", device)
	}
	if got := classifyAttribution("", "cpc"); got != "paid" {
		t.Fatalf("UTM channel = %s", got)
	}
	if human, category := classifyBot("Discordbot"); human || category != "preview" {
		t.Fatalf("bot classification = %t %s", human, category)
	}
}
