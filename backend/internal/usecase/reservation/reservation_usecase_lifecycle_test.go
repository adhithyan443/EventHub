package reservation

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubReservationTxManager struct {
	repos domain.TransactionRepositories
}

func (m *stubReservationTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.repos)
}

type stubReservationTxRepos struct {
	domain.TransactionRepositories
	eventRepo       domain.EventRepository
	scheduleRepo    domain.EventScheduleRepository
	settingRepo     domain.EventSettingRepository
	reservationRepo domain.SeatReservationRepository
	ticketTypeRepo  domain.TicketTypeRepository
}

func (r *stubReservationTxRepos) EventRepository() domain.EventRepository { return r.eventRepo }
func (r *stubReservationTxRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return r.scheduleRepo
}
func (r *stubReservationTxRepos) EventSettingRepository() domain.EventSettingRepository {
	return r.settingRepo
}
func (r *stubReservationTxRepos) SeatReservationRepository() domain.SeatReservationRepository {
	return r.reservationRepo
}
func (r *stubReservationTxRepos) TicketTypeRepository() domain.TicketTypeRepository {
	return r.ticketTypeRepo
}

type stubResEventRepo struct {
	domain.EventRepository
	event *domain.Event
}

func (s *stubResEventRepo) FindByIDForUpdate(id uuid.UUID) (*domain.Event, error) {
	return s.event, nil
}

type stubResScheduleRepo struct {
	domain.EventScheduleRepository
	schedule *domain.EventSchedule
	err      error
}

func (s *stubResScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return s.schedule, s.err
}

type stubResSettingRepo struct {
	domain.EventSettingRepository
	setting *domain.EventSetting
}

func (s *stubResSettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	return s.setting, nil
}

type stubResSeatReservationRepo struct {
	domain.SeatReservationRepository
}

func (s *stubResSeatReservationRepo) Create(ctx context.Context, r *domain.SeatReservation) error {
	return nil
}
func (s *stubResSeatReservationRepo) CreateItem(ctx context.Context, item *domain.SeatReservationItem) error {
	return nil
}

type stubResTicketTypeRepo struct {
	domain.TicketTypeRepository
	ticketType *domain.TicketType
}

func (s *stubResTicketTypeRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.TicketType, error) {
	return s.ticketType, nil
}

func (s *stubResTicketTypeRepo) ReserveQuantityIfAvailable(ctx context.Context, ticketTypeID uuid.UUID, quantity int) error {
	return nil
}

func TestCreateReservation_LifecycleAndScheduleGuards(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	mustClock := func(raw string) time.Time {
		parsed, parseErr := time.Parse("15:04:05", raw)
		require.NoError(t, parseErr)
		return parsed
	}

	nowIST := time.Date(2026, 12, 1, 14, 0, 0, 0, istLoc)
	userID := uuid.New()
	eventID := uuid.New()
	ticketTypeID := uuid.New()

	baseReq := CreateReservationRequest{
		UserID:       userID,
		EventID:      eventID,
		TicketTypeID: &ticketTypeID,
		Quantity:     1,
	}

	buildUsecase := func(schedule *domain.EventSchedule, schedErr error, nilSchedRepo bool) *ReservationUsecase {
		var schedRepo domain.EventScheduleRepository = &stubResScheduleRepo{schedule: schedule, err: schedErr}
		if nilSchedRepo {
			schedRepo = nil
		}
		repos := &stubReservationTxRepos{
			eventRepo: &stubResEventRepo{
				event: &domain.Event{
					ID:        eventID,
					EventType: domain.EventTypeOnline,
					Status:    domain.EventStatusPublished,
				},
			},
			scheduleRepo: schedRepo,
			settingRepo: &stubResSettingRepo{
				setting: &domain.EventSetting{
					EventID:             eventID,
					SeatLayoutType:      SeatLayoutTypeGeneral,
					BookingLimitPerUser: 5,
				},
			},
			reservationRepo: &stubResSeatReservationRepo{},
			ticketTypeRepo: &stubResTicketTypeRepo{
				ticketType: &domain.TicketType{
					ID:      ticketTypeID,
					EventID: eventID,
					Name:    "Standard",
					Price:   decimal.NewFromInt(100),
				},
			},
		}
		uc := NewReservationUsecase(&stubReservationTxManager{repos: repos}, slog.Default())
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return nowIST })
		return uc
	}

	t.Run("allows reservation for UPCOMING published event", func(t *testing.T) {
		uc := buildUsecase(&domain.EventSchedule{
			EventID:   eventID,
			EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			StartTime: mustClock("16:00:00"),
			EndTime:   mustClock("20:00:00"),
		}, nil, false)

		res, err := uc.CreateReservation(context.Background(), baseReq)
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.Equal(t, domain.ReservationStatusActive, res.Status)
	})

	t.Run("allows reservation for ONGOING published event", func(t *testing.T) {
		uc := buildUsecase(&domain.EventSchedule{
			EventID:   eventID,
			EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			StartTime: mustClock("10:00:00"),
			EndTime:   mustClock("18:00:00"),
		}, nil, false)

		res, err := uc.CreateReservation(context.Background(), baseReq)
		require.NoError(t, err)
		require.NotNil(t, res)
	})

	t.Run("blocks reservation for COMPLETED published event even without SalesEndDate", func(t *testing.T) {
		uc := buildUsecase(&domain.EventSchedule{
			EventID:   eventID,
			EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		}, nil, false)

		_, err := uc.CreateReservation(context.Background(), baseReq)
		require.ErrorIs(t, err, domain.ErrInvalidReservationRequest)
	})

	t.Run("blocks reservation when schedule is missing or invalid", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			schedule     *domain.EventSchedule
			schedErr     error
			nilSchedRepo bool
		}{
			{name: "nil schedule repo", nilSchedRepo: true},
			{name: "schedule lookup not found", schedErr: domain.ErrEventNotFound},
			{name: "nil schedule returned", schedule: nil},
			{
				name: "invalid clock order (no overnight support)",
				schedule: &domain.EventSchedule{
					EventID:   eventID,
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("20:00:00"),
					EndTime:   mustClock("02:00:00"),
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				uc := buildUsecase(tc.schedule, tc.schedErr, tc.nilSchedRepo)
				_, err := uc.CreateReservation(context.Background(), baseReq)
				require.ErrorIs(t, err, domain.ErrInvalidReservationRequest)
			})
		}
	})
}
