package repository

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/handler"
	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAnalyticsPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("ANALYTICS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set ANALYTICS_TEST_DATABASE_URL to a disposable database named analytics_integration_*")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var databaseName string
	if err := db.Raw("SELECT current_database()").Scan(&databaseName).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(databaseName, "analytics_integration_") {
		t.Fatal("refusing to migrate a database not named analytics_integration_*")
	}
	if err := db.AutoMigrate(&model.User{}, &model.ShortLink{}, &model.LinkClickEvent{}, &model.LinkDailyMetric{}, &model.LinkUniqueVisitor{}, &model.LinkTag{}); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	user := model.User{ID: id, Username: id, Email: id + "@example.test", DisplayName: "integration", Password: "unused", Role: "user"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	link := model.ShortLink{UserID: id, Code: id, OriginalURL: "https://example.test", ExpiresAt: time.Now().Add(time.Hour)}
	if err := db.Create(&link).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewAnalyticsRepository(db)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(24 * time.Hour).Add(12 * time.Hour)
	const clients = 20
	errs := make(chan error, clients)
	var wg sync.WaitGroup
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- repo.RecordRedirect(ctx, &model.LinkClickEvent{
				ShortLinkID: link.ID, ClickedAt: base.Add(time.Duration(i) * time.Second),
				VisitorHash: strings.Repeat("a", 64), IsHuman: true, Channel: "direct",
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var visitor model.LinkUniqueVisitor
	if err := db.Where("short_link_id = ?", link.ID).First(&visitor).Error; err != nil {
		t.Fatal(err)
	}
	if !visitor.FirstSeenAt.Equal(base) || !visitor.LastSeenAt.Equal(base.Add((clients-1)*time.Second)) {
		t.Fatalf("visitor timestamps = %s, %s", visitor.FirstSeenAt, visitor.LastSeenAt)
	}
	var metric model.LinkDailyMetric
	if err := db.Where("short_link_id = ?", link.ID).First(&metric).Error; err != nil {
		t.Fatal(err)
	}
	if metric.TotalClicks != clients || metric.UniqueClicks != 1 || metric.HumanClicks != clients {
		t.Fatalf("unexpected metric: %+v", metric)
	}
	query := service.AnalyticsQuery{Code: link.Code, UserID: id, From: base.Add(10 * time.Second), To: base.Add(time.Minute), HumanOnly: true}
	overview, err := repo.Overview(ctx, query)
	if err != nil {
		t.Fatal(err)
	}
	if overview.TotalClicks != 10 || overview.FirstClickInRange == nil || !overview.FirstClickInRange.Equal(base.Add(10*time.Second)) || overview.FirstClickEver == nil || !overview.FirstClickEver.Equal(base) {
		t.Fatalf("unexpected overview: %+v", overview)
	}
	points, err := service.NewAnalyticsService(repo).TimeSeries(ctx, service.AnalyticsQuery{
		Code: link.Code, UserID: id, From: base.Add(-time.Hour), To: base.Add(time.Hour), Interval: "hour", HumanOnly: true,
	})
	if err != nil || len(points) != 3 || points[0].TotalClicks != 0 || points[1].TotalClicks != clients || points[2].TotalClicks != 0 {
		t.Fatalf("time series = %+v, %v", points, err)
	}
	page, err := repo.ListEvents(ctx, query, 1, 3)
	if err != nil || len(page.Data) != 3 || page.Pagination.Total != 10 {
		t.Fatalf("event page: %+v, %v", page, err)
	}
	tag, err := repo.CreateTag(ctx, query, "team", "growth")
	if err != nil {
		t.Fatal(err)
	}
	links, total, err := NewShortLinkRepository(db).Search(ctx, service.LinkSearchInput{
		UserID: id, Page: 1, PageSize: 20, TagKey: "team", TagValue: "growth",
	})
	if err != nil || total != 1 || len(links) != 1 || links[0].ID != link.ID {
		t.Fatalf("tag search = %v, %d, %v", links, total, err)
	}
	breakdown, err := repo.TagBreakdown(ctx, query)
	if err != nil || len(breakdown) != 1 || breakdown[0].Key != "team" || breakdown[0].Value != "growth" || breakdown[0].Clicks != 10 {
		t.Fatalf("tag breakdown = %+v, %v", breakdown, err)
	}
	if _, err := repo.CreateTag(ctx, query, "team", "growth"); !errors.Is(err, service.ErrAnalyticsTagExists) {
		t.Fatalf("duplicate tag: %v", err)
	}
	other := query
	other.UserID = uuid.NewString()
	breakdown, err = repo.TagBreakdown(ctx, other)
	if err != nil || len(breakdown) != 0 {
		t.Fatalf("other user tag breakdown = %+v, %v", breakdown, err)
	}
	if _, err := repo.ListTags(ctx, other); !errors.Is(err, service.ErrAnalyticsLinkNotFound) {
		t.Fatalf("other user read: %v", err)
	}
	other.Role = model.RoleAdmin
	if _, err := repo.ListTags(ctx, other); err != nil {
		t.Fatalf("admin read: %v", err)
	}
	if _, err := repo.UpdateTag(ctx, other, tag.ID, "team", "other"); !errors.Is(err, service.ErrAnalyticsLinkNotFound) {
		t.Fatalf("admin write to another user's tag: %v", err)
	}
	if _, err := repo.UpdateTag(ctx, query, tag.ID, "team", "product"); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteTag(ctx, query, tag.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteTag(ctx, query, tag.ID); !errors.Is(err, service.ErrAnalyticsTagNotFound) {
		t.Fatal(fmt.Errorf("second delete: %w", err))
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(handler.UserIDContextKey, id)
		c.Set(handler.UserRoleContextKey, model.RoleUser)
		c.Next()
	})
	linkHandler := handler.NewLinkHandler(service.NewLinkService(NewShortLinkRepository(db)), repo)
	analyticsHandler := handler.NewAnalyticsHandler(service.NewAnalyticsService(repo), repo)
	router.GET("/r/:code", linkHandler.Redirect)
	router.GET("/links/:code/overview", analyticsHandler.Overview)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/r/"+link.Code, nil))
	if response.Code != http.StatusFound {
		t.Fatalf("redirect: %d", response.Code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int64
		if err := db.Model(&model.LinkClickEvent{}).Where("short_link_id = ?", link.ID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == clients+1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("async event count = %d", count)
		}
		time.Sleep(10 * time.Millisecond)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/links/"+link.Code+"/overview?humanOnly=false", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", response.Code, response.Body)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/r/no-such-link", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing redirect: %d", response.Code)
	}
	expired := model.ShortLink{UserID: id, Code: uuid.NewString(), OriginalURL: "https://example.test", ExpiresAt: time.Now().Add(-time.Hour)}
	if err := db.Create(&expired).Error; err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/r/"+expired.Code, nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("expired redirect: %d", response.Code)
	}
}
