package payment

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	domainfinance "github.com/adhithyan443/EventHub/backend/internal/domain/finance"
	bookingusecase "github.com/adhithyan443/EventHub/backend/internal/usecase/booking"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubPayTxManager struct {
	repos domain.TransactionRepositories
}

func (m *stubPayTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.repos)
}

type stubPayTxRepos struct {
	domain.TransactionRepositories
	checkoutRepo domain.CheckoutRepository
	resRepo      domain.SeatReservationRepository
	eventRepo    domain.EventRepository
	scheduleRepo domain.EventScheduleRepository
	settingRepo  domain.EventSettingRepository
	paymentRepo  domain.PaymentRepository
	bookingRepo  domain.BookingRepository
	invoiceRepo  domain.InvoiceRepository
}

func (r *stubPayTxRepos) CheckoutRepository() domain.CheckoutRepository { return r.checkoutRepo }
func (r *stubPayTxRepos) SeatReservationRepository() domain.SeatReservationRepository {
	return r.resRepo
}
func (r *stubPayTxRepos) EventRepository() domain.EventRepository { return r.eventRepo }
func (r *stubPayTxRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return r.scheduleRepo
}
func (r *stubPayTxRepos) EventSettingRepository() domain.EventSettingRepository {
	return r.settingRepo
}
func (r *stubPayTxRepos) PaymentRepository() domain.PaymentRepository { return r.paymentRepo }
func (r *stubPayTxRepos) BookingRepository() domain.BookingRepository { return r.bookingRepo }
func (r *stubPayTxRepos) InvoiceRepository() domain.InvoiceRepository { return r.invoiceRepo }

type stubPayCheckoutRepo struct {
	domain.CheckoutRepository
	checkout *domain.Checkout
}

func (s *stubPayCheckoutRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Checkout, error) {
	return s.checkout, nil
}

type stubPayResRepo struct {
	domain.SeatReservationRepository
	res *domain.SeatReservation
}

func (s *stubPayResRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.SeatReservation, error) {
	return s.res, nil
}

type stubPayEventRepo struct {
	domain.EventRepository
	event *domain.Event
}

func (s *stubPayEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) { return s.event, nil }

type stubPayScheduleRepo struct {
	domain.EventScheduleRepository
	schedule *domain.EventSchedule
	err      error
}

func (s *stubPayScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return s.schedule, s.err
}

type stubPaySettingRepo struct {
	domain.EventSettingRepository
}

func (s *stubPaySettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	return nil, domain.ErrEventNotFound
}

type stubPayPaymentRepo struct {
	domain.PaymentRepository
	payment *domain.Payment
}

func (s *stubPayPaymentRepo) FindByProviderOrderID(ctx context.Context, orderID string) (*domain.Payment, error) {
	return s.payment, nil
}
func (s *stubPayPaymentRepo) FindByProviderOrderIDForUpdate(ctx context.Context, orderID string) (*domain.Payment, error) {
	return s.payment, nil
}

type stubPayBookingRepo struct {
	domain.BookingRepository
	booking *domain.Booking
}

func (s *stubPayBookingRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Booking, error) {
	return s.booking, nil
}

type stubPayInvoiceRepo struct {
	domain.InvoiceRepository
	inv *domain.Invoice
}

func (s *stubPayInvoiceRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) (*domain.Invoice, error) {
	return s.inv, nil
}

type stubPayProvider struct {
	PaymentProvider
}

func (s *stubPayProvider) Initiate(ctx context.Context, amount decimal.Decimal, currency, key string) (string, error) {
	return "order_123", nil
}
func (s *stubPayProvider) Verify(ctx context.Context, orderID, paymentID, sig string, amt decimal.Decimal, cur string) (bool, error) {
	return true, nil
}
func (s *stubPayProvider) VerifyWebhookSignature(body []byte, sig string) bool { return true }

type stubFinanceUsecase struct {
	domain.FinanceUsecase
}

func (s *stubFinanceUsecase) RecordPaymentCaptureWithinTx(ctx context.Context, tx domain.TransactionRepositories, input domain.RecordPaymentCaptureInput) (*domainfinance.JournalTransaction, error) {
	return &domainfinance.JournalTransaction{}, nil
}

