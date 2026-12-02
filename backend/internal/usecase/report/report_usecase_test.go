package report

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appLogger "github.com/adhithyan443/EventHub/backend/internal/logger"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubReportRepo struct {
	adminRevenueResult    *domain.AdminRevenueReportResult
	adminRevenueErr       error
	adminBookingResult    *domain.AdminBookingReportResult
	adminBookingErr       error
	adminRefundResult     *domain.AdminRefundReportResult
	adminRefundErr        error
	eventPerfResult       *domain.EventPerformanceReportResult
	eventPerfErr          error
	orgRevenueResult      *domain.OrganizerRevenueReportResult
	orgRevenueErr         error
	orgBreakdownResult    []domain.OrganizerAttendeeEventStats
	orgBreakdownErr       error
	capturedFilter        domain.ReportFilter
	capturedOrganizerID   uuid.UUID
	capturedAttendeeScope domain.OrganizerAttendeeFilter
	streamErr             error
}

func (s *stubReportRepo) GetAdminRevenueReport(ctx context.Context, filter domain.ReportFilter) (*domain.AdminRevenueReportResult, error) {
	s.capturedFilter = filter
	return s.adminRevenueResult, s.adminRevenueErr
}

func (s *stubReportRepo) StreamAdminRevenueReport(ctx context.Context, filter domain.ReportFilter, fn func(domain.RevenueReportItem) error) error {
	s.capturedFilter = filter
	return s.streamErr
}

func (s *stubReportRepo) GetAdminBookingReport(ctx context.Context, filter domain.ReportFilter) (*domain.AdminBookingReportResult, error) {
	s.capturedFilter = filter
	return s.adminBookingResult, s.adminBookingErr
}

func (s *stubReportRepo) StreamAdminBookingReport(ctx context.Context, filter domain.ReportFilter, fn func(domain.AdminBookingReportItem) error) error {
	s.capturedFilter = filter
	return s.streamErr
}

func (s *stubReportRepo) GetAdminRefundReport(ctx context.Context, filter domain.ReportFilter) (*domain.AdminRefundReportResult, error) {
	s.capturedFilter = filter
	return s.adminRefundResult, s.adminRefundErr
}

func (s *stubReportRepo) StreamAdminRefundReport(ctx context.Context, filter domain.ReportFilter, fn func(domain.AdminRefundReportItem) error) error {
	s.capturedFilter = filter
	return s.streamErr
}

func (s *stubReportRepo) GetEventPerformanceReport(ctx context.Context, filter domain.ReportFilter) (*domain.EventPerformanceReportResult, error) {
	s.capturedFilter = filter
	return s.eventPerfResult, s.eventPerfErr
}

func (s *stubReportRepo) StreamEventPerformanceReport(ctx context.Context, filter domain.ReportFilter, fn func(domain.EventPerformanceReportItem) error) error {
	s.capturedFilter = filter
	return s.streamErr
}

func (s *stubReportRepo) GetOrganizerRevenueReport(ctx context.Context, organizerID uuid.UUID, filter domain.ReportFilter) (*domain.OrganizerRevenueReportResult, error) {
	s.capturedOrganizerID = organizerID
	s.capturedFilter = filter
	return s.orgRevenueResult, s.orgRevenueErr
}

func (s *stubReportRepo) StreamOrganizerRevenueReport(ctx context.Context, organizerID uuid.UUID, filter domain.ReportFilter, fn func(domain.RevenueReportItem) error) error {
	s.capturedOrganizerID = organizerID
	s.capturedFilter = filter
	return s.streamErr
}

func (s *stubReportRepo) GetOrganizerAttendeeEventBreakdown(ctx context.Context, organizerID uuid.UUID, filter domain.OrganizerAttendeeFilter) ([]domain.OrganizerAttendeeEventStats, error) {
	s.capturedOrganizerID = organizerID
	s.capturedAttendeeScope = filter
	return s.orgBreakdownResult, s.orgBreakdownErr
}

type stubOrganizerRepo struct {
	domain.OrganizerRepository
	byUser map[uuid.UUID]*domain.Organizer
}

func (s *stubOrganizerRepo) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	org, ok := s.byUser[userID]
	if !ok {
		return nil, domain.ErrOrganizerNotFound
	}
	return org, nil
}

type stubEventRepo struct {
	domain.EventRepository
	events map[uuid.UUID]*domain.Event
}

func (s *stubEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	ev, ok := s.events[id]
	if !ok {
		return nil, domain.ErrEventNotFound
	}
	return ev, nil
}

type stubBookingRepo struct {
	domain.BookingRepository
	stats          *domain.OrganizerBookingStats
	pages          map[int]*domain.OrganizerBookingListResult
	capturedFilter domain.OrganizerBookingFilter
}

