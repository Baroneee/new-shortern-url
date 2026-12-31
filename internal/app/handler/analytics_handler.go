package handler

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AnalyticsHandler interface {
	Overview(c *gin.Context)
	TimeSeries(c *gin.Context)
	Channels(c *gin.Context)
	UTM(c *gin.Context)
	Geo(c *gin.Context)
	Devices(c *gin.Context)
	Events(c *gin.Context)
	TagBreakdown(c *gin.Context)
	ListTags(c *gin.Context)
	CreateTag(c *gin.Context)
	UpdateTag(c *gin.Context)
	DeleteTag(c *gin.Context)
}

type analyticsHandler struct {
	analytics service.AnalyticsService
	details   service.AnalyticsDetailsRepository
}

func NewAnalyticsHandler(analytics service.AnalyticsService, details ...service.AnalyticsDetailsRepository) AnalyticsHandler {
	handler := &analyticsHandler{analytics: analytics}
	if len(details) > 0 {
		handler.details = details[0]
	}
	return handler
}

func (h *analyticsHandler) query(c *gin.Context) (service.AnalyticsQuery, error) {
	from, to, err := analyticsRange(c)
	if err != nil {
		return service.AnalyticsQuery{}, err
	}
	humanOnly := true
	if value, ok := c.GetQuery("humanOnly"); ok {
		humanOnly, err = strconv.ParseBool(value)
		if err != nil || (value != "true" && value != "false") {
			return service.AnalyticsQuery{}, fmt.Errorf("humanOnly must be true or false")
		}
	}
	dimension := c.Query("utmDimension")
	switch dimension {
	case "", "source", "medium", "campaign", "term", "content":
	default:
		return service.AnalyticsQuery{}, fmt.Errorf("utmDimension must be source, medium, campaign, term or content")
	}
	return service.AnalyticsQuery{
		Code:         c.Param("code"),
		UserID:       c.GetString(UserIDContextKey),
		Role:         c.GetString(UserRoleContextKey),
		From:         from,
		To:           to,
		Interval:     c.Query("interval"),
		HumanOnly:    humanOnly,
		UTMDimension: dimension,
	}, nil
}

func analyticsRange(c *gin.Context) (time.Time, time.Time, error) {
	now := time.Now().UTC()
	to := now
	from := now.Add(-30 * 24 * time.Hour)
	if value, ok := c.GetQuery("from"); ok {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("from must be RFC3339")
		}
		from = parsed.UTC()
	}
	if value, ok := c.GetQuery("to"); ok {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("to must be RFC3339")
		}
		to = parsed.UTC()
	}
	if from.After(to) {
		return time.Time{}, time.Time{}, fmt.Errorf("from must not be later than to")
	}
	return from, to, nil
}

