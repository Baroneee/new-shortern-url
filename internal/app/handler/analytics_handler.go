package handler

import (
	"net/http"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/gin-gonic/gin"
)

type AnalyticsHandler interface {
	Overview(c *gin.Context)
	TimeSeries(c *gin.Context)
	Channels(c *gin.Context)
	UTM(c *gin.Context)
	Geo(c *gin.Context)
	Devices(c *gin.Context)
}

type analyticsHandler struct {
	analytics service.AnalyticsService
}

func NewAnalyticsHandler(analytics service.AnalyticsService) AnalyticsHandler {
	return &analyticsHandler{analytics: analytics}
}

func (h *analyticsHandler) query(c *gin.Context) service.AnalyticsQuery {
	from, to := analyticsRange(c)
	humanOnly := c.Query("humanOnly") != "false"
	return service.AnalyticsQuery{
		Code:      c.Param("code"),
		UserID:    c.GetString(UserIDContextKey),
		Role:      c.GetString(UserRoleContextKey),
		From:      from,
		To:        to,
		Interval:  c.Query("interval"),
		HumanOnly: humanOnly,
	}
}

func analyticsRange(c *gin.Context) (time.Time, time.Time) {
	now := time.Now().UTC()
	to := now
	from := now.Add(-30 * 24 * time.Hour)
	if value := c.Query("from"); value != "" {
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			from = parsed
		}
	}
	if value := c.Query("to"); value != "" {
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			to = parsed
		}
	}
	return from, to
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
	result, err := h.analytics.Overview(c.Request.Context(), h.query(c))
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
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
	result, err := h.analytics.TimeSeries(c.Request.Context(), h.query(c))
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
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
	result, err := h.analytics.Channels(c.Request.Context(), h.query(c))
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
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
// @Success 200 {object} map[string][]service.AnalyticsDimension
// @Failure 404 {object} map[string]string
// @Router /v1/links/{code}/analytics/utm [get]
func (h *analyticsHandler) UTM(c *gin.Context) {
	result, err := h.analytics.UTM(c.Request.Context(), h.query(c))
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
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
	result, err := h.analytics.Geo(c.Request.Context(), h.query(c))
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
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
	result, err := h.analytics.Devices(c.Request.Context(), h.query(c))
	if err != nil {
		analyticsError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func analyticsError(c *gin.Context, err error) {
	switch err {
	case service.ErrAnalyticsLinkNotFound:
		c.JSON(http.StatusNotFound, gin.H{"message": "Short link not found"})
	case service.ErrInvalidAnalyticsInterval:
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid analytics interval"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to load analytics"})
	}
}