func (s *stubBookingRepo) GetOrganizerBookingStats(ctx context.Context, filter domain.OrganizerBookingFilter) (*domain.OrganizerBookingStats, error) {
	s.capturedFilter = filter
	return s.stats, nil
}

func (s *stubBookingRepo) FindOrganizerBookings(ctx context.Context, filter domain.OrganizerBookingFilter) (*domain.OrganizerBookingListResult, error) {
	s.capturedFilter = filter
	if p, ok := s.pages[filter.Page]; ok {
		return p, nil
	}
	return &domain.OrganizerBookingListResult{}, nil
}

type stubTicketRepo struct {
	domain.TicketRepository
	stats          *domain.OrganizerAttendeeStats
	list           *domain.OrganizerAttendeeListResult
	streamItems    []domain.OrganizerAttendeeListItem
	capturedFilter domain.OrganizerAttendeeFilter
}

func (s *stubTicketRepo) GetOrganizerAttendeeStats(ctx context.Context, filter domain.OrganizerAttendeeFilter) (*domain.OrganizerAttendeeStats, error) {
	s.capturedFilter = filter
	return s.stats, nil
}

func (s *stubTicketRepo) FindOrganizerAttendees(ctx context.Context, filter domain.OrganizerAttendeeFilter) (*domain.OrganizerAttendeeListResult, error) {
	s.capturedFilter = filter
	return s.list, nil
}

func (s *stubTicketRepo) StreamOrganizerAttendees(ctx context.Context, filter domain.OrganizerAttendeeFilter, fn func(domain.OrganizerAttendeeListItem) error) error {
	s.capturedFilter = filter
	for _, item := range s.streamItems {
		if err := fn(item); err != nil {
			return err
		}
	}
	return nil
}

type stubBalanceUC struct {
	proj *domain.OrganizerBalanceProjection
	err  error
}

func (s *stubBalanceUC) GetOrganizerBalanceProjection(ctx context.Context, userID uuid.UUID) (*domain.OrganizerBalanceProjection, error) {
	return s.proj, s.err
}

func TestAdminReportUsecase_ValidationAndDelegation(t *testing.T) {
	var logBuf bytes.Buffer
	testLogger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	repo := &stubReportRepo{
		adminRevenueResult: &domain.AdminRevenueReportResult{
			Summary: domain.AdminRevenueReportSummary{Currency: "INR"},
		},
	}
	uc, err := NewAdminReportUsecase(repo, testLogger)
	require.NoError(t, err)

	t.Run("rejects invalid date range", func(t *testing.T) {
		start := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
		end := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
		_, err := uc.GetRevenueReport(context.Background(), domain.ReportFilter{
			StartDate: &start,
			EndDate:   &end,
		})
		require.ErrorIs(t, err, domain.ErrInvalidReportDateRange)
	})

	t.Run("rejects invalid payment/refund/booking/event enums", func(t *testing.T) {
		_, err := uc.GetRevenueReport(context.Background(), domain.ReportFilter{PaymentStatus: "BOGUS"})
		require.ErrorIs(t, err, domain.ErrInvalidReportFilter)

		_, err = uc.GetBookingReport(context.Background(), domain.ReportFilter{BookingStatus: "UNKNOWN"})
		require.ErrorIs(t, err, domain.ErrInvalidReportFilter)

		_, err = uc.GetRefundReport(context.Background(), domain.ReportFilter{RefundStatus: "WRONG"})
		require.ErrorIs(t, err, domain.ErrInvalidReportFilter)

		_, err = uc.GetEventPerformanceReport(context.Background(), domain.ReportFilter{Status: "ARCHIVED"})
		require.ErrorIs(t, err, domain.ErrInvalidReportFilter)
	})

	t.Run("normalizes pagination defaults and logs request_id", func(t *testing.T) {
		ctx := appLogger.WithRequestID(context.Background(), "req-admin-42")
		res, err := uc.GetRevenueReport(ctx, domain.ReportFilter{PaymentStatus: "refunded"})
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.Equal(t, 1, repo.capturedFilter.Page)
		assert.Equal(t, 10, repo.capturedFilter.Limit)
		assert.Equal(t, "REFUNDED", repo.capturedFilter.PaymentStatus)
		assert.Contains(t, logBuf.String(), "req-admin-42")
	})

	t.Run("propagates repository errors unchanged", func(t *testing.T) {
		dbErr := errors.New("connection refused")
		repo.adminRefundErr = dbErr
		_, err := uc.GetRefundReport(context.Background(), domain.ReportFilter{})
		require.ErrorIs(t, err, dbErr)
	})
}

