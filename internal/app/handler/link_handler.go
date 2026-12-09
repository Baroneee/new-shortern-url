package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/gin-gonic/gin"
)

type LinkHandler interface {
	Create(c *gin.Context)
	Search(c *gin.Context)
	Redirect(c *gin.Context)
	Update(c *gin.Context)
}

type createLinkRequest struct {
	URL        string `json:"url" binding:"required,url"`
	ExpireTime int    `json:"expireTime" binding:"gte=0,lte=604800"`
	Label      string `json:"label" binding:"max=100"`
	CustomCode string `json:"customCode" binding:"omitempty,max=64"`
}

type updateLinkRequest struct {
	Code  string  `json:"code" binding:"omitempty,max=64"`
	Label *string `json:"label" binding:"omitempty,max=100"`
}

type linkSearchRequest struct {
	Page     int    `form:"page" binding:"omitempty,min=1"`
	PageSize int    `form:"pageSize" binding:"omitempty,min=1,max=100"`
	Code     string `form:"code" binding:"omitempty,max=64"`
	Label    string `form:"label" binding:"omitempty,max=100"`
	URL      string `form:"url" binding:"omitempty,max=2048"`
}

type linkHandler struct {
	links service.LinkService
}

func NewLinkHandler(links service.LinkService) LinkHandler {
	return &linkHandler{links: links}
}

// Create godoc
// @Summary Create a short link
// @Description Requires a valid Bearer token. Links are stored in PostgreSQL and owned by the authenticated user.
// @Tags links
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body createLinkRequest true "Link details"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Router /v1/links/shorten [post]
func (h *linkHandler) Create(c *gin.Context) {
	var input createLinkRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid input"})
		return
	}
	link, err := h.links.Create(c.Request.Context(), service.CreateLinkInput{
		UserID: c.GetString(UserIDContextKey), URL: input.URL,
		ExpireTime: time.Duration(input.ExpireTime) * time.Second, Label: input.Label, CustomCode: input.CustomCode,
	})
	if errors.Is(err, service.ErrInvalidCustomCode) {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid custom code"})
		return
	}
	if errors.Is(err, service.ErrShortLinkCodeAlreadyExists) {
		c.JSON(http.StatusConflict, gin.H{"message": "Short-link code already exists"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to save short link"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": link.Code, "label": link.Label})
}

// Search godoc
// @Summary Search short links
// @Description Users see only their own links. Admins see links from all users. Filters use case-insensitive partial matches.
// @Tags links
// @Produce json
// @Security BearerAuth
// @Param page query int false "1-based page number" default(1)
// @Param pageSize query int false "Results per page (1-100)" default(20)
// @Param code query string false "Filter by short-link code"
// @Param label query string false "Filter by label"
// @Param url query string false "Filter by original URL"
// @Success 200 {object} service.LinkSearchResult
// @Failure 400 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Failure 500 {object} map[string]string
// @Router /v1/links [get]
func (h *linkHandler) Search(c *gin.Context) {
	var input linkSearchRequest
	if err := c.ShouldBindQuery(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid search or pagination parameters"})
		return
	}
	if input.Page == 0 {
		input.Page = 1
	}
	if input.PageSize == 0 {
		input.PageSize = 20
	}
	maxInt := int(^uint(0) >> 1)
	if input.Page-1 > maxInt/input.PageSize {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Page is too large"})
		return
	}
	result, err := h.links.Search(c.Request.Context(), service.LinkSearchInput{
		Page: input.Page, PageSize: input.PageSize, Code: input.Code, Label: input.Label, URL: input.URL,
		UserID: c.GetString(UserIDContextKey), Role: c.GetString(UserRoleContextKey),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to load short links"})
		return
	}
	c.JSON(http.StatusOK, result)
}

// Redirect godoc
// @Summary Redirect a short link
// @Tags links
// @Produce json
// @Security BearerAuth
// @Param code path string true "Short-link code"
// @Success 302 {string} string "Redirect to the original URL"
// @Failure 404 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Router /v1/links/redirect/{code} [get]
func (h *linkHandler) Redirect(c *gin.Context) {
	code := c.Param("code")
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid input"})
		return
	}
	link, err := h.links.Redirect(c.Request.Context(), code)
	if errors.Is(err, service.ErrUrlDoesNotExist) {
		c.JSON(http.StatusNotFound, gin.H{"message": "Code does not exist"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to load short link"})
		return
	}
	if !link.ExpiresAt.IsZero() && time.Now().After(link.ExpiresAt) {
		c.JSON(http.StatusNotFound, gin.H{"message": "Short link expired"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusFound, link.OriginalURL)
}

// Update godoc
// @Summary Update an owned short link
// @Tags links
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param code path string true "Current short-link code"
// @Param request body updateLinkRequest true "New code and/or label"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Router /v1/links/{code} [put]
func (h *linkHandler) Update(c *gin.Context) {
	var input updateLinkRequest
	if err := c.ShouldBindJSON(&input); err != nil || (input.Code == "" && input.Label == nil) {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid input"})
		return
	}
	err := h.links.Update(c.Request.Context(), c.Param("code"), c.GetString(UserIDContextKey), service.UpdateLinkInput{
		Code: input.Code, Label: input.Label,
	})
	if errors.Is(err, service.ErrInvalidCustomCode) {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid custom code"})
		return
	}
	if errors.Is(err, service.ErrShortLinkCodeAlreadyExists) {
		c.JSON(http.StatusConflict, gin.H{"message": "Short-link code already exists"})
		return
	}
	if errors.Is(err, service.ErrLinkNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": "Short link not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to update short link"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Short link updated successfully"})
}
