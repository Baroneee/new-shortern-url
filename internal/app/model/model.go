package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

type User struct {
	ID          string    `gorm:"type:uuid;primaryKey;column:id" json:"id"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	DisplayName string    `gorm:"type:varchar(100);not null" json:"display_name"`
	Username    string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"username"`
	Email       string    `gorm:"type:varchar(254);uniqueIndex;not null" json:"email"`
	Password    string    `gorm:"not null" json:"-"`
	Role        string    `gorm:"type:varchar(16);not null;default:user" json:"role"`
}

func (u *User) BeforeCreate(tx *gorm.DB) error {
	if u.ID == "" {
		u.ID = uuid.NewString()
	}
	return nil
}

type ShortLink struct {
	ID          string    `gorm:"type:uuid;primaryKey;column:id" json:"id"`
	UserID      string    `gorm:"type:uuid;index;not null;column:user_id" json:"userId"`
	User        User      `gorm:"foreignKey:UserID;references:ID" json:"-"`
	Code        string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"code"`
	OriginalURL string    `gorm:"type:text;not null;column:original_url" json:"originalUrl"`
	Label       string    `gorm:"type:varchar(100)" json:"label,omitempty"`
	IsCustom    bool      `gorm:"default:false;not null;column:is_custom" json:"isCustom"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"createdAt"`
	ExpiresAt   time.Time `gorm:"index;column:expires_at" json:"expiresAt,omitempty"`
}

type RevokedToken struct {
	JTI       string    `gorm:"type:uuid;primaryKey;column:jti"`
	ExpiresAt time.Time `gorm:"not null;index;column:expires_at"`
}

type LinkClickEvent struct {
	ID                     string    `gorm:"type:uuid;primaryKey;column:id" json:"id"`
	ShortLinkID            string    `gorm:"type:uuid;not null;index:idx_click_link_time,priority:1;column:short_link_id" json:"shortLinkId"`
	ClickedAt              time.Time `gorm:"not null;index:idx_click_link_time,priority:2;index:idx_click_link_human_time,priority:3;column:clicked_at" json:"clickedAt"`
	VisitorHash            string    `gorm:"type:char(64);not null;index:idx_click_link_visitor,priority:2;column:visitor_hash" json:"-"`
	IsUnique               bool      `gorm:"not null;column:is_unique" json:"isUnique"`
	IsHuman                bool      `gorm:"not null;index:idx_click_link_human_time,priority:2;column:is_human" json:"isHuman"`
	BotCategory            string    `gorm:"type:varchar(32);column:bot_category" json:"botCategory,omitempty"`
	Referrer               string    `gorm:"type:text;column:referrer" json:"-"`
	ReferrerHost           string    `gorm:"type:varchar(255);column:referrer_host" json:"referrerHost,omitempty"`
	Channel                string    `gorm:"type:varchar(32);not null;index:idx_click_link_channel,priority:2;column:channel" json:"channel"`
	UTMSource              string    `gorm:"type:varchar(255);column:utm_source" json:"utmSource,omitempty"`
	UTMMedium              string    `gorm:"type:varchar(255);column:utm_medium" json:"utmMedium,omitempty"`
	UTMCampaign            string    `gorm:"type:varchar(255);column:utm_campaign" json:"utmCampaign,omitempty"`
	UTMTerm                string    `gorm:"type:varchar(255);column:utm_term" json:"utmTerm,omitempty"`
	UTMContent             string    `gorm:"type:varchar(255);column:utm_content" json:"utmContent,omitempty"`
	CountryCode            string    `gorm:"type:char(2);index:idx_click_link_country,priority:2;column:country_code" json:"countryCode,omitempty"`
	Region                 string    `gorm:"type:varchar(128);column:region" json:"region,omitempty"`
	City                   string    `gorm:"type:varchar(128);column:city" json:"city,omitempty"`
	DeviceType             string    `gorm:"type:varchar(16);index:idx_click_link_device,priority:2;column:device_type" json:"deviceType,omitempty"`
	OperatingSystem        string    `gorm:"type:varchar(32);index:idx_click_link_device,priority:3;column:operating_system" json:"operatingSystem,omitempty"`
	OperatingSystemVersion string    `gorm:"type:varchar(32);column:operating_system_version" json:"operatingSystemVersion,omitempty"`
	Browser                string    `gorm:"type:varchar(64);index:idx_click_link_device,priority:4;column:browser" json:"browser,omitempty"`
	BrowserVersion         string    `gorm:"type:varchar(32);column:browser_version" json:"browserVersion,omitempty"`
	IsInAppBrowser         bool      `gorm:"not null;column:is_in_app_browser" json:"isInAppBrowser"`
	CreatedAt              time.Time `gorm:"autoCreateTime;column:created_at" json:"createdAt"`
}

type LinkDailyMetric struct {
	ShortLinkID    string     `gorm:"type:uuid;primaryKey;column:short_link_id" json:"shortLinkId"`
	Date           time.Time  `gorm:"type:date;primaryKey;not null;column:date" json:"date"`
	TotalClicks    int64      `gorm:"not null;default:0;column:total_clicks" json:"totalClicks"`
	HumanClicks    int64      `gorm:"not null;default:0;column:human_clicks" json:"humanClicks"`
	BotClicks      int64      `gorm:"not null;default:0;column:bot_clicks" json:"botClicks"`
	UniqueClicks   int64      `gorm:"not null;default:0;column:unique_clicks" json:"uniqueClicks"`
	FirstClickedAt *time.Time `gorm:"column:first_clicked_at" json:"firstClickedAt,omitempty"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime;column:updated_at" json:"updatedAt"`
}

type LinkUniqueVisitor struct {
	ShortLinkID string    `gorm:"type:uuid;primaryKey;index:idx_unique_visitor_link_seen,priority:1;column:short_link_id" json:"shortLinkId"`
	VisitorHash string    `gorm:"type:char(64);primaryKey;index:idx_unique_visitor_link_seen,priority:2;column:visitor_hash" json:"-"`
	SeenDate    time.Time `gorm:"type:date;primaryKey;index:idx_unique_visitor_link_seen,priority:3;column:seen_date" json:"seenDate"`
	FirstSeenAt time.Time `gorm:"not null;column:first_seen_at" json:"firstSeenAt"`
	LastSeenAt  time.Time `gorm:"not null;column:last_seen_at" json:"lastSeenAt"`
}

type LinkTag struct {
	ID          string    `gorm:"type:uuid;primaryKey;column:id" json:"id"`
	ShortLinkID string    `gorm:"type:uuid;not null;index;uniqueIndex:idx_link_tag,priority:1;column:short_link_id" json:"shortLinkId"`
	Key         string    `gorm:"type:varchar(64);not null;uniqueIndex:idx_link_tag,priority:2;column:key" json:"key"`
	Value       string    `gorm:"type:varchar(255);not null;uniqueIndex:idx_link_tag,priority:3;column:value" json:"value"`
	CreatedAt   time.Time `gorm:"autoCreateTime;column:created_at" json:"createdAt"`
}

func (s *ShortLink) BeforeCreate(tx *gorm.DB) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	return nil
}

func (e *LinkClickEvent) BeforeCreate(tx *gorm.DB) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	return nil
}

func (t *LinkTag) BeforeCreate(tx *gorm.DB) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	return nil
}
//
