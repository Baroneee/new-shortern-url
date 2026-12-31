package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/gin-gonic/gin"
)

type failingClickRecorder struct{ done chan struct{} }

type channelClickRecorder struct{ events chan *model.LinkClickEvent }

func (r channelClickRecorder) RecordRedirect(_ context.Context, event *model.LinkClickEvent) error {
	r.events <- event
	return nil
}

func TestRedirectUsesOnlyTrustedProxyHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		name       string
		proxies    []string
		expectedIP string
	}{
		{"untrusted", nil, "192.0.2.1"},
		{"trusted", []string{"192.0.2.1"}, "198.51.100.2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			events := make(chan *model.LinkClickEvent, 1)
			router := gin.New()
			if err := router.SetTrustedProxies(tt.proxies); err != nil {
				t.Fatal(err)
			}
			link := &model.ShortLink{ID: "test-link", OriginalURL: "https://example.test", ExpiresAt: time.Now().Add(time.Hour)}
			router.GET("/redirect/:code", NewLinkHandler(&redirectTestLinkService{link: link}, channelClickRecorder{events}).Redirect)
			request := httptest.NewRequest(http.MethodGet, "/redirect/test", nil)
			request.RemoteAddr = "192.0.2.1:1234"
			request.Header.Set("X-Forwarded-For", "198.51.100.2")
			request.Header.Set("User-Agent", "test-agent")
			router.ServeHTTP(httptest.NewRecorder(), request)
			select {
			case event := <-events:
				if event.VisitorHash != hashVisitor(tt.expectedIP, "test-agent", link.ID) {
					t.Fatal("visitor hash did not use expected client IP")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("analytics recorder was not called")
			}
		})
	}
}

func TestValidatePublicBaseURL(t *testing.T) {
	for _, tt := range []struct {
		value string
		valid bool
	}{
		{"", true}, {"https://example.test/path", true}, {"example.test", false},
		{"https://example.test/?x=1", false}, {"ftp://example.test", false},
	} {
		if got := ValidatePublicBaseURL(tt.value) == nil; got != tt.valid {
			t.Errorf("ValidatePublicBaseURL(%q) valid = %t", tt.value, got)
		}
	}
}

func (r failingClickRecorder) RecordRedirect(context.Context, *model.LinkClickEvent) error {
	defer close(r.done)
	return errors.New("test analytics failure")
}

func TestRedirectStillSucceedsWhenCaptureFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := failingClickRecorder{done: make(chan struct{})}
	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		t.Fatal(err)
	}
	router.GET("/redirect/:code", NewLinkHandler(&redirectTestLinkService{link: &model.ShortLink{
		OriginalURL: "https://example.test", ExpiresAt: time.Now().Add(time.Hour),
	}}, recorder).Redirect)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/redirect/test", nil))
	if response.Code != http.StatusFound {
		t.Fatalf("status = %d", response.Code)
	}
	select {
	case <-recorder.done:
	case <-time.After(5 * time.Second):
		t.Fatal("analytics recorder was not called")
	}
}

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

//
