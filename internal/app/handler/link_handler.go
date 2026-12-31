package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/model"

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
	TagKey   string `form:"tagKey" binding:"omitempty,max=64"`
	TagValue string `form:"tagValue" binding:"omitempty,max=255"`
}

type linkHandler struct {
	links         service.LinkService
	clickRecorder service.ClickRecorder
	captureSlots  chan struct{}
}

func ValidatePublicBaseURL(value string) error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("PUBLIC_BASE_URL must be an absolute http(s) URL without credentials, query, or fragment")
	}
	return nil
}

func NewLinkHandler(links service.LinkService, clickRecorder ...service.ClickRecorder) LinkHandler {
	var recorder service.ClickRecorder
	if len(clickRecorder) > 0 {
		recorder = clickRecorder[0]
	}
	return &linkHandler{links: links, clickRecorder: recorder, captureSlots: make(chan struct{}, 256)}
}

func captureClickEvent(request *http.Request, link *model.ShortLink) *model.LinkClickEvent {
	return captureClickEventWithIP(request, link, requestIP(request))
}

func captureClickEventWithIP(request *http.Request, link *model.ShortLink, ip string) *model.LinkClickEvent {
	userAgent := request.UserAgent()
	referrer := request.Header.Get("Referer")
	referrerHost := ""
	if parsed, err := url.Parse(referrer); err == nil && parsed.Host != "" {
		referrerHost = strings.ToLower(parsed.Hostname())
	}

	isHuman, botCategory := classifyBot(userAgent)
	deviceType, operatingSystem, osVersion, browser, browserVersion := parseUserAgent(userAgent)
	source, medium, campaign, term, content := parseUTM(link.OriginalURL)

	return &model.LinkClickEvent{
		ShortLinkID:            link.ID,
		ClickedAt:              time.Now().UTC(),
		VisitorHash:            hashVisitor(ip, userAgent, link.ID),
		IsHuman:                isHuman,
		BotCategory:            botCategory,
		Referrer:               sanitizedReferrer(referrer),
		ReferrerHost:           referrerHost,
		Channel:                classifyAttribution(referrerHost, medium),
		UTMSource:              source,
		UTMMedium:              medium,
		UTMCampaign:            campaign,
		UTMTerm:                term,
		UTMContent:             content,
		CountryCode:            "",
		Region:                 "",
		City:                   "",
		DeviceType:             deviceType,
		OperatingSystem:        operatingSystem,
		OperatingSystemVersion: osVersion,
		Browser:                browser,
		BrowserVersion:         browserVersion,
		IsInAppBrowser:         isInAppBrowser(userAgent),
	}
}

func requestIP(request *http.Request) string {
	if host, _, err := net.SplitHostPort(request.RemoteAddr); err == nil {
		return host
	}
	return request.RemoteAddr
}

func hashVisitor(ip, userAgent, linkID string) string {
	secret := os.Getenv("VISITOR_HASH_SECRET")
	if secret == "" {
		secret = "development-visitor-hash-secret"
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(ip + "|" + userAgent + "|" + linkID))
	return strings.ToLower(hexEncode(mac.Sum(nil)))
}

func hexEncode(value []byte) string {
	const digits = "0123456789abcdef"
	encoded := make([]byte, len(value)*2)
	for i, b := range value {
		encoded[i*2] = digits[b>>4]
		encoded[i*2+1] = digits[b&0x0f]
	}
	return string(encoded)
}

func classifyBot(userAgent string) (bool, string) {
	ua := strings.ToLower(userAgent)
	botRules := []struct {
		fragment string
		category string
	}{
		{"facebookexternalhit", "preview"},
		{"slackbot", "preview"},
		{"whatsapp", "preview"},
		{"twitterbot", "preview"},
		{"linkedinbot", "preview"},
		{"discordbot", "preview"},
		{"telegrambot", "preview"},
		{"googlebot", "search-indexer"},
		{"bingbot", "search-indexer"},
		{"baiduspider", "search-indexer"},
		{"pingdom", "monitor"},
		{"uptimerobot", "monitor"},
		{"semrush", "seo-indexer"},
		{"ahrefs", "seo-indexer"},
		{"headlesschrome", "scanner"},
	}
	for _, rule := range botRules {
		if strings.Contains(ua, rule.fragment) {
			return false, rule.category
		}
	}
	if strings.Contains(ua, "bot") || strings.Contains(ua, "crawler") || strings.Contains(ua, "spider") {
		return false, "crawler"
	}
	return true, ""
}

