package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"math/rand"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func main() {
	userCount := envInt("SEED_USERS", 5000)
	linksPerUser := envInt("SEED_LINKS_PER_USER", 5)
	clicksPerLink := envInt("SEED_CLICKS_PER_LINK", 30)
	clickDays := envInt("SEED_CLICK_DAYS", 30)
	tagsPerLink := envInt("SEED_TAGS_PER_LINK", 2)
	humanPercent := envInt("SEED_HUMAN_PERCENT", 90)
	resetSeed := envBool("SEED_RESET", false)
	if humanPercent < 0 || humanPercent > 100 {
		log.Fatalf("SEED_HUMAN_PERCENT must be between 0 and 100")
	}

	db, err := gorm.Open(postgres.Open(env("DATABASE_URL", "postgres://admin:admin@127.0.0.1:5434/bookmark?sslmode=disable")), &gorm.Config{})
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

	password, err := bcrypt.GenerateFromPassword([]byte("TestPassword123!"), bcrypt.DefaultCost)
	if err != nil {
		log.Fatalf("hash seed password: %v", err)
	}

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	now := time.Now().UTC().Truncate(time.Second)
	users := make([]model.User, 0, userCount)
	links := make([]model.ShortLink, 0, userCount*linksPerUser)
	for i := 0; i < userCount; i++ {
		id := uuid.NewString()
		users = append(users, model.User{
			ID:          id,
			Username:    fmt.Sprintf("seed_%05d_%s", i, uuid.NewString()[:8]),
			Email:       fmt.Sprintf("seed_%05d_%s@example.test", i, uuid.NewString()[:8]),
			DisplayName: fmt.Sprintf("Seed User %05d", i),
			Password:    string(password),
		})
		for j := 0; j < linksPerUser; j++ {
			suffix := uuid.NewString()[:12]
			sources := []string{"newsletter", "google", "instagram", "partner", "qr"}
			source := sources[rng.Intn(len(sources))]
			medium := []string{"email", "social", "cpc", "referral", "offline"}[rng.Intn(5)]
			campaign := fmt.Sprintf("seed_campaign_%02d", rng.Intn(12)+1)
			createdAt := now.Add(-time.Duration(clickDays) * 24 * time.Hour)
			createdAt = createdAt.Add(time.Duration(rng.Int63n(int64(24*time.Hour) + 1)))
			if createdAt.After(now) {
				createdAt = now
			}
			links = append(links, model.ShortLink{
				UserID: id,
				Code:   fmt.Sprintf("seed-%s", suffix),
				OriginalURL: fmt.Sprintf("https://example.test/%d/%d?sample=%d&utm_source=%s&utm_medium=%s&utm_campaign=%s&utm_content=seed-%d",
					i, j, rng.Intn(1000000), source, medium, campaign, rng.Intn(4)+1),
				Label:     fmt.Sprintf("Seed link %d", j+1),
				CreatedAt: createdAt,
				ExpiresAt: now.Add(365 * 24 * time.Hour),
			})
		}
	}

	totalDailyMetrics := 0
	if err := db.Transaction(func(tx *gorm.DB) error {
		if resetSeed {
			seedLinkSubquery := "SELECT id FROM short_links WHERE code LIKE 'seed-%'"
			if err := tx.Exec("DELETE FROM link_click_events WHERE short_link_id IN (" + seedLinkSubquery + ")").Error; err != nil {
				return err
			}
			if err := tx.Exec("DELETE FROM link_daily_metrics WHERE short_link_id IN (" + seedLinkSubquery + ")").Error; err != nil {
				return err
			}
			if err := tx.Exec("DELETE FROM link_unique_visitors WHERE short_link_id IN (" + seedLinkSubquery + ")").Error; err != nil {
				return err
			}
			if err := tx.Exec("DELETE FROM link_tags WHERE short_link_id IN (" + seedLinkSubquery + ")").Error; err != nil {
				return err
			}
			if err := tx.Where("code LIKE ?", "seed-%").Delete(&model.ShortLink{}).Error; err != nil {
				return err
			}
			if err := tx.Where("username LIKE ?", "seed_%").Delete(&model.User{}).Error; err != nil {
				return err
			}
		}
		if err := tx.CreateInBatches(&users, 500).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(&links, 2000).Error; err != nil {
			return err
		}

		tags := make([]model.LinkTag, 0, len(links)*tagsPerLink)
		events := make([]model.LinkClickEvent, 0, 5000)
		visitors := make([]model.LinkUniqueVisitor, 0, 5000)
		metrics := make(map[string]*model.LinkDailyMetric)
		uniqueVisitors := make(map[string]bool)
		uniqueVisitorsByDay := make(map[string]bool)

		flushEvents := func() error {
			if len(events) == 0 {
				return nil
			}
			if err := tx.CreateInBatches(&events, 500).Error; err != nil {
				return err
			}
			events = events[:0]
			return nil
		}
		flushVisitors := func() error {
			if len(visitors) == 0 {
				return nil
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&visitors, 500).Error; err != nil {
				return err
			}
			visitors = visitors[:0]
			return nil
		}

		for _, link := range links {
			for tagIndex := 0; tagIndex < tagsPerLink; tagIndex++ {
				keys := []string{"channel", "team", "campaign", "region", "placement"}
				key := keys[tagIndex%len(keys)]
				values := map[string][]string{
					"channel":   {"social", "email", "search", "direct"},
					"team":      {"growth", "marketing", "creator", "partner"},
					"campaign":  {"spring", "summer", "launch", "evergreen"},
					"region":    {"north-america", "emea", "apac", "latam"},
					"placement": {"header", "story", "footer", "ad"},
				}
				valueOptions := values[key]
				tags = append(tags, model.LinkTag{
					ShortLinkID: link.ID,
					Key:         key,
					Value:       valueOptions[rng.Intn(len(valueOptions))],
				})
			}

			visitorPool := rng.Intn(8) + 2
			for clickIndex := 0; clickIndex < clicksPerLink; clickIndex++ {
				span := now.Sub(link.CreatedAt)
				clickedAt := link.CreatedAt
				if span > 0 {
					clickedAt = link.CreatedAt.Add(time.Duration(rng.Int63n(int64(span) + 1))).Truncate(time.Minute)
				}
				if clickedAt.Before(link.CreatedAt) {
					clickedAt = link.CreatedAt
				}
				seenDate := time.Date(clickedAt.UTC().Year(), clickedAt.UTC().Month(), clickedAt.UTC().Day(), 0, 0, 0, 0, time.UTC)

				isHuman := rng.Intn(100) < humanPercent
				botCategory := ""
				uaProfile := struct {
					ua, device, os, browser string
				}{}
				if !isHuman {
					botProfiles := []struct {
						ua, category string
					}{
						{"Slackbot-LinkExpanding 1.0 (+https://slack.com)", "preview"},
						{"facebookexternalhit/1.1", "preview"},
						{"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", "search-indexer"},
						{"Mozilla/5.0 (compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm)", "search-indexer"},
						{"Pingdom.com_bot_version_1.4", "monitor"},
						{"Mozilla/5.0 (compatible; SemrushBot/7~bl)", "seo-indexer"},
					}
					profile := botProfiles[rng.Intn(len(botProfiles))]
					botCategory = profile.category
					uaProfile.ua = profile.ua
					uaProfile.device = "crawler"
					uaProfile.os = "Unknown"
					uaProfile.browser = "Bot"
				}

				channelOptions := []string{"direct", "social", "email", "search", "website", "messaging", "qr"}
				channel := channelOptions[rng.Intn(len(channelOptions))]
				referrerHost := ""
				referrer := ""
				switch channel {
				case "social":
					hosts := []string{"facebook.com", "instagram.com", "x.com", "linkedin.com", "tiktok.com"}
					referrerHost = hosts[rng.Intn(len(hosts))]
				case "email":
					hosts := []string{"gmail.com", "outlook.com", "mail.google.com"}
					referrerHost = hosts[rng.Intn(len(hosts))]
				case "search":
					hosts := []string{"google.com", "bing.com", "duckduckgo.com"}
					referrerHost = hosts[rng.Intn(len(hosts))]
				case "website":
					hosts := []string{"example.org", "blog.example.net", "news.example.com"}
					referrerHost = hosts[rng.Intn(len(hosts))]
				case "messaging":
					referrerHost = ""
				case "qr":
					referrerHost = ""
				}
				if referrerHost != "" {
					referrer = "https://" + referrerHost + "/campaign"
				}

				if isHuman {
					humanUserAgents := []struct {
						ua, device, os, browser string
					}{
						{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1", "mobile", "iOS", "Safari"},
						{"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/126.0 Mobile Safari/537.36", "mobile", "Android", "Chrome"},
						{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126.0 Safari/537.36", "desktop", "Windows", "Chrome"},
						{"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15 Safari/17.5", "desktop", "macOS", "Safari"},
						{"Mozilla/5.0 (iPad; CPU OS 17_5 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1", "tablet", "iOS", "Safari"},
					}
					uaProfile = humanUserAgents[rng.Intn(len(humanUserAgents))]
				}
				visitorNumber := rng.Intn(visitorPool)
				visitorSource := fmt.Sprintf("%s|%d", link.ID, visitorNumber)
				hash := sha256.Sum256([]byte(visitorSource))
				visitorHash := hex.EncodeToString(hash[:])

				uniqueKey := link.ID + "|" + visitorHash
				isUnique := !uniqueVisitors[uniqueKey]
				if isUnique {
					uniqueVisitors[uniqueKey] = true
					visitors = append(visitors, model.LinkUniqueVisitor{
						ShortLinkID: link.ID,
						VisitorHash: visitorHash,
						SeenDate:    seenDate,
						FirstSeenAt: clickedAt,
						LastSeenAt:  clickedAt,
					})
				} else {
					foundVisitorRow := false
					for visitorIndex := range visitors {
						if visitors[visitorIndex].ShortLinkID == link.ID && visitors[visitorIndex].VisitorHash == visitorHash && visitors[visitorIndex].SeenDate.Equal(seenDate) {
							foundVisitorRow = true
							if clickedAt.After(visitors[visitorIndex].LastSeenAt) {
								visitors[visitorIndex].LastSeenAt = clickedAt
							}
							if clickedAt.Before(visitors[visitorIndex].FirstSeenAt) {
								visitors[visitorIndex].FirstSeenAt = clickedAt
							}
							break
						}
					}
					if !foundVisitorRow {
						visitors = append(visitors, model.LinkUniqueVisitor{
							ShortLinkID: link.ID,
							VisitorHash: visitorHash,
							SeenDate:    seenDate,
							FirstSeenAt: clickedAt,
							LastSeenAt:  clickedAt,
						})
					}
				}

				geos := []struct{ country, region, city string }{
					{"US", "California", "San Francisco"},
					{"US", "New York", "New York"},
					{"VN", "Ho Chi Minh City", "Ho Chi Minh City"},
					{"VN", "Ha Noi", "Ha Noi"},
					{"JP", "Tokyo", "Tokyo"},
					{"GB", "England", "London"},
					{"DE", "Berlin", "Berlin"},
					{"", "", ""},
				}
				geo := geos[rng.Intn(len(geos))]

				utmSource, utmMedium, utmCampaign, utmTerm, utmContent := parseSeedUTM(link.OriginalURL)
				event := model.LinkClickEvent{
					ShortLinkID:     link.ID,
					ClickedAt:       clickedAt,
					VisitorHash:     visitorHash,
					IsUnique:        isUnique,
					IsHuman:         isHuman,
					BotCategory:     botCategory,
					Referrer:        referrer,
					ReferrerHost:    referrerHost,
					Channel:         channel,
					UTMSource:       utmSource,
					UTMMedium:       utmMedium,
					UTMCampaign:     utmCampaign,
					UTMTerm:         utmTerm,
					UTMContent:      utmContent,
					CountryCode:     geo.country,
					Region:          geo.region,
					City:            geo.city,
					DeviceType:      uaProfile.device,
					OperatingSystem: uaProfile.os,
					Browser:         uaProfile.browser,
					IsInAppBrowser:  channel == "social" && rng.Intn(3) == 0,
				}
				events = append(events, event)

				metricKey := link.ID + "|" + seenDate.Format("2006-01-02")
				metric := metrics[metricKey]
				if metric == nil {
					metric = &model.LinkDailyMetric{
						ShortLinkID: link.ID,
						Date:        seenDate,
					}
					metrics[metricKey] = metric
				}
				metric.TotalClicks++
				if isHuman {
					metric.HumanClicks++
				} else {
					metric.BotClicks++
				}
				dailyUniqueKey := link.ID + "|" + visitorHash + "|" + seenDate.Format("2006-01-02")
				if !uniqueVisitorsByDay[dailyUniqueKey] {
					uniqueVisitorsByDay[dailyUniqueKey] = true
					metric.UniqueClicks++
				}
				if metric.FirstClickedAt == nil || clickedAt.Before(*metric.FirstClickedAt) {
					metric.FirstClickedAt = &clickedAt
				}

				if len(events) >= 500 {
					if err := flushEvents(); err != nil {
						return err
					}
				}
				if len(visitors) >= 500 {
					if err := flushVisitors(); err != nil {
						return err
					}
				}
			}
		}

		if len(tags) > 0 {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&tags, 5000).Error; err != nil {
				return err
			}
		}
		if err := flushEvents(); err != nil {
			return err
		}
		if err := flushVisitors(); err != nil {
			return err
		}

		dailyMetrics := make([]model.LinkDailyMetric, 0, len(metrics))
		for _, metric := range metrics {
			dailyMetrics = append(dailyMetrics, *metric)
		}
		if len(dailyMetrics) > 0 {
			if err := tx.CreateInBatches(&dailyMetrics, 5000).Error; err != nil {
				return err
			}
		}
		totalDailyMetrics = len(dailyMetrics)
		return nil
	}); err != nil {
		log.Fatalf("insert seed data: %v", err)
	}

	log.Printf("Seeded %d users, %d short links, %d tags, %d click events, %d daily metrics",
		len(users), len(links), len(links)*tagsPerLink, len(links)*clicksPerLink, totalDailyMetrics)
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		log.Fatalf("%s must be true or false", key)
	}
	return parsed
}

func parseSeedUTM(destination string) (source, medium, campaign, term, content string) {
	parsed, err := url.Parse(destination)
	if err != nil {
		return "", "", "", "", ""
	}
	query := parsed.Query()
	return query.Get("utm_source"), query.Get("utm_medium"), query.Get("utm_campaign"), query.Get("utm_term"), query.Get("utm_content")
}

func hasVisitorRow(visitors []model.LinkUniqueVisitor, shortLinkID, visitorHash string, seenDate time.Time) bool {
	for _, visitor := range visitors {
		if visitor.ShortLinkID == shortLinkID && visitor.VisitorHash == visitorHash && visitor.SeenDate.Equal(seenDate) {
			return true
		}
	}
	return false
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
