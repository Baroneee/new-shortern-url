package service

import (
	"context"
	"errors"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/auth"
	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"golang.org/x/crypto/bcrypt"
)

const TokenLifetime = 24 * time.Hour

var (
	ErrInvalidCredentials   = errors.New("invalid username or password")
	ErrUserNotFound         = errors.New("user not found")
	ErrAccountAlreadyExists = errors.New("username or email already exists")
	ErrEmailAlreadyExists   = errors.New("email already exists")
	ErrPasswordTooLong      = errors.New("password exceeds bcrypt's 72-byte limit")
)

const MaxPasswordBytes = 72

type RegisterInput struct {
	DisplayName string
	Username    string
	Password    string
	Email       string
}

type LoginInput struct {
	Username string
	Password string
}

type UpdateSelfInput struct {
	DisplayName *string
	Email       *string
}

type UserService interface {
	Register(ctx context.Context, input RegisterInput) (*model.User, error)
	Login(ctx context.Context, input LoginInput) (string, error)
	Logout(ctx context.Context, jti string, expiresAt time.Time) error
	GetSelf(ctx context.Context, id string) (*model.User, error)
	UpdateSelf(ctx context.Context, id string, input UpdateSelfInput) error
}

type UserRepository interface {
	Create(ctx context.Context, user *model.User) error
	GetByUsername(ctx context.Context, username string) (*model.User, error)
	GetByID(ctx context.Context, id string) (*model.User, error)
	GetRoleByID(ctx context.Context, id string) (string, error)
	Update(ctx context.Context, id string, updates map[string]interface{}) (bool, error)
}

type RevokedTokenRepository interface {
	DeleteExpired(ctx context.Context, now time.Time) error
	Create(ctx context.Context, token *model.RevokedToken) error
	IsRevoked(ctx context.Context, jti string, now time.Time) (bool, error)
}

type userService struct {
	users   UserRepository
	revoked RevokedTokenRepository
	jwt     *auth.JWT
}

func NewUserService(users UserRepository, revoked RevokedTokenRepository, jwt *auth.JWT) UserService {
	return &userService{users: users, revoked: revoked, jwt: jwt}
}

func (s *userService) Register(ctx context.Context, input RegisterInput) (*model.User, error) {
	if len(input.Password) > MaxPasswordBytes {
		return nil, ErrPasswordTooLong
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	user := &model.User{
		DisplayName: input.DisplayName,
		Username:    input.Username,
		Email:       input.Email,
		Password:    string(hash),
		Role:        model.RoleUser,
	}
	if err := s.users.Create(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *userService) Login(ctx context.Context, input LoginInput) (string, error) {
	user, err := s.users.GetByUsername(ctx, input.Username)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return "", ErrInvalidCredentials
		}
		return "", err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(input.Password)); err != nil {
		return "", ErrInvalidCredentials
	}
	token, _, err := s.jwt.Sign(user.ID, TokenLifetime)
	return token, err
}

func (s *userService) Logout(ctx context.Context, jti string, expiresAt time.Time) error {
	if err := s.revoked.DeleteExpired(ctx, time.Now()); err != nil {
		return err
	}
	return s.revoked.Create(ctx, &model.RevokedToken{JTI: jti, ExpiresAt: expiresAt})
}

func (s *userService) GetSelf(ctx context.Context, id string) (*model.User, error) {
	return s.users.GetByID(ctx, id)
}

func (s *userService) UpdateSelf(ctx context.Context, id string, input UpdateSelfInput) error {
	updates := map[string]interface{}{}
	if input.DisplayName != nil {
		updates["display_name"] = *input.DisplayName
	}
	if input.Email != nil {
		updates["email"] = *input.Email
	}
	found, err := s.users.Update(ctx, id, updates)
	if err != nil {
		return err
	}
	if !found {
		return ErrUserNotFound
	}
	return nil
}
//