func TestPaymentUsecase_ValidateCheckoutAndPostCompletionReconciliation(t *testing.T) {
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
	bookingID := uuid.New()

	t.Run("validateCheckout blocks COMPLETED, DRAFT, CANCELLED, and missing/invalid schedules before payment initiation", func(t *testing.T) {
		now := time.Date(2026, 12, 1, 18, 5, 0, 0, istLoc)

		for _, tc := range []struct {
			name     string
			status   string
			sched    *domain.EventSchedule
			schedErr error
			expectOK bool
		}{
			{
				name:   "ONGOING allowed",
				status: domain.EventStatusPublished,
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("16:00:00"),
					EndTime:   mustClock("20:00:00"),
				},
				expectOK: true,
			},
			{
				name:   "COMPLETED blocked",
				status: domain.EventStatusPublished,
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("10:00:00"),
					EndTime:   mustClock("18:00:00"),
				},
			},
			{
				name:   "DRAFT blocked",
				status: domain.EventStatusDraft,
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			{
				name:   "CANCELLED blocked",
				status: domain.EventStatusCancelled,
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			{
				name:     "missing schedule blocked",
				status:   domain.EventStatusPublished,
				schedErr: domain.ErrEventNotFound,
			},
			{
				name:   "invalid schedule blocked",
				status: domain.EventStatusPublished,
				sched: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("20:00:00"),
					EndTime:   mustClock("02:00:00"),
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				repos := &stubPayTxRepos{
					checkoutRepo: &stubPayCheckoutRepo{
						checkout: &domain.Checkout{
							ID:            checkoutID,
							ReservationID: resID,
							UserID:        userID,
							Status:        domain.CheckoutStatusActive,
							ExpiresAt:     now.Add(10 * time.Minute),
						},
					},
					resRepo: &stubPayResRepo{
						res: &domain.SeatReservation{
							ID:        resID,
							UserID:    userID,
							EventID:   eventID,
							Status:    domain.ReservationStatusActive,
							ExpiresAt: now.Add(10 * time.Minute),
						},
					},
					eventRepo:    &stubPayEventRepo{event: &domain.Event{ID: eventID, Status: tc.status}},
					scheduleRepo: &stubPayScheduleRepo{schedule: tc.sched, err: tc.schedErr},
					settingRepo:  &stubPaySettingRepo{},
				}
				txMgr := &stubPayTxManager{repos: repos}
				bkUC := bookingusecase.NewBookingUsecase(txMgr, nil, slog.Default())
				uc, ucErr := NewPaymentUsecase(txMgr, bkUC, &stubFinanceUsecase{}, &stubPayProvider{}, slog.Default())
				require.NoError(t, ucErr)
				uc.SetAppLocation(istLoc)
				uc.SetNowFunc(func() time.Time { return now })

				co, res, err := uc.validateCheckout(context.Background(), repos, checkoutID, userID)
				if tc.expectOK {
					require.NoError(t, err)
					require.NotNil(t, co)
					require.NotNil(t, res)
				} else {
					require.ErrorIs(t, err, domain.ErrCheckoutNotPayable)
				}
			})
		}
	})

	t.Run("already captured payment safely reconciles after event concludes", func(t *testing.T) {
		afterCompletion := time.Date(2026, 12, 2, 10, 0, 0, 0, istLoc)
		txID := "pay_rzp_captured_1"
		orderID := "order_rzp_1"
		inv := &domain.Invoice{ID: uuid.New(), BookingID: bookingID}

		repos := &stubPayTxRepos{
			paymentRepo: &stubPayPaymentRepo{
				payment: &domain.Payment{
					ID:              uuid.NewString(),
					BookingID:       bookingID.String(),
					Provider:        domain.PaymentProviderRazorpay,
					ProviderOrderID: &orderID,
					TransactionID:   &txID,
					Amount:          decimal.NewFromInt(500),
					Status:          domain.PaymentStatusSuccess,
				},
			},
			bookingRepo: &stubPayBookingRepo{
				booking: &domain.Booking{
					ID:      bookingID,
					UserID:  userID,
					EventID: eventID,
					Status:  domain.BookingStatusConfirmed,
					Total:   decimal.NewFromInt(500),
				},
			},
			eventRepo: &stubPayEventRepo{event: &domain.Event{ID: eventID, Status: domain.EventStatusPublished}},
			scheduleRepo: &stubPayScheduleRepo{
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			invoiceRepo: &stubPayInvoiceRepo{inv: inv},
		}

		txMgr := &stubPayTxManager{repos: repos}
		bkUC := bookingusecase.NewBookingUsecase(txMgr, nil, slog.Default())
		uc, ucErr := NewPaymentUsecase(txMgr, bkUC, &stubFinanceUsecase{}, &stubPayProvider{}, slog.Default())
		require.NoError(t, ucErr)
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return afterCompletion })

		res, err := uc.VerifyPayment(context.Background(), VerifyPaymentRequest{
			UserID:            userID,
			ProviderOrderID:   orderID,
			RazorpayPaymentID: txID,
			RazorpaySignature: "sig_ok",
		})
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.Equal(t, domain.BookingStatusConfirmed, res.Booking.Status)
		assert.Equal(t, domain.PaymentStatusSuccess, res.Payment.Status)
		assert.Equal(t, inv.ID, res.Invoice.ID)
	})
}