func (h *analyticsHandler) serve(c *gin.Context, fn func(service.AnalyticsQuery) (interface{}, error)) {
	query, err := h.query(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	result, err := fn(query)
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// Overview godoc
// @Summary Get short-link analytics overview
// @Tags analytics
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param from query string false "Start time in RFC3339 format"
// @Param to query string false "End time in RFC3339 format"
// @Param humanOnly query bool false "Include only human traffic" default(true)
// @Success 200 {object} service.AnalyticsOverview
// @Failure 404 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /v1/links/{code}/analytics/overview [get]
func (h *analyticsHandler) Overview(c *gin.Context) {
	h.serve(c, func(query service.AnalyticsQuery) (interface{}, error) {
		return h.analytics.Overview(c.Request.Context(), query)
	})
}

// TimeSeries godoc
// @Summary Get short-link analytics time series
// @Tags analytics
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param interval query string false "hour, day, or week" Enums(hour,day,week) default(day)
// @Param from query string false "Start time in RFC3339 format"
// @Param to query string false "End time in RFC3339 format"
// @Param humanOnly query bool false "Include only human traffic" default(true)
// @Success 200 {object} map[string][]service.AnalyticsTimePoint
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/analytics/timeseries [get]
func (h *analyticsHandler) TimeSeries(c *gin.Context) {
	h.serve(c, func(query service.AnalyticsQuery) (interface{}, error) {
		result, err := h.analytics.TimeSeries(c.Request.Context(), query)
		return gin.H{"data": result}, err
	})
}

// Channels godoc
// @Summary Get short-link channel breakdown
// @Tags analytics
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param from query string false "Start time in RFC3339 format"
// @Param to query string false "End time in RFC3339 format"
// @Param humanOnly query bool false "Include only human traffic" default(true)
// @Success 200 {object} map[string][]service.AnalyticsDimension
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/analytics/channels [get]
func (h *analyticsHandler) Channels(c *gin.Context) {
	h.serve(c, func(query service.AnalyticsQuery) (interface{}, error) {
		result, err := h.analytics.Channels(c.Request.Context(), query)
		return gin.H{"data": result}, err
	})
}

// UTM godoc
// @Summary Get short-link UTM breakdown
// @Tags analytics
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param from query string false "Start time in RFC3339 format"
// @Param to query string false "End time in RFC3339 format"
// @Param humanOnly query bool false "Include only human traffic" default(true)
// @Param utmDimension query string false "Optional UTM dimension" Enums(source,medium,campaign,term,content)
// @Success 200 {object} map[string][]service.AnalyticsDimension
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/analytics/utm [get]
func (h *analyticsHandler) UTM(c *gin.Context) {
	h.serve(c, func(query service.AnalyticsQuery) (interface{}, error) {
		result, err := h.analytics.UTM(c.Request.Context(), query)
		return gin.H{"data": result}, err
	})
}

// Geo godoc
// @Summary Get short-link geographic breakdown
// @Tags analytics
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param from query string false "Start time in RFC3339 format"
// @Param to query string false "End time in RFC3339 format"
// @Param humanOnly query bool false "Include only human traffic" default(true)
// @Success 200 {object} map[string][]service.AnalyticsDimension
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/analytics/geo [get]
func (h *analyticsHandler) Geo(c *gin.Context) {
	h.serve(c, func(query service.AnalyticsQuery) (interface{}, error) {
		result, err := h.analytics.Geo(c.Request.Context(), query)
		return gin.H{"data": result, "geoAvailable": false}, err
	})
}

// Devices godoc
// @Summary Get short-link device breakdown
// @Tags analytics
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param from query string false "Start time in RFC3339 format"
// @Param to query string false "End time in RFC3339 format"
// @Param humanOnly query bool false "Include only human traffic" default(true)
// @Success 200 {object} map[string][]service.AnalyticsDimension
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/analytics/devices [get]
func (h *analyticsHandler) Devices(c *gin.Context) {
	h.serve(c, func(query service.AnalyticsQuery) (interface{}, error) {
		result, err := h.analytics.Devices(c.Request.Context(), query)
		return gin.H{"data": result}, err
	})
}

func analyticsError(c *gin.Context, err error) {
	switch err {
	case service.ErrAnalyticsLinkNotFound:
		c.JSON(http.StatusNotFound, gin.H{"message": "Short link not found"})
	case service.ErrAnalyticsTagNotFound:
		c.JSON(http.StatusNotFound, gin.H{"message": "Tag not found"})
	case service.ErrAnalyticsTagExists:
		c.JSON(http.StatusConflict, gin.H{"message": "Tag already exists"})
	case service.ErrInvalidAnalyticsInterval:
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid analytics interval"})
	case service.ErrAnalyticsRangeTooLarge:
		c.JSON(http.StatusBadRequest, gin.H{"message": "Analytics range exceeds 10000 buckets"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to load analytics"})
	}
}

func (h *analyticsHandler) hasDetails(c *gin.Context) bool {
	if h.details == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"message": "Analytics details unavailable"})
		return false
	}
	return true
}

// Events godoc
// @Summary List analytics events for a link
// @Tags analytics
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param page query int false "Page" default(1)
// @Param pageSize query int false "Page size, maximum 100" default(20)
// @Param from query string false "Start time in RFC3339"
// @Param to query string false "End time in RFC3339"
// @Param humanOnly query bool false "Only human traffic" default(true)
// @Success 200 {object} service.AnalyticsEventPage
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/analytics/events [get]
func (h *analyticsHandler) Events(c *gin.Context) {
	if !h.hasDetails(c) {
		return
	}

	var pagination struct {
		Page     int `form:"page" binding:"omitempty,min=1"`
		PageSize int `form:"pageSize" binding:"omitempty,min=1,max=100"`
	}
	if err := c.ShouldBindQuery(&pagination); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid pagination"})
		return
	}
	if pagination.Page == 0 {
		pagination.Page = 1
	}
	if pagination.PageSize == 0 {
		pagination.PageSize = 20
	}
	if pagination.Page-1 > int(^uint(0)>>1)/pagination.PageSize {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Page is too large"})
		return
	}
	h.serve(c, func(query service.AnalyticsQuery) (interface{}, error) {
		return h.details.ListEvents(c.Request.Context(), query, pagination.Page, pagination.PageSize)
	})
}

