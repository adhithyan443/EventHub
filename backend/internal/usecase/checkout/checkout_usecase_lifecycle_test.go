package checkout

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

type stubTxManager struct {
	repos domain.TransactionRepositories
}

func (m *stubTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.repos)
}

type stubTxRepos struct {
	domain.TransactionRepositories
	reservationRepo domain.SeatReservationRepository
	checkoutRepo    domain.CheckoutRepository
	eventRepo       domain.EventRepository
	scheduleRepo    domain.EventScheduleRepository
	settingRepo     domain.EventSettingRepository
	pricingRepo     domain.PricingTaxConfigurationRepository
}

func (r *stubTxRepos) SeatReservationRepository() domain.SeatReservationRepository {
	return r.reservationRepo
}
func (r *stubTxRepos) CheckoutRepository() domain.CheckoutRepository     { return r.checkoutRepo }
func (r *stubTxRepos) EventRepository() domain.EventRepository           { return r.eventRepo }
func (r *stubTxRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return r.scheduleRepo
}
func (r *stubTxRepos) EventSettingRepository() domain.EventSettingRepository {
	return r.settingRepo
}
func (r *stubTxRepos) PricingTaxConfigurationRepository() domain.PricingTaxConfigurationRepository {
	return r.pricingRepo
}

type stubResRepo struct {
	domain.SeatReservationRepository
	res   *domain.SeatReservation
	items []domain.SeatReservationItem
}

func (s *stubResRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.SeatReservation, error) {
	return s.res, nil
}
func (s *stubResRepo) FindItemsByReservationID(ctx context.Context, id uuid.UUID) ([]domain.SeatReservationItem, error) {
	return s.items, nil
}

type stubCheckoutRepo struct {
	domain.CheckoutRepository
	created *domain.Checkout
}

func (s *stubCheckoutRepo) FindByReservationID(ctx context.Context, reservationID uuid.UUID) (*domain.Checkout, error) {
	return nil, domain.ErrCheckoutNotFound
}
func (s *stubCheckoutRepo) Create(ctx context.Context, checkout *domain.Checkout) error {
	s.created = checkout
	return nil
}

type stubCheckoutEventRepo struct {
	domain.EventRepository
	event *domain.Event
}

func (s *stubCheckoutEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	return s.event, nil
}

type stubCheckoutScheduleRepo struct {
	domain.EventScheduleRepository
	schedule *domain.EventSchedule
	err      error
}

func (s *stubCheckoutScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return s.schedule, s.err
}

type stubCheckoutSettingRepo struct {
	domain.EventSettingRepository
	setting *domain.EventSetting
}

func (s *stubCheckoutSettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	if s.setting == nil {
		return nil, domain.ErrEventNotFound
	}
	return s.setting, nil
}

type stubPricingRepo struct {
	domain.PricingTaxConfigurationRepository
}

func (s *stubPricingRepo) FindActiveAt(ctx context.Context, at time.Time) (*domain.PricingTaxConfiguration, error) {
	return &domain.PricingTaxConfiguration{
		ID:                 uuid.New(),
		Version:            1,
		Status:             domain.PricingTaxStatusActive,
		PlatformFeeEnabled: false,
		PlatformFeePercent: decimal.Zero,
		TaxEnabled:         false,
		TaxPercent:         decimal.Zero,
		TaxBasis:           domain.TaxBasisPlatformFeeOnly,
		EffectiveFrom:      at.Add(-time.Hour),
	}, nil
}

func TestCreateCheckout_LifecycleProtection(t *testing.T) {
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
	ttID := uuid.New()

	buildUsecase := func(pubStatus string, sched *domain.EventSchedule, schedErr error, setting *domain.EventSetting, now time.Time) *CheckoutUsecase {
		repos := &stubTxRepos{
			reservationRepo: &stubResRepo{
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
						Quantity:      2,
						Price:         decimal.NewFromInt(500),
					},
				},
			},
			checkoutRepo: &stubCheckoutRepo{},
			eventRepo: &stubCheckoutEventRepo{
				event: &domain.Event{ID: eventID, Status: pubStatus},
			},
			scheduleRepo: &stubCheckoutScheduleRepo{schedule: sched, err: schedErr},
			settingRepo:  &stubCheckoutSettingRepo{setting: setting},
			pricingRepo:  &stubPricingRepo{},
		}
		uc := NewCheckoutUsecase(&stubTxManager{repos: repos}, slog.Default())
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return now })
		return uc
	}

	t.Run("allows UPCOMING and ONGOING published events", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 14, 0, 0, 0, istLoc)
		for _, tc := range []struct {
			name string
			sched *domain.EventSchedule
		}{
			{
				name: "UPCOMING",
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("16:00:00"),
					EndTime:   mustClock("20:00:00"),
				},
			},
			{
				name: "ONGOING",
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("10:00:00"),
					EndTime:   mustClock("18:00:00"),
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				uc := buildUsecase(domain.EventStatusPublished, tc.sched, nil, nil, now)
				co, err := uc.CreateCheckout(context.Background(), CreateCheckoutRequest{
					ReservationID: resID,
					UserID:        userID,
				})
				require.NoError(t, err)
				require.NotNil(t, co)
				assert.Equal(t, domain.CheckoutStatusActive, co.Status)
			})
		}
	})

	t.Run("blocks COMPLETED event including reservation created before end and checked out after completion", func(t *testing.T) {
		// Reservation created at 17:55 (expires 18:05), event ended at 18:00, checkout attempted at 18:02.
		sched := &domain.EventSchedule{
			EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			StartTime: mustClock("10:00:00"),
			EndTime:   mustClock("18:00:00"),
		}
		checkoutTimeAfterEnd := time.Date(2026, 12, 1, 18, 2, 0, 0, istLoc)

		uc := buildUsecase(domain.EventStatusPublished, sched, nil, nil, checkoutTimeAfterEnd)
		_, err := uc.CreateCheckout(context.Background(), CreateCheckoutRequest{
			ReservationID: resID,
			UserID:        userID,
		})
		require.ErrorIs(t, err, domain.ErrInvalidReservationRequest)
	})

	t.Run("blocks DRAFT and CANCELLED events", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 14, 0, 0, 0, istLoc)
		sched := &domain.EventSchedule{
			EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		}
		for _, status := range []string{domain.EventStatusDraft, domain.EventStatusCancelled} {
			uc := buildUsecase(status, sched, nil, nil, now)
			_, err := uc.CreateCheckout(context.Background(), CreateCheckoutRequest{
				ReservationID: resID,
				UserID:        userID,
			})
			require.ErrorIs(t, err, domain.ErrEventNotPublic)
		}
	})

	t.Run("blocks missing and invalid schedules and expired sales window", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 14, 0, 0, 0, istLoc)
		yesterday := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

		cases := []struct {
			name     string
			sched    *domain.EventSchedule
			schedErr error
			setting  *domain.EventSetting
		}{
			{name: "missing schedule", schedErr: domain.ErrEventNotFound},
			{
				name: "invalid schedule end before start",
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("20:00:00"),
					EndTime:   mustClock("02:00:00"),
				},
			},
			{
				name: "sales window closed",
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
				setting: &domain.EventSetting{SalesEndDate: &yesterday},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				uc := buildUsecase(domain.EventStatusPublished, tc.sched, tc.schedErr, tc.setting, now)
				_, err := uc.CreateCheckout(context.Background(), CreateCheckoutRequest{
					ReservationID: resID,
					UserID:        userID,
				})
				require.ErrorIs(t, err, domain.ErrInvalidReservationRequest)
			})
		}
	})
}
