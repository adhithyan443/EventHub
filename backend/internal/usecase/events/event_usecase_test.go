package events

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockEventDetailsTxManager struct {
	repos domain.TransactionRepositories
}

func (m *mockEventDetailsTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.repos)
}

type mockEventDetailsTxRepos struct {
	domain.TransactionRepositories
	organizerRepo         domain.OrganizerRepository
	eventRepo             domain.EventRepository
	categoryRepo          domain.CategoryRepository
	scheduleRepo          domain.EventScheduleRepository
	settingRepo           domain.EventSettingRepository
	cancellationRepo      domain.EventCancellationRepository
	contactRepo           domain.EventContactRepository
	venueRepo             domain.VenueRepository
	seatLayoutRepo        domain.SeatLayoutRepository
	seatSectionRepo       domain.SeatSectionRepository
	seatColumnRepo        domain.SeatColumnRepository
	seatRowRepo           domain.SeatRowRepository
	seatRepo              domain.SeatRepository
	ticketTypeRepo        domain.TicketTypeRepository
	bookingRepo           domain.BookingRepository
}

func (m *mockEventDetailsTxRepos) OrganizerRepository() domain.OrganizerRepository { return m.organizerRepo }
func (m *mockEventDetailsTxRepos) EventRepository() domain.EventRepository         { return m.eventRepo }
func (m *mockEventDetailsTxRepos) CategoryRepository() domain.CategoryRepository   { return m.categoryRepo }
func (m *mockEventDetailsTxRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return m.scheduleRepo
}
func (m *mockEventDetailsTxRepos) EventSettingRepository() domain.EventSettingRepository {
	return m.settingRepo
}
func (m *mockEventDetailsTxRepos) EventCancellationRepository() domain.EventCancellationRepository {
	return m.cancellationRepo
}
func (m *mockEventDetailsTxRepos) EventContactRepository() domain.EventContactRepository {
	return m.contactRepo
}
func (m *mockEventDetailsTxRepos) VenueRepository() domain.VenueRepository           { return m.venueRepo }
func (m *mockEventDetailsTxRepos) SeatLayoutRepository() domain.SeatLayoutRepository { return m.seatLayoutRepo }
func (m *mockEventDetailsTxRepos) SeatSectionRepository() domain.SeatSectionRepository {
	return m.seatSectionRepo
}
func (m *mockEventDetailsTxRepos) SeatColumnRepository() domain.SeatColumnRepository { return m.seatColumnRepo }
func (m *mockEventDetailsTxRepos) SeatRowRepository() domain.SeatRowRepository       { return m.seatRowRepo }
func (m *mockEventDetailsTxRepos) SeatRepository() domain.SeatRepository             { return m.seatRepo }
func (m *mockEventDetailsTxRepos) TicketTypeRepository() domain.TicketTypeRepository { return m.ticketTypeRepo }
func (m *mockEventDetailsTxRepos) BookingRepository() domain.BookingRepository       { return m.bookingRepo }
func (m *mockEventDetailsTxRepos) OrganizerProfileRepository() domain.OrganizerProfileRepository {
	return nil
}

type stubOrganizerRepo struct {
	domain.OrganizerRepository
	org *domain.Organizer
	err error
}

func (s *stubOrganizerRepo) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	return s.org, s.err
}
func (s *stubOrganizerRepo) FindByID(id uuid.UUID) (*domain.Organizer, error) {
	return s.org, s.err
}

type stubEventRepo struct {
	domain.EventRepository
	event *domain.Event
	err   error
}

func (s *stubEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	return s.event, s.err
}

type stubCategoryRepo struct {
	domain.CategoryRepository
	cat *domain.Category
}

func (s *stubCategoryRepo) FindByID(id uuid.UUID) (*domain.Category, error) {
	return s.cat, nil
}

type stubScheduleRepo struct {
	domain.EventScheduleRepository
	schedule *domain.EventSchedule
}

func (s *stubScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return s.schedule, nil
}

type stubSettingRepo struct {
	domain.EventSettingRepository
	setting *domain.EventSetting
}

func (s *stubSettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	return s.setting, nil
}

type stubCancellationRepo struct {
	domain.EventCancellationRepository
	cancellation *domain.EventCancellation
}

func (s *stubCancellationRepo) FindByEventID(eventID uuid.UUID) (*domain.EventCancellation, error) {
	return s.cancellation, nil
}

type stubContactRepo struct {
	domain.EventContactRepository
	contact *domain.EventContact
	err     error
}

func (s *stubContactRepo) FindByEventID(eventID uuid.UUID) (*domain.EventContact, error) {
	return s.contact, s.err
}

type stubVenueRepo struct {
	domain.VenueRepository
	venue *domain.Venue
}

func (s *stubVenueRepo) FindByID(id uuid.UUID) (*domain.Venue, error) {
	return s.venue, nil
}

