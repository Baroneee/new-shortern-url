package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Baroneee/new-shortern-url/internal/app/model"
	"golang.org/x/crypto/bcrypt"
)

type fakeUserRepository struct {
	createCalls int
	createdUser *model.User
}

func (f *fakeUserRepository) Create(_ context.Context, user *model.User) error {
	f.createCalls++
	copy := *user
	f.createdUser = &copy
	return nil
}

func (*fakeUserRepository) GetByUsername(context.Context, string) (*model.User, error) {
	return nil, ErrUserNotFound
}

func (*fakeUserRepository) GetByID(context.Context, string) (*model.User, error) {
	return nil, ErrUserNotFound
}

func (*fakeUserRepository) GetRoleByID(context.Context, string) (string, error) {
	return "", ErrUserNotFound
}

func (*fakeUserRepository) Update(context.Context, string, map[string]interface{}) (bool, error) {
	return false, nil
}

type fakeRevokedTokenRepository struct{}

func (fakeRevokedTokenRepository) DeleteExpired(context.Context, time.Time) error    { return nil }
func (fakeRevokedTokenRepository) Create(context.Context, *model.RevokedToken) error { return nil }
func (fakeRevokedTokenRepository) IsRevoked(context.Context, string, time.Time) (bool, error) {
	return false, nil
}

func TestRegisterRejectsPasswordOverBcryptByteLimit(t *testing.T) {
	repo := &fakeUserRepository{}
	svc := NewUserService(repo, fakeRevokedTokenRepository{}, nil)

	_, err := svc.Register(context.Background(), RegisterInput{Password: strings.Repeat("x", MaxPasswordBytes+1)})
	if !errors.Is(err, ErrPasswordTooLong) {
		t.Fatalf("Register() error = %v, want ErrPasswordTooLong", err)
	}
	if repo.createCalls != 0 {
		t.Fatalf("repository Create() called %d times, want 0", repo.createCalls)
	}
}

func TestRegisterAcceptsPasswordAtBcryptByteLimit(t *testing.T) {
	repo := &fakeUserRepository{}
	svc := NewUserService(repo, fakeRevokedTokenRepository{}, nil)
	password := strings.Repeat("x", MaxPasswordBytes)

	_, err := svc.Register(context.Background(), RegisterInput{Password: password})
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	if repo.createdUser == nil || repo.createdUser.Password == password {
		t.Fatal("Register() did not persist a password hash")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(repo.createdUser.Password), []byte(password)); err != nil {
		t.Fatalf("stored hash does not match password: %v", err)
	}
}
//
