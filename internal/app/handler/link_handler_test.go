package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"github.com/gin-gonic/gin"
)

type redirectTestLinkService struct {
	link *model.ShortLink
}

func (*redirectTestLinkService) Create(context.Context, service.CreateLinkInput) (*model.ShortLink, error) {
	return nil, nil
}

func (*redirectTestLinkService) Search(context.Context, service.LinkSearchInput) (*service.LinkSearchResult, error) {
	return nil, nil
}

func (s *redirectTestLinkService) Redirect(context.Context, string) (*model.ShortLink, error) {
	return s.link, nil
}

func (*redirectTestLinkService) Update(context.Context, string, string, service.UpdateLinkInput) error {
	return nil
}

func TestRedirectUsesTemporaryNoStoreResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	linkService := &redirectTestLinkService{link: &model.ShortLink{
		OriginalURL: "https://example.com/destination",
		ExpiresAt:   time.Now().Add(time.Hour),
	}}
	router := gin.New()
	router.GET("/redirect/:code", NewLinkHandler(linkService).Redirect)

	request := httptest.NewRequest(http.MethodGet, "/redirect/abc123", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusFound)
	}

	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if got := response.Header().Get("Location"); got != linkService.link.OriginalURL {
		t.Fatalf("Location = %q, want %q", got, linkService.link.OriginalURL)
	}
}

func TestRequestIPIgnoresForwardedHeaders(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/redirect/abc123", nil)
	request.RemoteAddr = "203.0.113.7:54321"
	request.Header.Set("X-Real-IP", "198.51.100.8")
	request.Header.Set("X-Forwarded-For", "192.0.2.9, 198.51.100.10")

	if got := requestIP(request); got != "203.0.113.7" {
		t.Fatalf("requestIP() = %q, want direct peer IP %q", got, "203.0.113.7")
	}
}
