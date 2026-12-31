package service

import (
	"context"
	"crypto/rand"
	"errors"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/model"
)

const (
	defaultLinkTTL            = time.Hour
	defaultCodeLength         = 7
	maxCodeGenerationAttempts = 10
)

var (
	validCustomCode               = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	codeAlphabet                  = []byte("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")
	ErrInvalidCustomCode          = errors.New("invalid custom code")
	ErrUrlDoesNotExist            = errors.New("url does not exist")
	ErrLinkNotFound               = errors.New("short link not found")
	ErrShortLinkCodeAlreadyExists = errors.New("short link code already exists")
	ErrCodeGenerationFailed       = errors.New("unable to generate a unique short link code")
)

type CreateLinkInput struct {
	UserID     string
	URL        string
	ExpireTime time.Duration
	Label      string
	CustomCode string
}

type LinkSearchInput struct {
	Page     int
	PageSize int
	Code     string
	Label    string
	URL      string
	TagKey   string
	TagValue string
	UserID   string
	Role     string
}

type LinkPagination struct {
	Page       int   `json:"page"`
	PageSize   int   `json:"pageSize"`
	Total      int64 `json:"total"`
	TotalPages int64 `json:"totalPages"`
}

type LinkSearchResult struct {
	Data       []model.ShortLink `json:"data"`
	Pagination LinkPagination    `json:"pagination"`
}

type UpdateLinkInput struct {
	Code  string
	Label *string
}

type LinkService interface {
	Create(ctx context.Context, input CreateLinkInput) (*model.ShortLink, error)
	Search(ctx context.Context, input LinkSearchInput) (*LinkSearchResult, error)
	Redirect(ctx context.Context, code string) (*model.ShortLink, error)
	Update(ctx context.Context, currentCode, userID string, input UpdateLinkInput) error
}

type LinkRepository interface {
	Create(ctx context.Context, link *model.ShortLink) error
	GetByCode(ctx context.Context, code string) (*model.ShortLink, error)
	Search(ctx context.Context, input LinkSearchInput) ([]model.ShortLink, int64, error)
	Update(ctx context.Context, currentCode, userID string, updates map[string]interface{}) (bool, error)
}

type ClickRecorder interface {
	RecordRedirect(ctx context.Context, event *model.LinkClickEvent) error
}

type linkService struct {
	links LinkRepository
}

func NewLinkService(links LinkRepository) LinkService {
	return &linkService{links: links}
}

func (s *linkService) Create(ctx context.Context, input CreateLinkInput) (*model.ShortLink, error) {
	ttl := defaultLinkTTL
	if input.ExpireTime > 0 {
		ttl = input.ExpireTime
	}
	custom := input.CustomCode != ""
	if custom && !validCustomCode.MatchString(input.CustomCode) {
		return nil, ErrInvalidCustomCode
	}
	attempts := 1
	if !custom {
		attempts = maxCodeGenerationAttempts
	}

	for attempt := 0; attempt < attempts; attempt++ {
		code := input.CustomCode
		if !custom {
			var err error
			code, err = generateCode(defaultCodeLength)
			if err != nil {
				return nil, err
			}
		}

		link := &model.ShortLink{
			UserID:      input.UserID,
			Code:        code,
			OriginalURL: input.URL,
			Label:       input.Label,
			IsCustom:    custom,
			ExpiresAt:   time.Now().Add(ttl),
		}
		if err := s.links.Create(ctx, link); err != nil {
			if !custom && errors.Is(err, ErrShortLinkCodeAlreadyExists) {
				continue
			}
			return nil, err
		}
		return link, nil
	}
	return nil, ErrCodeGenerationFailed
}

func (s *linkService) Search(ctx context.Context, input LinkSearchInput) (*LinkSearchResult, error) {
	if input.Page == 0 {
		input.Page = 1
	}
	if input.PageSize == 0 {
		input.PageSize = 20
	}
	links, total, err := s.links.Search(ctx, LinkSearchInput{
		Page: input.Page, PageSize: input.PageSize,
		Code: strings.TrimSpace(input.Code), Label: strings.TrimSpace(input.Label), URL: strings.TrimSpace(input.URL),
		TagKey: strings.TrimSpace(input.TagKey), TagValue: strings.TrimSpace(input.TagValue),
		UserID: input.UserID, Role: input.Role,
	})
	if err != nil {
		return nil, err
	}
	totalPages := int64(0)
	if total > 0 {
		totalPages = (total + int64(input.PageSize) - 1) / int64(input.PageSize)
	}
	return &LinkSearchResult{Data: links, Pagination: LinkPagination{
		Page: input.Page, PageSize: input.PageSize, Total: total, TotalPages: totalPages,
	}}, nil
}

func (s *linkService) Redirect(ctx context.Context, code string) (*model.ShortLink, error) {
	return s.links.GetByCode(ctx, code)
}

func (s *linkService) Update(ctx context.Context, currentCode, userID string, input UpdateLinkInput) error {
	updates := map[string]interface{}{}
	if input.Code != "" {
		if !validCustomCode.MatchString(input.Code) {
			return ErrInvalidCustomCode
		}
		updates["code"] = input.Code
		updates["is_custom"] = true
	}
	if input.Label != nil {
		updates["label"] = *input.Label
	}
	found, err := s.links.Update(ctx, currentCode, userID, updates)
	if err != nil {
		return err
	}
	if !found {
		return ErrLinkNotFound
	}
	return nil
}

func generateCode(length int) (string, error) {
	code := make([]byte, length)
	for i := range code {
		index, err := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		if err != nil {
			return "", err
		}
		code[i] = codeAlphabet[index.Int64()]
	}
	return string(code), nil
}

//
