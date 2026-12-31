package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Baroneee/new-shortern-url/internal/app/handler"
)

func TestAnalyticsAndTagsRequireAuthentication(t *testing.T) {
	server := New(nil, nil, nil, handler.NewUserHandler(nil), handler.NewLinkHandler(nil), handler.NewAnalyticsHandler(nil))
	for _, path := range []string{
		"/v1/links/example/analytics/overview",
		"/v1/links/example/analytics/events",
		"/v1/links/example/tags",
		"/v1/analytics/tags",
	} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			server.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", response.Code)
			}
		})
	}
}