type stubSeatLayoutRepo struct {
	domain.SeatLayoutRepository
	layout *domain.SeatLayout
	err    error
}

func (s *stubSeatLayoutRepo) FindByEventID(eventID uuid.UUID) (*domain.SeatLayout, error) {
	return s.layout, s.err
}

type stubSeatSectionRepo struct {
	domain.SeatSectionRepository
	stats    []domain.SeatSectionWithStats
	sections []domain.SeatSection
}

func (s *stubSeatSectionRepo) FindWithStatsBySeatLayoutID(seatLayoutID uuid.UUID) ([]domain.SeatSectionWithStats, error) {
	return s.stats, nil
}

func (s *stubSeatSectionRepo) FindBySeatLayoutID(seatLayoutID uuid.UUID) ([]domain.SeatSection, error) {
	return s.sections, nil
}

type stubSeatColumnRepo struct {
	domain.SeatColumnRepository
}

func (s *stubSeatColumnRepo) FindBySeatLayoutID(seatLayoutID uuid.UUID) ([]domain.SeatColumn, error) {
	return []domain.SeatColumn{}, nil
}

type stubSeatRowRepo struct {
	domain.SeatRowRepository
}

func (s *stubSeatRowRepo) FindBySectionID(sectionID uuid.UUID) ([]domain.SeatRow, error) {
	return []domain.SeatRow{}, nil
}

type stubSeatRepo struct {
	domain.SeatRepository
}

func (s *stubSeatRepo) FindByRowID(rowID uuid.UUID) ([]domain.Seat, error) {
	return []domain.Seat{}, nil
}

type stubTicketTypeRepo struct {
	domain.TicketTypeRepository
	types []*domain.TicketType
}

func (s *stubTicketTypeRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]*domain.TicketType, error) {
	return s.types, nil
}

type stubEventBookingRepo struct {
	domain.BookingRepository
	stats       domain.AdminEventBookingStats
	statsErr    error
	tierSold    map[uuid.UUID]int
	tierSoldErr error
}

func (s *stubEventBookingRepo) GetBookingStatsByEventID(ctx context.Context, eventID uuid.UUID) (domain.AdminEventBookingStats, error) {
	return s.stats, s.statsErr
}

func (s *stubEventBookingRepo) GetConfirmedSoldByTicketTypeByEventID(ctx context.Context, eventID uuid.UUID) (map[uuid.UUID]int, error) {
	return s.tierSold, s.tierSoldErr
}

func newBaseEventDetailsFixture(seatLayoutType string) (*mockEventDetailsTxRepos, uuid.UUID, uuid.UUID) {
	userID := uuid.New()
	orgID := uuid.New()
	eventID := uuid.New()
	catID := uuid.New()
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

	repos := &mockEventDetailsTxRepos{
		organizerRepo: &stubOrganizerRepo{
			org: &domain.Organizer{ID: orgID, UserID: userID, Status: "ACTIVE"},
		},
		eventRepo: &stubEventRepo{
			event: &domain.Event{
				ID:          eventID,
				OrganizerID: orgID,
				CategoryID:  catID,
				EventType:   "OFFLINE",
				Title:       "EventHub Test Conference",
				Status:      domain.EventStatusPublished,
				Visibility:  "PUBLIC",
				CreatedAt:   now,
				UpdatedAt:   now,
			},
		},
		categoryRepo: &stubCategoryRepo{
			cat: &domain.Category{ID: catID, Name: "Technology"},
		},
		scheduleRepo: &stubScheduleRepo{
			schedule: &domain.EventSchedule{
				ID:        uuid.New(),
				EventID:   eventID,
				EventDate: now,
				StartTime: now,
				EndTime:   now.Add(3 * time.Hour),
			},
		},
		settingRepo: &stubSettingRepo{
			setting: &domain.EventSetting{
				ID:             uuid.New(),
				EventID:        eventID,
				SeatLayoutType: seatLayoutType,
			},
		},
		cancellationRepo: &stubCancellationRepo{
			cancellation: &domain.EventCancellation{
				ID:                  uuid.New(),
				EventID:             eventID,
				CancellationAllowed: true,
				RefundPercentage:    80,
			},
		},
		contactRepo: &stubContactRepo{
			contact: &domain.EventContact{
				ID:      uuid.New(),
				EventID: eventID,
				Name:    "Support Desk",
				Phone:   "+919999999999",
				Email:   "support@eventhub.test",
			},
		},
		venueRepo:       &stubVenueRepo{},
		seatLayoutRepo:  &stubSeatLayoutRepo{err: domain.ErrSeatLayoutNotFound},
		seatSectionRepo: &stubSeatSectionRepo{},
		seatColumnRepo:  &stubSeatColumnRepo{},
		seatRowRepo:     &stubSeatRowRepo{},
		seatRepo:        &stubSeatRepo{},
		ticketTypeRepo:  &stubTicketTypeRepo{},
		bookingRepo:     &stubEventBookingRepo{},
	}

	return repos, userID, eventID
}