func parseUserAgent(userAgent string) (deviceType, operatingSystem, osVersion, browser, browserVersion string) {
	ua := strings.ToLower(userAgent)
	deviceType = "unknown"
	if strings.Contains(ua, "ipad") || strings.Contains(ua, "tablet") || strings.Contains(ua, "kindle") {
		deviceType = "tablet"
	} else if strings.Contains(ua, "mobile") || strings.Contains(ua, "iphone") || strings.Contains(ua, "android") {
		deviceType = "mobile"
	}

	switch {
	case strings.Contains(ua, "iphone") || strings.Contains(ua, "ipad") || strings.Contains(ua, "ipod"):
		operatingSystem = "iOS"
	case strings.Contains(ua, "android"):
		operatingSystem = "Android"
	case strings.Contains(ua, "windows"):
		operatingSystem = "Windows"
	case strings.Contains(ua, "mac os x"):
		operatingSystem = "macOS"
	case strings.Contains(ua, "linux"):
		operatingSystem = "Linux"
	default:
		operatingSystem = "Unknown"
	}
	if deviceType == "unknown" && (operatingSystem == "Windows" || operatingSystem == "macOS" || operatingSystem == "Linux") {
		deviceType = "desktop"
	}

	switch {
	case strings.Contains(ua, "edg/"):
		browser = "Edge"
	case strings.Contains(ua, "opr/") || strings.Contains(ua, "opera"):
		browser = "Opera"
	case strings.Contains(ua, "chrome/"):
		browser = "Chrome"
	case strings.Contains(ua, "safari/"):
		browser = "Safari"
	case strings.Contains(ua, "firefox/"):
		browser = "Firefox"
	default:
		browser = "Unknown"
	}
	if operatingSystem == "Android" {
		osVersion = userAgentVersion(ua, `android[ /]([0-9._]+)`)
	} else if operatingSystem == "iOS" {
		osVersion = strings.ReplaceAll(userAgentVersion(ua, `os ([0-9_]+)`), "_", ".")
	} else if operatingSystem == "Windows" {
		osVersion = userAgentVersion(ua, `windows nt ([0-9.]+)`)
	}
	patterns := map[string]string{
		"Edge": `edg/([0-9.]+)`, "Opera": `(?:opr|opera)/([0-9.]+)`,
		"Chrome": `chrome/([0-9.]+)`, "Safari": `version/([0-9.]+)`, "Firefox": `firefox/([0-9.]+)`,
	}
	if pattern, ok := patterns[browser]; ok {
		browserVersion = userAgentVersion(ua, pattern)
	}
	return deviceType, operatingSystem, osVersion, browser, browserVersion
}

var versionPatterns = map[string]*regexp.Regexp{
	`android[ /]([0-9._]+)`:   regexp.MustCompile(`android[ /]([0-9._]+)`),
	`os ([0-9_]+)`:            regexp.MustCompile(`os ([0-9_]+)`),
	`windows nt ([0-9.]+)`:    regexp.MustCompile(`windows nt ([0-9.]+)`),
	`edg/([0-9.]+)`:           regexp.MustCompile(`edg/([0-9.]+)`),
	`(?:opr|opera)/([0-9.]+)`: regexp.MustCompile(`(?:opr|opera)/([0-9.]+)`),
	`chrome/([0-9.]+)`:        regexp.MustCompile(`chrome/([0-9.]+)`),
	`version/([0-9.]+)`:       regexp.MustCompile(`version/([0-9.]+)`),
	`firefox/([0-9.]+)`:       regexp.MustCompile(`firefox/([0-9.]+)`),
}

