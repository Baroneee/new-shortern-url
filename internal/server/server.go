package server

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/handler"
	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/Baroneee/new-shortern-url/internal/auth"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

type Server struct {
	jwt              *auth.JWT
	users            service.UserRepository
	revoked          service.RevokedTokenRepository
	router           *gin.Engine
	userHandler      handler.UserHandler
	linkHandler      handler.LinkHandler
	analyticsHandler handler.AnalyticsHandler
}

func New(jwt *auth.JWT, users service.UserRepository, revoked service.RevokedTokenRepository, userHandler handler.UserHandler, linkHandler handler.LinkHandler, analyticsHandlers ...handler.AnalyticsHandler) *Server {
	var analyticsHandler handler.AnalyticsHandler
	if len(analyticsHandlers) > 0 {
		analyticsHandler = analyticsHandlers[0]
	}
	s := &Server{
		jwt:              jwt,
		users:            users,
		revoked:          revoked,
		userHandler:      userHandler,
		linkHandler:      linkHandler,
		analyticsHandler: analyticsHandler,
		router:           gin.Default(),
	}
	if err := s.router.SetTrustedProxies(nil); err != nil {
		panic(err)
	}
	s.routes()
	return s
}

// ConfigureTrustedProxies must be called before serving requests.
func (s *Server) ConfigureTrustedProxies(proxies []string) error {
	return s.router.SetTrustedProxies(proxies)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.router.GET("/health", s.health)
	s.router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	s.router.GET("/r/:code", s.linkHandler.Redirect)

	v1 := s.router.Group("/v1")
	v1.POST("/users/register", s.userHandler.Register)
	v1.POST("/users/login", s.userHandler.Login)
	v1.POST("/users/logout", s.requireAuth(), s.userHandler.Logout)
	v1.GET("/self/info", s.requireAuth(), s.userHandler.GetSelf)
	v1.PUT("/self/info", s.requireAuth(), s.userHandler.UpdateSelf)
	v1.GET("/links", s.requireAuth(), s.linkHandler.Search)
	v1.POST("/links/shorten", s.requireAuth(), s.linkHandler.Create)
	v1.GET("/links/redirect/:code", s.linkHandler.Redirect)
	v1.PUT("/links/:code", s.requireAuth(), s.linkHandler.Update)
	if s.analyticsHandler != nil {
		v1.GET("/analytics/tags", s.requireAuth(), s.analyticsHandler.TagBreakdown)
		v1.GET("/links/:code/analytics/overview", s.requireAuth(), s.analyticsHandler.Overview)
		v1.GET("/links/:code/analytics/timeseries", s.requireAuth(), s.analyticsHandler.TimeSeries)
		v1.GET("/links/:code/analytics/channels", s.requireAuth(), s.analyticsHandler.Channels)
		v1.GET("/links/:code/analytics/utm", s.requireAuth(), s.analyticsHandler.UTM)
		v1.GET("/links/:code/analytics/geo", s.requireAuth(), s.analyticsHandler.Geo)
		v1.GET("/links/:code/analytics/devices", s.requireAuth(), s.analyticsHandler.Devices)
		v1.GET("/links/:code/analytics/events", s.requireAuth(), s.analyticsHandler.Events)
		v1.GET("/links/:code/tags", s.requireAuth(), s.analyticsHandler.ListTags)
		v1.POST("/links/:code/tags", s.requireAuth(), s.analyticsHandler.CreateTag)
		v1.PUT("/links/:code/tags/:tagId", s.requireAuth(), s.analyticsHandler.UpdateTag)
		v1.DELETE("/links/:code/tags/:tagId", s.requireAuth(), s.analyticsHandler.DeleteTag)
	}
}

// health godoc
// @Summary Health check
// @Tags system
// @Produce json
// @Success 200 {object} map[string]string
// @Router /health [get]
func (s *Server) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (s *Server) requireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		s.authenticate(c, c.GetHeader("Authorization"))
	}
}

func (s *Server) authenticate(c *gin.Context, header string) {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "Unauthorized"})
		return
	}
	claims, err := s.jwt.Validate(strings.TrimPrefix(header, prefix))
	if err != nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "Unauthorized"})
		return
	}
	revoked, err := s.revoked.IsRevoked(c.Request.Context(), claims.JTI, time.Now())
	if err != nil {
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"message": "Unable to validate session"})
		return
	}
	if revoked {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "Unauthorized"})
		return
	}
	role, err := s.users.GetRoleByID(c.Request.Context(), claims.UserID)
	if errors.Is(err, service.ErrUserNotFound) {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "Unauthorized"})
		return
	}
	if err != nil {
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"message": "Unable to load user role"})
		return
	}
	c.Set(handler.UserIDContextKey, claims.UserID)
	c.Set(handler.UserRoleContextKey, role)
	c.Set(handler.JWTClaimsContextKey, claims)
	c.Next()
}

func LoadJWTFromEnvironment() (*auth.JWT, error) {
	privatePath := os.Getenv("JWT_PRIVATE_KEY_PATH")
	publicPath := os.Getenv("JWT_PUBLIC_KEY_PATH")
	if privatePath == "" {
		privatePath = "private.pem"
	}
	if publicPath == "" {
		publicPath = "public.pem"
	}
	return auth.Load(privatePath, publicPath)
}

//