func TestGetEventDetails_OptionalContactHandling(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("missing contact returns nil Contact without 404 error", func(t *testing.T) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		repos.contactRepo = &stubContactRepo{err: domain.ErrEventNotFound}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, logger)
		out, err := uc.GetEventDetails(context.Background(), userID, eventID)

		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Nil(t, out.Contact)
	})

	t.Run("unrelated database error from contact repository propagates", func(t *testing.T) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		dbErr := errors.New("connection refused")
		repos.contactRepo = &stubContactRepo{err: dbErr}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, logger)
		out, err := uc.GetEventDetails(context.Background(), userID, eventID)

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.Nil(t, out)
	})
}

func TestGetEventDetails_RealStatisticsAndNoMockRevenue(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("zero sales general event returns zero revenue and IsMock false", func(t *testing.T) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		tierID := uuid.New()
		repos.ticketTypeRepo = &stubTicketTypeRepo{
			types: []*domain.TicketType{
				{
					ID:                tierID,
					EventID:           eventID,
					Name:              "Standard",
					Price:             decimal.NewFromInt(500),
					TotalQuantity:     100,
					AvailableQuantity: 90, // 10 held in unpaid pending reservations
				},
			},
		}
		repos.bookingRepo = &stubEventBookingRepo{
			stats: domain.AdminEventBookingStats{
				TicketsSold:          0,
				TotalRevenue:         decimal.Zero,
				GrossCapturedRevenue: decimal.Zero,
				TotalRefundedAmount:  decimal.Zero,
				NetCapturedRevenue:   decimal.Zero,
			},
			tierSold: map[uuid.UUID]int{},
		}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, logger)
		out, err := uc.GetEventDetails(context.Background(), userID, eventID)

		require.NoError(t, err)
		assert.False(t, out.Statistics.IsMock)
		assert.Equal(t, 0, out.Statistics.TicketsSold)
		assert.Equal(t, 100, out.Statistics.TicketCapacity)
		assert.Equal(t, 0, out.Statistics.PercentageSold)
		assert.True(t, out.Statistics.Revenue.IsZero())
		assert.True(t, out.Statistics.GrossCapturedRevenue.IsZero())
		assert.True(t, out.Statistics.TotalRefundedAmount.IsZero())
		assert.True(t, out.Statistics.NetCapturedRevenue.IsZero())
		require.Len(t, out.TicketTypes, 1)
		assert.Equal(t, 0, out.TicketTypes[0].SoldQuantity, "unpaid reservations must not count as sold")
	})

	t.Run("partially cancelled and refunded general booking keeps gross refunded net distinct", func(t *testing.T) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		tierID := uuid.New()
		repos.ticketTypeRepo = &stubTicketTypeRepo{
			types: []*domain.TicketType{
				{
					ID:                tierID,
					EventID:           eventID,
					Name:              "VIP",
					Price:             decimal.NewFromInt(1000),
					TotalQuantity:     100,
					AvailableQuantity: 92, // e.g., 3 confirmed + 5 unpaid reserved
				},
			},
		}
		repos.bookingRepo = &stubEventBookingRepo{
			stats: domain.AdminEventBookingStats{
				TotalBookings:             2,
				ConfirmedBookings:         1,
				CancelledBookings:         0,
				TicketsSold:               3,
				TotalRevenue:              decimal.NewFromInt(5000),
				GrossCapturedRevenue:      decimal.NewFromInt(5000),
				TotalRefundedAmount:       decimal.NewFromInt(2000),
				NetCapturedRevenue:        decimal.NewFromInt(3000),
				ExceptionalCapturedAmount: decimal.NewFromInt(1000),
				ExceptionalRefundedAmount: decimal.NewFromInt(1000),
			},
			tierSold: map[uuid.UUID]int{tierID: 3},
		}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, logger)
		out, err := uc.GetEventDetails(context.Background(), userID, eventID)

		require.NoError(t, err)
		assert.False(t, out.Statistics.IsMock)
		assert.Equal(t, 3, out.Statistics.TicketsSold)
		assert.Equal(t, 100, out.Statistics.TicketCapacity)
		assert.Equal(t, 3, out.Statistics.PercentageSold)
		assert.True(t, out.Statistics.GrossCapturedRevenue.Equal(decimal.NewFromInt(5000)))
		assert.True(t, out.Statistics.TotalRefundedAmount.Equal(decimal.NewFromInt(2000)))
		assert.True(t, out.Statistics.NetCapturedRevenue.Equal(decimal.NewFromInt(3000)))
		assert.True(t, out.Statistics.ExceptionalCapturedAmount.Equal(decimal.NewFromInt(1000)))
		assert.True(t, out.Statistics.ExceptionalRefundedAmount.Equal(decimal.NewFromInt(1000)))
		assert.True(t, out.Statistics.Revenue.Equal(decimal.NewFromInt(5000)))
		require.Len(t, out.TicketTypes, 1)
		assert.Equal(t, 3, out.TicketTypes[0].SoldQuantity)
	})

	t.Run("seated event uses bookingStats confirmed tickets and preserves PascalCase JSON contract", func(t *testing.T) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeSeated)
		layoutID := uuid.New()
		sectionID := uuid.New()
		repos.seatLayoutRepo = &stubSeatLayoutRepo{
			layout: &domain.SeatLayout{ID: layoutID, EventID: eventID, LayoutName: "Main Hall"},
		}
		repos.seatSectionRepo = &stubSeatSectionRepo{
			stats: []domain.SeatSectionWithStats{
				{
					ID:                sectionID,
					SeatLayoutID:      layoutID,
					Name:              "Balcony",
					Price:             decimal.NewFromInt(750),
					TotalCapacity:     50,
					AvailableQuantity: 46,
					SoldQuantity:      4,
				},
			},
			sections: []domain.SeatSection{},
		}
		repos.bookingRepo = &stubEventBookingRepo{
			stats: domain.AdminEventBookingStats{
				TicketsSold:          4,
				TotalRevenue:         decimal.NewFromInt(3000),
				GrossCapturedRevenue: decimal.NewFromInt(3000),
				TotalRefundedAmount:  decimal.Zero,
				NetCapturedRevenue:   decimal.NewFromInt(3000),
			},
		}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, logger)
		out, err := uc.GetEventDetails(context.Background(), userID, eventID)

		require.NoError(t, err)
		assert.False(t, out.Statistics.IsMock)
		assert.Equal(t, 4, out.Statistics.TicketsSold)
		assert.Equal(t, 50, out.Statistics.TicketCapacity)

		rawJSON, err := json.Marshal(out)
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(rawJSON, &decoded))

		assert.Contains(t, decoded, "Event")
		assert.Contains(t, decoded, "Statistics")
		assert.Contains(t, decoded, "TicketTypes")
		statsMap, ok := decoded["Statistics"].(map[string]any)
		require.True(t, ok)
		assert.Contains(t, statsMap, "TicketsSold")
		assert.Contains(t, statsMap, "GrossCapturedRevenue")
		assert.Contains(t, statsMap, "TotalRefundedAmount")
		assert.Contains(t, statsMap, "NetCapturedRevenue")
		assert.Contains(t, statsMap, "ExceptionalCapturedAmount")
		assert.Contains(t, statsMap, "ExceptionalRefundedAmount")
		assert.Contains(t, statsMap, "IsMock")
		assert.Equal(t, false, statsMap["IsMock"])
	})
}

type capturingLogHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *capturingLogHandler) Enabled(ctx context.Context, level slog.Level) bool { return true }
func (h *capturingLogHandler) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}
func (h *capturingLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler { return h }
func (h *capturingLogHandler) WithGroup(name string) slog.Handler       { return h }

func TestGetEventDetails_ErrorPropagationAndSingleAuthoritativeLog(t *testing.T) {
	t.Run("booking stats failure propagates and logs exactly one error at usecase boundary", func(t *testing.T) {
		handler := &capturingLogHandler{}
		logger := slog.New(handler)

		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		statsErr := errors.New("stats query timeout")
		repos.bookingRepo = &stubEventBookingRepo{statsErr: statsErr}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, logger)
		out, err := uc.GetEventDetails(context.Background(), userID, eventID)

		require.ErrorIs(t, err, statsErr)
		assert.Nil(t, out)

		var errorLogs int
		for _, rec := range handler.records {
			if rec.Level == slog.LevelError {
				errorLogs++
				assert.Equal(t, "event_details_fetch_failed", rec.Message)
			}
		}
		assert.Equal(t, 1, errorLogs)
	})

	t.Run("seated event with nil seatLayout returns empty TicketTypes without error", func(t *testing.T) {
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeSeated)
		repos.seatLayoutRepo = &stubSeatLayoutRepo{err: domain.ErrSeatLayoutNotFound}
		repos.bookingRepo = &stubEventBookingRepo{
			stats: domain.AdminEventBookingStats{
				GrossCapturedRevenue: decimal.Zero,
				TotalRefundedAmount:  decimal.Zero,
				NetCapturedRevenue:   decimal.Zero,
			},
		}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, logger)
		out, err := uc.GetEventDetails(context.Background(), userID, eventID)

		require.NoError(t, err)
		assert.Empty(t, out.TicketTypes)
		assert.False(t, out.Statistics.IsMock)
	})
}