func userAgentVersion(ua, pattern string) string {
	match := versionPatterns[pattern].FindStringSubmatch(ua)
	if len(match) > 1 {
		return match[1]
	}
	return ""
}

func isInAppBrowser(userAgent string) bool {
	ua := strings.ToLower(userAgent)
	for _, signature := range []string{"instagram", "fb_iab", "fban", "twitter", "line", "tiktok", "; wv)"} {
		if strings.Contains(ua, signature) {
			return true
		}
	}
	return false
}

func parseUTM(destination string) (source, medium, campaign, term, content string) {
	parsed, err := url.Parse(destination)
	if err != nil {
		return "", "", "", "", ""
	}
	query := parsed.Query()
	return query.Get("utm_source"), query.Get("utm_medium"), query.Get("utm_campaign"), query.Get("utm_term"), query.Get("utm_content")
}

func sanitizedReferrer(referrer string) string {
	parsed, err := url.Parse(referrer)
	if err != nil {
		return ""
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.User = nil
	return parsed.String()
}

func classifyChannel(referrerHost string) string {
	if referrerHost == "" {
		return "direct"
	}

	social := []string{"facebook.com", "instagram.com", "x.com", "twitter.com", "linkedin.com", "tiktok.com", "youtube.com", "pinterest.com"}
	for _, host := range social {
		if referrerHost == host || strings.HasSuffix(referrerHost, "."+host) {
			return "social"
		}
	}
	email := []string{"gmail.com", "outlook.com", "mail.google.com", "mail.yahoo.com"}
	for _, host := range email {
		if referrerHost == host || strings.HasSuffix(referrerHost, "."+host) {
			return "email"
		}
	}
	search := []string{"google.com", "bing.com", "duckduckgo.com", "yahoo.com", "yandex.com", "baidu.com"}
	for _, host := range search {
		if referrerHost == host || strings.HasSuffix(referrerHost, "."+host) {
			return "search"
		}
	}
	return "website"
}

func classifyAttribution(referrerHost, medium string) string {
	switch strings.ToLower(strings.TrimSpace(medium)) {
	case "cpc", "ppc", "paid", "paidsearch":
		return "paid"
	case "email":
		return "email"
	case "social", "social-media":
		return "social"
	case "organic":
		return "search"
	}
	return classifyChannel(referrerHost)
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
	shortPath := "/r/" + link.Code
	baseURL := strings.TrimRight(os.Getenv("PUBLIC_BASE_URL"), "/")
	c.JSON(http.StatusOK, gin.H{
		"code": link.Code, "label": link.Label, "shortPath": shortPath, "shortUrl": baseURL + shortPath,
		"originalUrl": link.OriginalURL, "createdAt": link.CreatedAt, "expiresAt": link.ExpiresAt,
	})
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
// @Param tagKey query string false "Exact tag key"
// @Param tagValue query string false "Exact tag value; when combined with tagKey, both must match the same tag"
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
		TagKey: input.TagKey, TagValue: input.TagValue,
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
// @Description Public redirect. Records engagement metadata without exposing analytics in the response.
// @Tags links
// @Produce json
// @Param code path string true "Short-link code"
// @Success 302 {string} string "Redirect to the original URL"
// @Failure 404 {object} map[string]string
// @Router /r/{code} [get]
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
	if h.clickRecorder != nil {
		event := captureClickEventWithIP(c.Request, link, c.ClientIP())
		select {
		case h.captureSlots <- struct{}{}:
			baseContext := context.WithoutCancel(c.Request.Context())
			go func() {
				defer func() { <-h.captureSlots }()
				captureContext, cancel := context.WithTimeout(baseContext, 10*time.Second)
				defer cancel()
				if err := h.clickRecorder.RecordRedirect(captureContext, event); err != nil {
					log.Printf("analytics capture failed for link %s: %v", link.ID, err)
				}
			}()
		default:
			log.Printf("analytics capture dropped for link %s: capacity exhausted", link.ID)
		}
	}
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

//
