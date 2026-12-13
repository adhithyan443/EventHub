package admindashboard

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

type mockDashboardRepo struct {
	platform *domain.AdminPlatformOverview
	fin      *domain.AdminFinancialOverview
	trends   *domain.AdminDashboardTrends
	statuses []domain.AdminPaymentStatusBreakdownItem
	recent   []domain.AdminRecentBookingItem

	platformErr error
	finErr      error
	trendsErr   error
	statusErr   error
	recentErr   error

	recentLimitCalled int
	platformCalls     int
}

func (m *mockDashboardRepo) GetPlatformOverview(ctx context.Context) (*domain.AdminPlatformOverview, error) {
	m.platformCalls++
	if m.platformErr != nil {
		return nil, m.platformErr
	}
	if m.platform != nil {
		return m.platform, nil
	}
	return &domain.AdminPlatformOverview{}, nil
}

func (m *mockDashboardRepo) GetFinancialOverview(ctx context.Context, filter domain.AdminDashboardFilter) (*domain.AdminFinancialOverview, error) {
	if m.finErr != nil {
		return nil, m.finErr
	}
	if m.fin != nil {
		return m.fin, nil
	}
	return &domain.AdminFinancialOverview{}, nil
}

func (m *mockDashboardRepo) GetTrends(ctx context.Context, filter domain.AdminDashboardFilter) (*domain.AdminDashboardTrends, error) {
	if m.trendsErr != nil {
		return nil, m.trendsErr
	}
	if m.trends != nil {
		return m.trends, nil
	}
	return &domain.AdminDashboardTrends{}, nil
}

func (m *mockDashboardRepo) GetPaymentStatusBreakdown(ctx context.Context, filter domain.AdminDashboardFilter) ([]domain.AdminPaymentStatusBreakdownItem, error) {
	if m.statusErr != nil {
		return nil, m.statusErr
	}
	return m.statuses, nil
}

func (m *mockDashboardRepo) GetRecentBookings(ctx context.Context, limit int) ([]domain.AdminRecentBookingItem, error) {
	m.recentLimitCalled = limit
	if m.recentErr != nil {
		return nil, m.recentErr
	}
	return m.recent, nil
}

func TestAdminDashboardUsecase_GetDashboardData(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour)
	to := now

	t.Run("aggregates complete dashboard data and requests 5 recent bookings", func(t *testing.T) {
		repo := &mockDashboardRepo{
			platform: &domain.AdminPlatformOverview{
				TotalUsers:      120,
				TotalOrganizers: 15,
				TotalEvents:     40,
				ActiveEvents:    12,
				TotalBookings:   300,
				TicketsSold:     650,
			},
			fin: &domain.AdminFinancialOverview{
				GrossCapturedAmount:       decimal.NewFromInt(100000),
				TotalRefunds:              decimal.NewFromInt(5000),
				NetCapturedAmount:         decimal.NewFromInt(95000),
				PlatformFeeRevenue:        decimal.NewFromInt(5000),
				OrganizerPayableLiability: decimal.NewFromInt(85000),
				Currency:                  "INR",
			},
			trends: &domain.AdminDashboardTrends{
				RevenueTrends: []domain.AdminRevenueTrendPoint{
					{Period: "2026-12-01", GrossVolume: decimal.NewFromInt(50000), PlatformFees: decimal.NewFromInt(2500)},
				},
			},
			statuses: []domain.AdminPaymentStatusBreakdownItem{
				{Status: "SUCCESS", Count: 280, Amount: decimal.NewFromInt(100000)},
			},
			recent: []domain.AdminRecentBookingItem{
				{ID: uuid.New(), BookingNumber: "BK-1001", Amount: decimal.NewFromInt(500), Status: "CONFIRMED"},
			},
		}
		uc := NewAdminDashboardUsecase(repo, slog.New(slog.NewTextHandler(io.Discard, nil)))

		data, err := uc.GetDashboardData(ctx, domain.AdminDashboardFilter{From: &from, To: &to})
		require.NoError(t, err)
		assert.Equal(t, 5, repo.recentLimitCalled)
		assert.Equal(t, int64(120), data.PlatformOverview.TotalUsers)
		assert.True(t, data.FinancialOverview.NetCapturedAmount.Equal(decimal.NewFromInt(95000)))
		assert.Len(t, data.Trends.RevenueTrends, 1)
		assert.Len(t, data.PaymentStatusBreakdown, 1)
		assert.Len(t, data.RecentBookings, 1)
	})

	t.Run("zero-value and empty dashboard data succeeds", func(t *testing.T) {
		repo := &mockDashboardRepo{}
		uc := NewAdminDashboardUsecase(repo, nil)

		data, err := uc.GetDashboardData(ctx, domain.AdminDashboardFilter{})
		require.NoError(t, err)
		assert.Equal(t, int64(0), data.PlatformOverview.TotalUsers)
		assert.True(t, data.FinancialOverview.GrossCapturedAmount.IsZero())
		assert.Empty(t, data.PaymentStatusBreakdown)
		assert.Empty(t, data.RecentBookings)
	})

	t.Run("invalid date range returns ErrInvalidDateRange without calling repo", func(t *testing.T) {
		repo := &mockDashboardRepo{}
		uc := NewAdminDashboardUsecase(repo, nil)

		_, err := uc.GetDashboardData(ctx, domain.AdminDashboardFilter{From: &to, To: &from})
		require.ErrorIs(t, err, domain.ErrInvalidDateRange)
		assert.Equal(t, 0, repo.platformCalls)
	})

	t.Run("equal From and To timestamps succeed", func(t *testing.T) {
		repo := &mockDashboardRepo{}
		uc := NewAdminDashboardUsecase(repo, nil)

		_, err := uc.GetDashboardData(ctx, domain.AdminDashboardFilter{From: &now, To: &now})
		require.NoError(t, err)
	})

	t.Run("propagates repository errors from each dependency call", func(t *testing.T) {
		repoErr := errors.New("dashboard query failed")
		tests := []struct {
			name  string
			setup func(*mockDashboardRepo)
		}{
			{name: "GetPlatformOverview error", setup: func(r *mockDashboardRepo) { r.platformErr = repoErr }},
			{name: "GetFinancialOverview error", setup: func(r *mockDashboardRepo) { r.finErr = repoErr }},
			{name: "GetTrends error", setup: func(r *mockDashboardRepo) { r.trendsErr = repoErr }},
			{name: "GetPaymentStatusBreakdown error", setup: func(r *mockDashboardRepo) { r.statusErr = repoErr }},
			{name: "GetRecentBookings error", setup: func(r *mockDashboardRepo) { r.recentErr = repoErr }},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				repo := &mockDashboardRepo{}
				tc.setup(repo)
				uc := NewAdminDashboardUsecase(repo, slog.New(slog.NewTextHandler(io.Discard, nil)))

				_, err := uc.GetDashboardData(ctx, domain.AdminDashboardFilter{})
				require.ErrorIs(t, err, repoErr)
			})
		}
	})
}
