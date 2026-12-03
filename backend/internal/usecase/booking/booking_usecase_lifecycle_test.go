package booking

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

type stubBookingTxManager struct {
	repos domain.TransactionRepositories
}

func (m *stubBookingTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.repos)
}

type stubBookingTxRepos struct {
	domain.TransactionRepositories
	checkoutRepo domain.CheckoutRepository
	bookingRepo  domain.BookingRepository
	resRepo      domain.SeatReservationRepository
	eventRepo    domain.EventRepository
	scheduleRepo domain.EventScheduleRepository
	settingRepo  domain.EventSettingRepository
	cancelRepo   domain.EventCancellationRepository
}

func (r *stubBookingTxRepos) CheckoutRepository() domain.CheckoutRepository { return r.checkoutRepo }
func (r *stubBookingTxRepos) BookingRepository() domain.BookingRepository   { return r.bookingRepo }
func (r *stubBookingTxRepos) SeatReservationRepository() domain.SeatReservationRepository {
	return r.resRepo
}
func (r *stubBookingTxRepos) EventRepository() domain.EventRepository { return r.eventRepo }
func (r *stubBookingTxRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return r.scheduleRepo
}
func (r *stubBookingTxRepos) EventSettingRepository() domain.EventSettingRepository {
	return r.settingRepo
}
func (r *stubBookingTxRepos) EventCancellationRepository() domain.EventCancellationRepository {
	return r.cancelRepo
}

type stubBkCheckoutRepo struct {
	domain.CheckoutRepository
	checkout *domain.Checkout
}

func (s *stubBkCheckoutRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Checkout, error) {
	return s.checkout, nil
}

type stubBkRepo struct {
	domain.BookingRepository
	existing *domain.Booking
	created  *domain.Booking
}

func (s *stubBkRepo) FindByReservationID(ctx context.Context, resID uuid.UUID) (*domain.Booking, error) {
	if s.existing != nil {
		return s.existing, nil
	}
	return nil, domain.ErrBookingNotFound
}
func (s *stubBkRepo) Create(ctx context.Context, booking *domain.Booking, items []domain.BookingItem) error {
	s.created = booking
	return nil
}

type stubBkResRepo struct {
	domain.SeatReservationRepository
	res   *domain.SeatReservation
	items []domain.SeatReservationItem
}

func (s *stubBkResRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.SeatReservation, error) {
	return s.res, nil
}
func (s *stubBkResRepo) FindItemsByReservationID(ctx context.Context, id uuid.UUID) ([]domain.SeatReservationItem, error) {
	return s.items, nil
}

type stubBkEventRepo struct {
	domain.EventRepository
	event *domain.Event
}

func (s *stubBkEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) { return s.event, nil }

type stubBkScheduleRepo struct {
	domain.EventScheduleRepository
	schedule *domain.EventSchedule
	err      error
}

func (s *stubBkScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return s.schedule, s.err
}

type stubBkSettingRepo struct {
	domain.EventSettingRepository
	setting *domain.EventSetting
}

func (s *stubBkSettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	if s.setting == nil {
		return nil, domain.ErrEventNotFound
	}
	return s.setting, nil
}

type stubBkCancelRepo struct {
	domain.EventCancellationRepository
}

func (s *stubBkCancelRepo) FindByEventID(eventID uuid.UUID) (*domain.EventCancellation, error) {
	return nil, domain.ErrEventNotFound
}

