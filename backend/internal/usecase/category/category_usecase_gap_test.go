package category_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/category"
	"github.com/google/uuid"
)

type stubCategoryRepo struct {
	findActiveFn   func() ([]*domain.Category, error)
	findByIDFn     func(id uuid.UUID) (*domain.Category, error)
	findAllFn      func(filter domain.CategoryListFilter) ([]*domain.CategoryWithStats, int64, error)
	findByNameFn   func(name string) (*domain.Category, error)
	createFn       func(c *domain.Category) error
	updateFn       func(c *domain.Category) error
	updateStatusFn func(id uuid.UUID, status string) error
	countEventsFn  func(id uuid.UUID) (int64, error)
	getStatsFn     func() (*domain.CategoryStatistics, error)
}

func (s *stubCategoryRepo) FindActive() ([]*domain.Category, error) {
	if s.findActiveFn != nil {
		return s.findActiveFn()
	}
	return []*domain.Category{}, nil
}

func (s *stubCategoryRepo) FindByID(id uuid.UUID) (*domain.Category, error) {
	if s.findByIDFn != nil {
		return s.findByIDFn(id)
	}
	return nil, domain.ErrCategoryNotFound
}

func (s *stubCategoryRepo) FindAll(filter domain.CategoryListFilter) ([]*domain.CategoryWithStats, int64, error) {
	if s.findAllFn != nil {
		return s.findAllFn(filter)
	}
	return []*domain.CategoryWithStats{}, 0, nil
}

func (s *stubCategoryRepo) FindByName(name string) (*domain.Category, error) {
	if s.findByNameFn != nil {
		return s.findByNameFn(name)
	}
	return nil, domain.ErrCategoryNotFound
}

func (s *stubCategoryRepo) Create(c *domain.Category) error {
	if s.createFn != nil {
		return s.createFn(c)
	}
	return nil
}

func (s *stubCategoryRepo) Update(c *domain.Category) error {
	if s.updateFn != nil {
		return s.updateFn(c)
	}
	return nil
}

func (s *stubCategoryRepo) UpdateStatus(id uuid.UUID, status string) error {
	if s.updateStatusFn != nil {
		return s.updateStatusFn(id, status)
	}
	return nil
}

func (s *stubCategoryRepo) CountEventsByCategoryID(id uuid.UUID) (int64, error) {
	if s.countEventsFn != nil {
		return s.countEventsFn(id)
	}
	return 0, nil
}

