package main

import (
	"fmt"
	"log"
	"math/rand"
	"os"
	"strconv"
	"time"

	"github.com/Baroneee/new-shortern-url/model"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func main() {
	userCount := envInt("SEED_USERS", 20000)
	linksPerUser := envInt("SEED_LINKS_PER_USER", 10)
	db, err := gorm.Open(postgres.Open(env("DATABASE_URL", "postgres://admin:admin@127.0.0.1:5434/bookmark?sslmode=disable")), &gorm.Config{})
	if err != nil {
		log.Fatalf("connect PostgreSQL: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.ShortLink{}); err != nil {
		log.Fatalf("migrate PostgreSQL schema: %v", err)
	}
	password, err := bcrypt.GenerateFromPassword([]byte("TestPassword123!"), bcrypt.DefaultCost)
	if err != nil {
		log.Fatalf("hash seed password: %v", err)
	}
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	users := make([]model.User, 0, userCount)
	links := make([]model.ShortLink, 0, userCount*linksPerUser)
	for i := 0; i < userCount; i++ {
		id := uuid.NewString()
		users = append(users, model.User{
			ID: id, Username: fmt.Sprintf("seed_%05d_%s", i, uuid.NewString()[:8]),
			Email:       fmt.Sprintf("seed_%05d_%s@example.test", i, uuid.NewString()[:8]),
			DisplayName: fmt.Sprintf("Seed User %05d", i), Password: string(password),
		})
		for j := 0; j < linksPerUser; j++ {
			suffix := uuid.NewString()[:12]
			links = append(links, model.ShortLink{
				UserID: id, Code: fmt.Sprintf("seed-%s", suffix),
				OriginalURL: fmt.Sprintf("https://example.test/%d/%d?sample=%d", i, j, rng.Intn(1000000)),
				Label:       fmt.Sprintf("Seed link %d", j+1), ExpiresAt: time.Now().Add(365 * 24 * time.Hour),
			})
		}
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.CreateInBatches(&users, 500).Error; err != nil {
			return err
		}
		return tx.CreateInBatches(&links, 2000).Error
	}); err != nil {
		log.Fatalf("insert seed data: %v", err)
	}
	log.Printf("Seeded %d users and %d short links", len(users), len(links))
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		log.Fatalf("%s must be a positive integer", key)
	}
	return parsed
}