func TestCreateBooking_LifecycleProtection(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	mustClock := func(raw string) time.Time {
		parsed, parseErr := time.Parse("15:04:05", raw)
		require.NoError(t, parseErr)
		return parsed
	}

	userID := uuid.New()
	eventID := uuid.New()
	resID := uuid.New()
	checkoutID := uuid.New()
	ttID := uuid.New()

	buildUsecase := func(pubStatus string, sched *domain.EventSchedule, schedErr error, existingBooking *domain.Booking, now time.Time) *BookingUsecase {
		repos := &stubBookingTxRepos{
			checkoutRepo: &stubBkCheckoutRepo{
				checkout: &domain.Checkout{
					ID:            checkoutID,
					ReservationID: resID,
					UserID:        userID,
					Subtotal:      decimal.NewFromInt(500),
					TotalAmount:   decimal.NewFromInt(500),
					Status:        domain.CheckoutStatusActive,
					ExpiresAt:     now.Add(10 * time.Minute),
				},
			},
			bookingRepo: &stubBkRepo{existing: existingBooking},
			resRepo: &stubBkResRepo{
				res: &domain.SeatReservation{
					ID:        resID,
					UserID:    userID,
					EventID:   eventID,
					Status:    domain.ReservationStatusActive,
					ExpiresAt: now.Add(10 * time.Minute),
				},
				items: []domain.SeatReservationItem{
					{
						ID:            uuid.New(),
						ReservationID: resID,
						TicketTypeID:  &ttID,
						Quantity:      1,
						Price:         decimal.NewFromInt(500),
					},
				},
			},
			eventRepo:    &stubBkEventRepo{event: &domain.Event{ID: eventID, Status: pubStatus}},
			scheduleRepo: &stubBkScheduleRepo{schedule: sched, err: schedErr},
			settingRepo:  &stubBkSettingRepo{},
			cancelRepo:   &stubBkCancelRepo{},
		}
		uc := NewBookingUsecase(&stubBookingTxManager{repos: repos}, nil, slog.Default())
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return now })
		return uc
	}

	t.Run("allows UPCOMING and ONGOING published events", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 14, 0, 0, 0, istLoc)
		for _, status := range []string{"UPCOMING", "ONGOING"} {
			sched := &domain.EventSchedule{
				EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
				StartTime: mustClock("10:00:00"),
				EndTime:   mustClock("18:00:00"),
			}
			if status == "UPCOMING" {
				sched.StartTime = mustClock("16:00:00")
				sched.EndTime = mustClock("20:00:00")
			}
			uc := buildUsecase(domain.EventStatusPublished, sched, nil, nil, now)
			bk, err := uc.CreateBooking(context.Background(), CreateBookingRequest{
				CheckoutID: checkoutID,
				UserID:     userID,
			})
			require.NoError(t, err)
			assert.Equal(t, domain.BookingStatusPending, bk.Status)
		}
	})

	t.Run("rejects new pending booking for COMPLETED, DRAFT, CANCELLED, and missing/invalid schedules", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 18, 5, 0, 0, istLoc)

		_, err := buildUsecase(domain.EventStatusPublished, &domain.EventSchedule{
			EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			StartTime: mustClock("10:00:00"),
			EndTime:   mustClock("18:00:00"),
		}, nil, nil, now).CreateBooking(context.Background(), CreateBookingRequest{
			CheckoutID: checkoutID,
			UserID:     userID,
		})
		require.ErrorIs(t, err, domain.ErrInvalidReservationRequest)

		_, err = buildUsecase(domain.EventStatusDraft, &domain.EventSchedule{
			EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		}, nil, nil, now).CreateBooking(context.Background(), CreateBookingRequest{
			CheckoutID: checkoutID,
			UserID:     userID,
		})
		require.ErrorIs(t, err, domain.ErrEventNotPublic)

		_, err = buildUsecase(domain.EventStatusCancelled, &domain.EventSchedule{
			EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		}, nil, nil, now).CreateBooking(context.Background(), CreateBookingRequest{
			CheckoutID: checkoutID,
			UserID:     userID,
		})
		require.ErrorIs(t, err, domain.ErrEventNotPublic)

		_, err = buildUsecase(domain.EventStatusPublished, nil, domain.ErrEventNotFound, nil, now).CreateBooking(context.Background(), CreateBookingRequest{
			CheckoutID: checkoutID,
			UserID:     userID,
		})
		require.ErrorIs(t, err, domain.ErrInvalidReservationRequest)
	})

	t.Run("returns existing booking even if event concluded", func(t *testing.T) {
		now := time.Date(2026, 12, 2, 10, 0, 0, 0, istLoc)
		existing := &domain.Booking{
			ID:        uuid.New(),
			UserID:    userID,
			EventID:   eventID,
			Status:    domain.BookingStatusConfirmed,
			Total:     decimal.NewFromInt(500),
		}
		uc := buildUsecase(domain.EventStatusPublished, &domain.EventSchedule{
			EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		}, nil, existing, now)

		bk, err := uc.CreateBooking(context.Background(), CreateBookingRequest{
			CheckoutID: checkoutID,
			UserID:     userID,
		})
		require.NoError(t, err)
		assert.Equal(t, existing.ID, bk.ID)
		assert.Equal(t, domain.BookingStatusConfirmed, bk.Status)
	})
}
