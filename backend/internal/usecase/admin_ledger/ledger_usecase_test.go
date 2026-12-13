package adminledger

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockLedgerRepo struct {
	listResult     *domain.AdminLedgerListResult
	journalDetail  *domain.AdminLedgerJournalDetail
	overviewResult *domain.AdminFinancialOverviewResponse

	listErr     error
	journalErr  error
	overviewErr error

	lastListFilter     domain.AdminLedgerFilter
	lastOverviewFilter domain.AdminFinancialFilter
	listCalls          int
	journalCalls       int
	overviewCalls      int
}

func (m *mockLedgerRepo) ListJournals(ctx context.Context, filter domain.AdminLedgerFilter) (*domain.AdminLedgerListResult, error) {
	m.listCalls++
	m.lastListFilter = filter
	if m.listErr != nil {
		return nil, m.listErr
	}
	if m.listResult != nil {
		return m.listResult, nil
	}
	return &domain.AdminLedgerListResult{
		Journals: []domain.AdminLedgerJournalListItem{},
		Page:     filter.Page,
		Limit:    filter.Limit,
	}, nil
}

func (m *mockLedgerRepo) GetJournalByID(ctx context.Context, id uuid.UUID) (*domain.AdminLedgerJournalDetail, error) {
	m.journalCalls++
	if m.journalErr != nil {
		return nil, m.journalErr
	}
	if m.journalDetail == nil || m.journalDetail.ID != id {
		return nil, domain.ErrLedgerJournalNotFound
	}
	return m.journalDetail, nil
}

func (m *mockLedgerRepo) GetFinancialOverview(ctx context.Context, filter domain.AdminFinancialFilter) (*domain.AdminFinancialOverviewResponse, error) {
	m.overviewCalls++
	m.lastOverviewFilter = filter
	if m.overviewErr != nil {
		return nil, m.overviewErr
	}
	if m.overviewResult != nil {
		return m.overviewResult, nil
	}
	return &domain.AdminFinancialOverviewResponse{}, nil
}

func TestAdminLedgerUsecase_ListJournals(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	from := now.Add(-24 * time.Hour)
	to := now
	eventID := uuid.New()
	orgID := uuid.New()

	tests := []struct {
		name      string
		filter    domain.AdminLedgerFilter
		setup     func(r *mockLedgerRepo)
		wantErr   error
		wantPage  int
		wantLimit int
		wantCalls int
	}{
		{
			name: "valid filter returns paginated journals",
			filter: domain.AdminLedgerFilter{
				Page:            2,
				Limit:           25,
				TransactionType: "PAYMENT",
				Status:          "POSTED",
				Search:          "booking-123",
				From:            &from,
				To:              &to,
				EventID:         &eventID,
				OrganizerID:     &orgID,
			},
			setup: func(r *mockLedgerRepo) {
				r.listResult = &domain.AdminLedgerListResult{
					Journals: []domain.AdminLedgerJournalListItem{
						{
							ID:          uuid.New(),
							TotalDebit:  decimal.NewFromInt(1000),
							TotalCredit: decimal.NewFromInt(1000),
							IsBalanced:  true,
						},
					},
					Page:         2,
					Limit:        25,
					TotalRecords: 1,
					TotalPages:   1,
				}
			},
			wantPage:  2,
			wantLimit: 25,
			wantCalls: 1,
		},
		{
			name:      "empty result succeeds",
			filter:    domain.AdminLedgerFilter{Page: 1, Limit: 10},
			wantPage:  1,
			wantLimit: 10,
			wantCalls: 1,
		},
		{
			name:      "normalizes page below 1 and limit below 1",
			filter:    domain.AdminLedgerFilter{Page: 0, Limit: 0},
			wantPage:  1,
			wantLimit: 10,
			wantCalls: 1,
		},
		{
			name:      "normalizes limit above 100 to 10",
			filter:    domain.AdminLedgerFilter{Page: 1, Limit: 150},
			wantPage:  1,
			wantLimit: 10,
			wantCalls: 1,
		},
		{
			name:      "invalid date range returns ErrInvalidDateRange without calling repo",
			filter:    domain.AdminLedgerFilter{From: &to, To: &from},
			wantErr:   domain.ErrInvalidDateRange,
			wantCalls: 0,
		},
		{
			name:   "repository error propagates",
			filter: domain.AdminLedgerFilter{Page: 1, Limit: 10},
			setup: func(r *mockLedgerRepo) {
				r.listErr = errors.New("ledger query error")
			},
			wantErr:   errors.New("ledger query error"),
			wantCalls: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &mockLedgerRepo{}
			if tc.setup != nil {
				tc.setup(repo)
			}
			uc := NewAdminLedgerUsecase(repo, slog.New(slog.NewTextHandler(io.Discard, nil)))

			res, err := uc.ListJournals(ctx, tc.filter)
			assert.Equal(t, tc.wantCalls, repo.listCalls)
			if tc.wantErr != nil {
				require.Error(t, err)
				if errors.Is(tc.wantErr, domain.ErrInvalidDateRange) {
					assert.ErrorIs(t, err, domain.ErrInvalidDateRange)
				} else {
					assert.Contains(t, err.Error(), tc.wantErr.Error())
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantPage, repo.lastListFilter.Page)
			assert.Equal(t, tc.wantLimit, repo.lastListFilter.Limit)
			assert.Equal(t, tc.wantPage, res.Page)
			assert.Equal(t, tc.wantLimit, res.Limit)
		})
	}
}

