package handler

import (
	"errors"
	"net/http"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/service"
	"github.com/Baroneee/new-shortern-url/internal/auth"
	"github.com/gin-gonic/gin"
)

const (
	UserIDContextKey    = "userID"
	UserRoleContextKey  = "userRole"
	JWTClaimsContextKey = "jwtClaims"
)

type UserHandler interface {
	Register(c *gin.Context)
	Login(c *gin.Context)
	Logout(c *gin.Context)
	GetSelf(c *gin.Context)
	UpdateSelf(c *gin.Context)
}

type registerRequest struct {
	DisplayName string `json:"display_name" binding:"required,min=1,max=100"`
	Username    string `json:"username" binding:"required,min=1,max=64"`
	Password    string `json:"password" binding:"required,min=8"`
	Email       string `json:"email" binding:"required,email,max=254"`
}

type loginRequest struct {
	Password string `json:"password" binding:"required,min=8"`
	Username string `json:"username" binding:"required"`
}

type updateSelfRequest struct {
	DisplayName *string `json:"display_name" binding:"omitempty,min=1,max=100"`
	Email       *string `json:"email" binding:"omitempty,email,max=254"`
}

type userHandler struct {
	users service.UserService
}

func NewUserHandler(users service.UserService) UserHandler {
	return &userHandler{users: users}
}

// Register godoc
// @Summary Register a user
// @Tags users
// @Accept json
// @Produce json
// @Param request body registerRequest true "Account details"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Router /v1/users/register [post]
func (h *userHandler) Register(c *gin.Context) {
	var input registerRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid input"})
		return
	}
	user, err := h.users.Register(c.Request.Context(), service.RegisterInput{
		DisplayName: input.DisplayName, Username: input.Username, Password: input.Password, Email: input.Email,
	})
	if err != nil {
		if errors.Is(err, service.ErrAccountAlreadyExists) {
			c.JSON(http.StatusConflict, gin.H{"message": "Username or email already exists"})
			return
		}
		if errors.Is(err, service.ErrPasswordTooLong) {
			c.JSON(http.StatusBadRequest, gin.H{"message": "Password must not exceed 72 bytes"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to register user"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "User registered successfully", "data": user})
}

// Login godoc
// @Summary Login
// @Tags users
// @Accept json
// @Produce json
// @Param request body loginRequest true "Login credentials"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Router /v1/users/login [post]
func (h *userHandler) Login(c *gin.Context) {
	var input loginRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid input"})
		return
	}
	token, err := h.users.Login(c.Request.Context(), service.LoginInput{Username: input.Username, Password: input.Password})
	if errors.Is(err, service.ErrInvalidCredentials) {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "Invalid username or password"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to create login token"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Logged in successfully!", "data": token})
}

// Logout godoc
// @Summary Logout
// @Tags users
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Router /v1/users/logout [post]
func (h *userHandler) Logout(c *gin.Context) {
	value, exists := c.Get(JWTClaimsContextKey)
	claims, ok := value.(auth.Claims)
	if !exists || !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"message": "Unauthorized"})
		return
	}
	if err := h.users.Logout(c.Request.Context(), claims.JTI, time.Unix(claims.Expiry, 0)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to log out"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Logged out successfully!"})
}

// GetSelf godoc
// @Summary Get the current user
// @Tags users
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 401 {object} map[string]string
// @Failure 404 {object} map[string]string
// @Router /v1/self/info [get]
func (h *userHandler) GetSelf(c *gin.Context) {
	user, err := h.users.GetSelf(c.Request.Context(), c.GetString(UserIDContextKey))
	if errors.Is(err, service.ErrUserNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": "User not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to load user"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": user})
}

// UpdateSelf godoc
// @Summary Update the current user's profile
// @Tags users
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body updateSelfRequest true "Profile fields to update"
// @Success 200 {object} map[string]string
// @Failure 400 {object} map[string]string
// @Failure 401 {object} map[string]string
// @Failure 409 {object} map[string]string
// @Router /v1/self/info [put]
func (h *userHandler) UpdateSelf(c *gin.Context) {
	var input updateSelfRequest
	if err := c.ShouldBindJSON(&input); err != nil || (input.DisplayName == nil && input.Email == nil) {
		c.JSON(http.StatusBadRequest, gin.H{"message": "Invalid input"})
		return
	}
	err := h.users.UpdateSelf(c.Request.Context(), c.GetString(UserIDContextKey), service.UpdateSelfInput{
		DisplayName: input.DisplayName, Email: input.Email,
	})
	if errors.Is(err, service.ErrUserNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"message": "User not found"})
		return
	}
	if err != nil {
		if errors.Is(err, service.ErrEmailAlreadyExists) {
			c.JSON(http.StatusConflict, gin.H{"message": "Email already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"message": "Unable to update user"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Edit current user successfully!"})
}
//
