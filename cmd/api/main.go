// @title Shorten URL API
// @version 1.0
// @description API for creating and managing short URLs.
// @host localhost:8081
// @BasePath /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Enter a JWT as: Bearer <token>
package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	_ "github.com/Baroneee/new-shortern-url/docs"
	"github.com/Baroneee/new-shortern-url/internal/app/handler"
	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"github.com/Baroneee/new-shortern-url/internal/app/repository"
	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/Baroneee/new-shortern-url/internal/server"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func main() {
	databaseURL := env("DATABASE_URL", "postgres://admin:admin@127.0.0.1:5434/bookmark?sslmode=disable")
	db, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		log.Fatalf("connect PostgreSQL: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.ShortLink{},
		&model.RevokedToken{},
		&model.LinkClickEvent{},
		&model.LinkDailyMetric{},
		&model.LinkUniqueVisitor{},
		&model.LinkTag{},
	); err != nil {
		log.Fatalf("migrate PostgreSQL schema: %v", err)
	}
	jwt, err := server.LoadJWTFromEnvironment()
	if err != nil {
		log.Fatalf("load RSA JWT keys: %v", err)
	}

	userRepository := repository.NewUserRepository(db)
	revokedRepository := repository.NewRevokedTokenRepository(db)
	linkRepository := repository.NewShortLinkRepository(db)
	analyticsRepository := repository.NewAnalyticsRepository(db)
	userService := service.NewUserService(userRepository, revokedRepository, jwt)
	linkService := service.NewLinkService(linkRepository)
	analyticsService := service.NewAnalyticsService(analyticsRepository)
	if err := handler.ValidatePublicBaseURL(os.Getenv("PUBLIC_BASE_URL")); err != nil {
		log.Fatalf("configure public URL: %v", err)
	}
	userHandler := handler.NewUserHandler(userService)
	linkHandler := handler.NewLinkHandler(linkService, analyticsRepository)
	analyticsHandler := handler.NewAnalyticsHandler(analyticsService, analyticsRepository)

	port := env("APP_PORT", "8081")
	apiServer := server.New(jwt, userRepository, revokedRepository, userHandler, linkHandler, analyticsHandler)
	if value := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); value != "" {
		proxies := strings.Split(value, ",")
		for i := range proxies {
			proxies[i] = strings.TrimSpace(proxies[i])
		}
		if err := apiServer.ConfigureTrustedProxies(proxies); err != nil {
			log.Fatalf("configure trusted proxies: %v", err)
		}
	}
	httpServer := &http.Server{
		Addr:              ":" + port,
		Handler:           apiServer,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("API listening on :%s", port)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("start API: %v", err)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

//