func TestAdminLedgerUsecase_GetJournal(t *testing.T) {
	ctx := context.Background()
	journalID := uuid.New()

	t.Run("nil UUID returns ErrLedgerJournalNotFound without calling repo", func(t *testing.T) {
		repo := &mockLedgerRepo{}
		uc := NewAdminLedgerUsecase(repo, nil)

		_, err := uc.GetJournal(ctx, uuid.Nil)
		assert.ErrorIs(t, err, domain.ErrLedgerJournalNotFound)
		assert.Equal(t, 0, repo.journalCalls)
	})

	t.Run("returns balanced journal detail", func(t *testing.T) {
		repo := &mockLedgerRepo{
			journalDetail: &domain.AdminLedgerJournalDetail{
				ID:              journalID,
				TransactionType: "PAYMENT",
				TotalDebit:      decimal.NewFromInt(500),
				TotalCredit:     decimal.NewFromInt(500),
				IsBalanced:      true,
				Entries: []domain.AdminLedgerEntryItem{
					{EntryType: "DEBIT", Amount: decimal.NewFromInt(500)},
					{EntryType: "CREDIT", Amount: decimal.NewFromInt(500)},
				},
			},
		}
		uc := NewAdminLedgerUsecase(repo, nil)

		detail, err := uc.GetJournal(ctx, journalID)
		require.NoError(t, err)
		assert.True(t, detail.IsBalanced)
		assert.True(t, detail.TotalDebit.Equal(detail.TotalCredit))
		assert.Len(t, detail.Entries, 2)
	})

	t.Run("missing journal returns ErrLedgerJournalNotFound", func(t *testing.T) {
		repo := &mockLedgerRepo{}
		uc := NewAdminLedgerUsecase(repo, nil)

		_, err := uc.GetJournal(ctx, uuid.New())
		assert.ErrorIs(t, err, domain.ErrLedgerJournalNotFound)
	})

	t.Run("repository error propagates", func(t *testing.T) {
		repo := &mockLedgerRepo{journalErr: errors.New("db error")}
		uc := NewAdminLedgerUsecase(repo, nil)

		_, err := uc.GetJournal(ctx, journalID)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "db error")
	})
}

func TestAdminLedgerUsecase_GetFinancialOverview(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	from := now.Add(-48 * time.Hour)
	to := now

	t.Run("returns financial overview for valid filter", func(t *testing.T) {
		repo := &mockLedgerRepo{
			overviewResult: &domain.AdminFinancialOverviewResponse{
				Metrics: domain.AdminFinancialMetrics{
					TotalGrossCollections: decimal.NewFromInt(20000),
					TotalRefunds:          decimal.NewFromInt(2000),
					NetCollections:        decimal.NewFromInt(18000),
					PlatformRevenue:       decimal.NewFromInt(1000),
					TaxLiability:          decimal.NewFromInt(180),
					OrganizerEarnings:     decimal.NewFromInt(16820),
					Currency:              "INR",
				},
			},
		}
		uc := NewAdminLedgerUsecase(repo, nil)

		res, err := uc.GetFinancialOverview(ctx, domain.AdminFinancialFilter{From: &from, To: &to})
		require.NoError(t, err)
		assert.True(t, res.Metrics.NetCollections.Equal(decimal.NewFromInt(18000)))
		assert.Equal(t, 1, repo.overviewCalls)
	})

	t.Run("invalid date range returns ErrInvalidDateRange without calling repo", func(t *testing.T) {
		repo := &mockLedgerRepo{}
		uc := NewAdminLedgerUsecase(repo, nil)

		_, err := uc.GetFinancialOverview(ctx, domain.AdminFinancialFilter{From: &to, To: &from})
		require.ErrorIs(t, err, domain.ErrInvalidDateRange)
		assert.Equal(t, 0, repo.overviewCalls)
	})

	t.Run("repository error propagates", func(t *testing.T) {
		repo := &mockLedgerRepo{overviewErr: errors.New("overview error")}
		uc := NewAdminLedgerUsecase(repo, nil)

		_, err := uc.GetFinancialOverview(ctx, domain.AdminFinancialFilter{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "overview error")
	})
}