func (s *stubCategoryRepo) GetStatistics() (*domain.CategoryStatistics, error) {
	if s.getStatsFn != nil {
		return s.getStatsFn()
	}
	return &domain.CategoryStatistics{}, nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestCategoryUsecase_EdgeCasesAndRepositoryErrors(t *testing.T) {
	ctx := context.Background()
	dbErr := errors.New("database connection failed")
	validID := uuid.New()

	t.Run("GetActiveCategories propagates repository error", func(t *testing.T) {
		repo := &stubCategoryRepo{
			findActiveFn: func() ([]*domain.Category, error) {
				return nil, dbErr
			},
		}
		uc := category.NewCategoryUsecase(repo, discardLogger())

		_, err := uc.GetActiveCategories()
		if !errors.Is(err, dbErr) {
			t.Fatalf("expected dbErr, got %v", err)
		}
	})

	t.Run("AdminListCategories normalizes pagination bounds and propagates errors", func(t *testing.T) {
		tests := []struct {
			name       string
			filter     domain.CategoryListFilter
			findAllErr error
			statsErr   error
			wantPage   int
			wantLimit  int
			wantErr    error
		}{
			{
				name:      "clamps negative page and limit below 1",
				filter:    domain.CategoryListFilter{Page: 0, Limit: 0, Search: "  music  ", Status: " active "},
				wantPage:  1,
				wantLimit: 10,
			},
			{
				name:      "clamps limit above 100",
				filter:    domain.CategoryListFilter{Page: 2, Limit: 250},
				wantPage:  2,
				wantLimit: 100,
			},
			{
				name:       "propagates FindAll error",
				filter:     domain.CategoryListFilter{Page: 1, Limit: 10},
				findAllErr: dbErr,
				wantErr:    dbErr,
			},
			{
				name:     "propagates GetStatistics error",
				filter:   domain.CategoryListFilter{Page: 1, Limit: 10},
				statsErr: dbErr,
				wantErr:  dbErr,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				var captured domain.CategoryListFilter
				repo := &stubCategoryRepo{
					findAllFn: func(f domain.CategoryListFilter) ([]*domain.CategoryWithStats, int64, error) {
						captured = f
						if tc.findAllErr != nil {
							return nil, 0, tc.findAllErr
						}
						return []*domain.CategoryWithStats{}, 0, nil
					},
					getStatsFn: func() (*domain.CategoryStatistics, error) {
						if tc.statsErr != nil {
							return nil, tc.statsErr
						}
						return &domain.CategoryStatistics{}, nil
					},
				}
				uc := category.NewCategoryUsecase(repo, discardLogger())

				res, err := uc.AdminListCategories(ctx, tc.filter)
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("expected %v, got %v", tc.wantErr, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if res.Page != tc.wantPage || captured.Page != tc.wantPage {
					t.Errorf("expected page %d, got res=%d captured=%d", tc.wantPage, res.Page, captured.Page)
				}
				if res.Limit != tc.wantLimit || captured.Limit != tc.wantLimit {
					t.Errorf("expected limit %d, got res=%d captured=%d", tc.wantLimit, res.Limit, captured.Limit)
				}
			})
		}
	})

	t.Run("AdminCreateCategory edge cases and repository errors", func(t *testing.T) {
		tests := []struct {
			name        string
			catName     string
			description string
			repo        *stubCategoryRepo
			wantErr     error
		}{
			{
				name:        "name exceeding 100 chars returns ErrCategoryInvalidName",
				catName:     strings.Repeat("a", 101),
				description: "Valid description",
				repo:        &stubCategoryRepo{},
				wantErr:     domain.ErrCategoryInvalidName,
			},
			{
				name:        "description exceeding 500 chars returns ErrCategoryInvalidName",
				catName:     "Valid Name",
				description: strings.Repeat("d", 501),
				repo:        &stubCategoryRepo{},
				wantErr:     domain.ErrCategoryInvalidName,
			},
			{
				name:        "description of exactly 500 chars succeeds",
				catName:     "Valid Name",
				description: strings.Repeat("d", 500),
				repo:        &stubCategoryRepo{},
				wantErr:     nil,
			},
			{
				name:        "FindByName unexpected repository error propagates",
				catName:     "Concerts",
				description: "Live music",
				repo: &stubCategoryRepo{
					findByNameFn: func(name string) (*domain.Category, error) {
						return nil, dbErr
					},
				},
				wantErr: dbErr,
			},
			{
				name:        "Create repository error propagates",
				catName:     "Concerts",
				description: "Live music",
				repo: &stubCategoryRepo{
					createFn: func(c *domain.Category) error {
						return dbErr
					},
				},
				wantErr: dbErr,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				uc := category.NewCategoryUsecase(tc.repo, discardLogger())
				created, err := uc.AdminCreateCategory(ctx, tc.catName, tc.description)
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("expected %v, got %v", tc.wantErr, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if created == nil || len(created.Description) != 500 {
					t.Errorf("expected created category with 500-char description, got %+v", created)
				}
			})
		}
	})

	t.Run("AdminUpdateCategory edge cases and repository errors", func(t *testing.T) {
		existing := &domain.Category{ID: validID, Name: "Music", Status: domain.CategoryStatusActive}

		tests := []struct {
			name        string
			id          uuid.UUID
			catName     string
			description string
			repo        *stubCategoryRepo
			wantErr     error
		}{
			{
				name:        "nil UUID returns ErrCategoryNotFound",
				id:          uuid.Nil,
				catName:     "Music",
				description: "Desc",
				repo:        &stubCategoryRepo{},
				wantErr:     domain.ErrCategoryNotFound,
			},
			{
				name:        "name exceeding 100 chars returns ErrCategoryInvalidName",
				id:          validID,
				catName:     strings.Repeat("x", 101),
				description: "Desc",
				repo:        &stubCategoryRepo{},
				wantErr:     domain.ErrCategoryInvalidName,
			},
			{
				name:        "description exceeding 500 chars returns ErrCategoryInvalidName",
				id:          validID,
				catName:     "Music",
				description: strings.Repeat("y", 501),
				repo:        &stubCategoryRepo{},
				wantErr:     domain.ErrCategoryInvalidName,
			},
			{
				name:        "FindByID unexpected repository error propagates",
				id:          validID,
				catName:     "Music",
				description: "Desc",
				repo: &stubCategoryRepo{
					findByIDFn: func(id uuid.UUID) (*domain.Category, error) {
						return nil, dbErr
					},
				},
				wantErr: dbErr,
			},
			{
				name:        "FindByName unexpected repository error propagates",
				id:          validID,
				catName:     "Music",
				description: "Desc",
				repo: &stubCategoryRepo{
					findByIDFn: func(id uuid.UUID) (*domain.Category, error) {
						return existing, nil
					},
					findByNameFn: func(name string) (*domain.Category, error) {
						return nil, dbErr
					},
				},
				wantErr: dbErr,
			},
			{
				name:        "Update repository error propagates",
				id:          validID,
				catName:     "Music Updated",
				description: "Desc",
				repo: &stubCategoryRepo{
					findByIDFn: func(id uuid.UUID) (*domain.Category, error) {
						return existing, nil
					},
					updateFn: func(c *domain.Category) error {
						return dbErr
					},
				},
				wantErr: dbErr,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				uc := category.NewCategoryUsecase(tc.repo, discardLogger())
				_, err := uc.AdminUpdateCategory(ctx, tc.id, tc.catName, tc.description)
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected %v, got %v", tc.wantErr, err)
				}
			})
		}
	})

	t.Run("AdminToggleCategoryStatus edge cases and repository errors", func(t *testing.T) {
		existing := &domain.Category{ID: validID, Name: "Music", Status: domain.CategoryStatusActive}

		tests := []struct {
			name       string
			id         uuid.UUID
			status     string
			repo       *stubCategoryRepo
			wantErr    error
			wantStatus string
		}{
			{
				name:    "nil UUID returns ErrCategoryNotFound",
				id:      uuid.Nil,
				status:  domain.CategoryStatusInactive,
				repo:    &stubCategoryRepo{},
				wantErr: domain.ErrCategoryNotFound,
			},
			{
				name:   "normalizes lowercase and padded status",
				id:     validID,
				status: "  inactive  ",
				repo: &stubCategoryRepo{
					findByIDFn: func(id uuid.UUID) (*domain.Category, error) {
						cp := *existing
						return &cp, nil
					},
				},
				wantStatus: domain.CategoryStatusInactive,
			},
			{
				name:   "FindByID unexpected repository error propagates",
				id:     validID,
				status: domain.CategoryStatusInactive,
				repo: &stubCategoryRepo{
					findByIDFn: func(id uuid.UUID) (*domain.Category, error) {
						return nil, dbErr
					},
				},
				wantErr: dbErr,
			},
			{
				name:   "UpdateStatus repository error propagates",
				id:     validID,
				status: domain.CategoryStatusInactive,
				repo: &stubCategoryRepo{
					findByIDFn: func(id uuid.UUID) (*domain.Category, error) {
						cp := *existing
						return &cp, nil
					},
					updateStatusFn: func(id uuid.UUID, status string) error {
						return dbErr
					},
				},
				wantErr: dbErr,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				uc := category.NewCategoryUsecase(tc.repo, discardLogger())
				res, err := uc.AdminToggleCategoryStatus(ctx, tc.id, tc.status)
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("expected %v, got %v", tc.wantErr, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if res.Status != tc.wantStatus {
					t.Errorf("expected status %q, got %q", tc.wantStatus, res.Status)
				}
			})
		}
	})
}
