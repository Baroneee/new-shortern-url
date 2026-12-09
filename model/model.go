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

func (s *ShortLink) BeforeCreate(tx *gorm.DB) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	return nil
}