func TestOrganizerReportUsecase_TenantIsolationAndReports(t *testing.T) {
	userA := uuid.New()
	orgA := uuid.New()
	orgB := uuid.New()
	eventA := uuid.New()
	eventB := uuid.New()

	orgRepo := &stubOrganizerRepo{
		byUser: map[uuid.UUID]*domain.Organizer{
			userA: {ID: orgA, UserID: userA, Status: "APPROVED"},
		},
	}
	eventRepo := &stubEventRepo{
		events: map[uuid.UUID]*domain.Event{
			eventA: {ID: eventA, OrganizerID: orgA, Title: "Org A Concert"},
			eventB: {ID: eventB, OrganizerID: orgB, Title: "Org B Concert"},
		},
	}
	reportRepo := &stubReportRepo{
		orgRevenueResult: &domain.OrganizerRevenueReportResult{
			Summary: domain.OrganizerRevenueReportSummary{
				GrossCapturedAmount: decimal.RequireFromString("5000.00"),
				Currency:            "INR",
			},
		},
		orgBreakdownResult: []domain.OrganizerAttendeeEventStats{
			{EventID: eventA, EventTitle: "Org A Concert", CheckedInCount: 12},
		},
	}
	bookingRepo := &stubBookingRepo{
		stats: &domain.OrganizerBookingStats{TotalBookings: 3, Currency: "INR"},
		pages: map[int]*domain.OrganizerBookingListResult{
			1: {Bookings: []domain.OrganizerBookingListItem{{BookingNumber: "BK-1"}, {BookingNumber: "BK-2"}}, TotalPages: 2},
			2: {Bookings: []domain.OrganizerBookingListItem{{BookingNumber: "BK-3"}}, TotalPages: 2},
		},
	}
	ticketRepo := &stubTicketRepo{
		stats: &domain.OrganizerAttendeeStats{TotalIssuedTickets: 15, CheckedInTickets: 12},
		list:  &domain.OrganizerAttendeeListResult{Attendees: []domain.OrganizerAttendeeListItem{{TicketCode: "T-1"}}, TotalRecords: 1},
	}
	balanceUC := &stubBalanceUC{
		proj: &domain.OrganizerBalanceProjection{
			SettledAmount:          decimal.RequireFromString("2000.00"),
			InFlightSettlementHold: decimal.RequireFromString("500.00"),
			AvailableBalance:       decimal.RequireFromString("1800.00"),
		},
	}

	uc, err := NewOrganizerReportUsecase(reportRepo, orgRepo, eventRepo, bookingRepo, ticketRepo, balanceUC, slog.Default())
	require.NoError(t, err)

	t.Run("overrides spoofed OrganizerID and attaches live balance summary when unfiltered", func(t *testing.T) {
		spoofedOrg := orgB
		res, err := uc.GetRevenueReport(context.Background(), userA, domain.ReportFilter{OrganizerID: &spoofedOrg})
		require.NoError(t, err)
		assert.Equal(t, orgA, reportRepo.capturedOrganizerID)
		require.NotNil(t, reportRepo.capturedFilter.OrganizerID)
		assert.Equal(t, orgA, *reportRepo.capturedFilter.OrganizerID)
		require.NotNil(t, res.Summary.SettledAmount)
		assert.Equal(t, "2000.00", res.Summary.SettledAmount.StringFixed(2))
		assert.Equal(t, "500.00", res.Summary.PendingSettlementAmount.StringFixed(2))
		assert.Equal(t, "1800.00", res.Summary.AvailableSettlementBalance.StringFixed(2))
	})

	t.Run("rejects access to foreign organizer event", func(t *testing.T) {
		_, err := uc.GetEventPerformanceReport(context.Background(), userA, domain.ReportFilter{EventID: &eventB})
		require.ErrorIs(t, err, domain.ErrUnauthorizedReportAccess)
	})

	t.Run("streams multi-page organizer bookings cleanly", func(t *testing.T) {
		var collected []string
		err := uc.StreamBookingReport(context.Background(), userA, domain.ReportFilter{EventID: &eventA}, func(item domain.OrganizerBookingListItem) error {
			collected = append(collected, item.BookingNumber)
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"BK-1", "BK-2", "BK-3"}, collected)
		assert.Equal(t, orgA, bookingRepo.capturedFilter.OrganizerID)
	})

	t.Run("combines attendee stats, event breakdown, and paginated list", func(t *testing.T) {
		res, err := uc.GetAttendeeReport(context.Background(), userA, domain.ReportFilter{CheckInStatus: "used"})
		require.NoError(t, err)
		assert.Equal(t, int64(12), res.Summary.CheckedInTickets)
		assert.Len(t, res.EventBreakdown, 1)
		assert.Len(t, res.Attendees, 1)
		assert.Equal(t, "USED", ticketRepo.capturedFilter.CheckInStatus)
	})
}