// TagBreakdown godoc
// @Summary Group clicks by current link tags
// @Description Counts are based on current tags, not historical tags at click time.
// @Tags analytics
// @Produce json
// @Security BearerAuth
// @Param from query string false "Start time in RFC3339"
// @Param to query string false "End time in RFC3339"
// @Param humanOnly query bool false "Only human traffic" default(true)
// @Success 200 {object} map[string][]service.AnalyticsTagBreakdown
// @Failure 400 {object} map[string]string
// @Router /v1/analytics/tags [get]
func (h *analyticsHandler) TagBreakdown(c *gin.Context) {
	if !h.hasDetails(c) {
		return
	}
	h.serve(c, func(query service.AnalyticsQuery) (interface{}, error) {
		results, err := h.details.TagBreakdown(c.Request.Context(), query)
		return gin.H{"data": results}, err
	})
}

func (h *analyticsHandler) tagQuery(c *gin.Context) service.AnalyticsQuery {
	return service.AnalyticsQuery{Code: c.Param("code"), UserID: c.GetString(UserIDContextKey), Role: c.GetString(UserRoleContextKey)}
}

// ListTags godoc
// @Summary List link tags
// @Tags links
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Success 200 {object} map[string][]model.LinkTag
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/tags [get]
func (h *analyticsHandler) ListTags(c *gin.Context) {
	if !h.hasDetails(c) {
		return
	}
	tags, err := h.details.ListTags(c.Request.Context(), h.tagQuery(c))
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": tags})
}

type analyticsTagRequest struct {
	Key   string `json:"key" binding:"required,max=64"`
	Value string `json:"value" binding:"required,max=255"`
}

func (h *analyticsHandler) saveTag(c *gin.Context, update bool) {
	if !h.hasDetails(c) {
		return
	}
	var input analyticsTagRequest
	if err := c.ShouldBindJSON(&input); err != nil || strings.TrimSpace(input.Key) == "" || strings.TrimSpace(input.Value) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid tag"})
		return
	}
	input.Key, input.Value = strings.TrimSpace(input.Key), strings.TrimSpace(input.Value)
	if update {
		if _, err := uuid.Parse(c.Param("tagId")); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid tag ID"})
			return
		}
		tag, err := h.details.UpdateTag(c.Request.Context(), h.tagQuery(c), c.Param("tagId"), input.Key, input.Value)
		if err != nil {
			analyticsError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": tag})
		return
	}
	tag, err := h.details.CreateTag(c.Request.Context(), h.tagQuery(c), input.Key, input.Value)
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": tag})
}

// CreateTag godoc
// @Summary Create an owned link tag
// @Tags links
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param request body analyticsTagRequest true "Tag key and value"
// @Success 201 {object} map[string]model.LinkTag
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Router /v1/links/{code}/tags [post]
func (h *analyticsHandler) CreateTag(c *gin.Context) { h.saveTag(c, false) }

// UpdateTag godoc
// @Summary Replace an owned link tag
// @Tags links
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param tagId path string true "Tag UUID"
// @Param request body analyticsTagRequest true "Tag key and value"
// @Success 200 {object} map[string]model.LinkTag
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Router /v1/links/{code}/tags/{tagId} [put]
func (h *analyticsHandler) UpdateTag(c *gin.Context) { h.saveTag(c, true) }

// DeleteTag godoc
// @Summary Delete an owned link tag
// @Tags links
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Param tagId path string true "Tag UUID"
// @Success 204
// @Failure 400 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/tags/{tagId} [delete]
func (h *analyticsHandler) DeleteTag(c *gin.Context) {
	if !h.hasDetails(c) {
		return
	}
	if _, err := uuid.Parse(c.Param("tagId")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid tag ID"})
		return
	}
	if err := h.details.DeleteTag(c.Request.Context(), h.tagQuery(c), c.Param("tagId")); err != nil {
		analyticsError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

//
