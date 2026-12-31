package service

import (
	"context"
	"errors"

	"github.com/Baroneee/new-shortern-url/internal/app/model"
)

var ErrAnalyticsTagNotFound = errors.New("analytics tag not found")
var ErrAnalyticsTagExists = errors.New("analytics tag already exists")

type AnalyticsEventPage struct {
	Data       []model.LinkClickEvent `json:"data"`
	Pagination LinkPagination         `json:"pagination"`
}

type AnalyticsTagBreakdown struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Clicks int64  `json:"clicks"`
}

type AnalyticsDetailsRepository interface {
	ListEvents(context.Context, AnalyticsQuery, int, int) (*AnalyticsEventPage, error)
	TagBreakdown(context.Context, AnalyticsQuery) ([]AnalyticsTagBreakdown, error)
	ListTags(context.Context, AnalyticsQuery) ([]model.LinkTag, error)
	CreateTag(context.Context, AnalyticsQuery, string, string) (*model.LinkTag, error)
	UpdateTag(context.Context, AnalyticsQuery, string, string, string) (*model.LinkTag, error)
	DeleteTag(context.Context, AnalyticsQuery, string) error
}
