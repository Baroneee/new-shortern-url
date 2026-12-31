package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Baroneee/new-shortern-url/internal/app/model"
)

type fakeLinkRepository struct {
	createErrors []error
	createCalls  int
	created      []*model.ShortLink
	searchInput  LinkSearchInput
	total        int64
}

func (f *fakeLinkRepository) Create(_ context.Context, link *model.ShortLink) error {
	f.createCalls++
	if f.createCalls <= len(f.createErrors) && f.createErrors[f.createCalls-1] != nil {
		return f.createErrors[f.createCalls-1]
	}
	f.created = append(f.created, link)
	return nil
}

func (f *fakeLinkRepository) GetByCode(context.Context, string) (*model.ShortLink, error) {
	return nil, ErrUrlDoesNotExist
}

func (f *fakeLinkRepository) Search(_ context.Context, input LinkSearchInput) ([]model.ShortLink, int64, error) {
	f.searchInput = input
	return nil, f.total, nil
}

func (f *fakeLinkRepository) Update(context.Context, string, string, map[string]interface{}) (bool, error) {
	return false, nil
}

func TestCreateRetriesGeneratedCodeCollision(t *testing.T) {
	repo := &fakeLinkRepository{createErrors: []error{ErrShortLinkCodeAlreadyExists}}
	svc := NewLinkService(repo)

	link, err := svc.Create(context.Background(), CreateLinkInput{UserID: "user-1", URL: "https://example.com"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if repo.createCalls != 2 {
		t.Fatalf("Create() repository calls = %d, want 2", repo.createCalls)
	}
	if link.Code == "" {
		t.Fatal("Create() returned an empty generated code")
	}
}

func TestCreateDoesNotRetryCustomCodeCollision(t *testing.T) {
	repo := &fakeLinkRepository{createErrors: []error{ErrShortLinkCodeAlreadyExists}}
	svc := NewLinkService(repo)

	_, err := svc.Create(context.Background(), CreateLinkInput{
		UserID: "user-1", URL: "https://example.com", CustomCode: "chosen-code",
	})
	if !errors.Is(err, ErrShortLinkCodeAlreadyExists) {
		t.Fatalf("Create() error = %v, want custom-code collision", err)
	}
	if repo.createCalls != 1 {
		t.Fatalf("Create() repository calls = %d, want 1", repo.createCalls)
	}
}

func TestSearchAppliesDefaultsTrimsFiltersAndCalculatesPages(t *testing.T) {
	repo := &fakeLinkRepository{total: 21}
	svc := NewLinkService(repo)

	result, err := svc.Search(context.Background(), LinkSearchInput{
		Code: "  abc ", Label: " work ", URL: " https://example.com ", UserID: "user-1", Role: model.RoleAdmin,
	})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if repo.searchInput.Page != 1 || repo.searchInput.PageSize != 20 {
		t.Fatalf("Search() pagination = %d/%d, want 1/20", repo.searchInput.Page, repo.searchInput.PageSize)
	}
	if repo.searchInput.Code != "abc" || repo.searchInput.Label != "work" || repo.searchInput.URL != "https://example.com" {
		t.Fatalf("Search() filters were not trimmed: %+v", repo.searchInput)
	}
	if repo.searchInput.UserID != "user-1" || repo.searchInput.Role != model.RoleAdmin {
		t.Fatalf("Search() identity was not passed through: %+v", repo.searchInput)
	}
	if result.Pagination.TotalPages != 2 {
		t.Fatalf("total pages = %d, want 2", result.Pagination.TotalPages)
	}
}
//
