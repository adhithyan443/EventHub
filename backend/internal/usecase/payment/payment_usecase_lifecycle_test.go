package payment

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	domainfinance "github.com/adhithyan443/EventHub/backend/internal/domain/finance"
	appLogger "github.com/adhithyan443/EventHub/backend/internal/logger"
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
	ticketRepo   domain.TicketRepository
	userRepo     domain.UserRepository
	venueRepo    domain.VenueRepository
	orgProfRepo  domain.OrganizerProfileRepository
	ttRepo       domain.TicketTypeRepository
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
func (r *stubPayTxRepos) TicketRepository() domain.TicketRepository   { return r.ticketRepo }
func (r *stubPayTxRepos) UserRepository() domain.UserRepository       { return r.userRepo }
func (r *stubPayTxRepos) VenueRepository() domain.VenueRepository     { return r.venueRepo }
func (r *stubPayTxRepos) OrganizerProfileRepository() domain.OrganizerProfileRepository {
	return r.orgProfRepo
}
func (r *stubPayTxRepos) TicketTypeRepository() domain.TicketTypeRepository { return r.ttRepo }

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

	t.Run("first-time pending payment finalization confirms pending booking after event completion without duplicate tickets", func(t *testing.T) {
		afterCompletion := time.Now().In(istLoc)
		yesterdayUTC := time.Date(afterCompletion.Year(), afterCompletion.Month(), afterCompletion.Day()-1, 0, 0, 0, 0, time.UTC)
		orderID := "order_pending_completed_event"
		txID := "pay_pending_completed_event"
		payID := uuid.NewString()
		ttID := uuid.New()

		checkoutObj := &domain.Checkout{
			ID:            checkoutID,
			ReservationID: resID,
			UserID:        userID,
			Subtotal:      decimal.NewFromInt(500),
			TotalAmount:   decimal.NewFromInt(500),
			Status:        domain.CheckoutStatusActive,
			ExpiresAt:     afterCompletion.Add(10 * time.Minute),
		}
		resObj := &domain.SeatReservation{
			ID:        resID,
			UserID:    userID,
			EventID:   eventID,
			Status:    domain.ReservationStatusActive,
			ExpiresAt: afterCompletion.Add(10 * time.Minute),
		}
		bookingObj := &domain.Booking{
			ID:            bookingID,
			BookingNumber: "EVH-PENDING-1",
			UserID:        userID,
			EventID:       eventID,
			ReservationID: &resID,
			Subtotal:      decimal.NewFromInt(500),
			Total:         decimal.NewFromInt(500),
			Status:        domain.BookingStatusPending,
		}
		paymentObj := &domain.Payment{
			ID:              payID,
			BookingID:       bookingID.String(),
			Provider:        domain.PaymentProviderRazorpay,
			ProviderOrderID: &orderID,
			Amount:          decimal.NewFromInt(500),
			Status:          domain.PaymentStatusPending,
		}

		var issuedTickets []domain.Ticket
		var createdInvoice *domain.Invoice
		bookingItems := []domain.BookingItem{
			{
				ID:           uuid.New(),
				BookingID:    bookingID,
				TicketTypeID: &ttID,
				Quantity:     2,
				UnitPrice:    decimal.NewFromInt(250),
			},
		}

		payRepo := &lifecycleFinalizePaymentRepo{payment: paymentObj}
		bookRepo := &lifecycleFinalizeBookingRepo{booking: bookingObj, items: bookingItems}
		invRepo := &lifecycleFinalizeInvoiceRepo{invoicePtr: &createdInvoice}
		ticketRepo := &lifecycleFinalizeTicketRepo{ticketsPtr: &issuedTickets}
		checkoutRepo := &lifecycleFinalizeCheckoutRepo{checkout: checkoutObj}
		resRepo := &lifecycleFinalizeResRepo{res: resObj}

		repos := &stubPayTxRepos{
			checkoutRepo: checkoutRepo,
			resRepo:      resRepo,
			eventRepo: &stubPayEventRepo{event: &domain.Event{
				ID:          eventID,
				OrganizerID: uuid.New(),
				Title:       "Concluded Event",
				EventType:   domain.EventTypeOnline,
				OnlineURL:   "https://example.com/live",
				Status:      domain.EventStatusPublished,
			}},
			scheduleRepo: &stubPayScheduleRepo{
				schedule: &domain.EventSchedule{
					EventDate: yesterdayUTC,
					IsAllDay:  true,
				},
			},
			paymentRepo: payRepo,
			bookingRepo: bookRepo,
			invoiceRepo: invRepo,
			ticketRepo:  ticketRepo,
			userRepo:    &lifecycleFinalizeUserRepo{},
			orgProfRepo: &lifecycleFinalizeOrgProfRepo{},
			ttRepo:      &lifecycleFinalizeTTRepo{},
		}

		txMgr := &stubPayTxManager{repos: repos}
		bkUC := bookingusecase.NewBookingUsecase(txMgr, nil, slog.Default())
		uc, ucErr := NewPaymentUsecase(txMgr, bkUC, &stubFinanceUsecase{}, &stubPayProvider{}, slog.Default())
		require.NoError(t, ucErr)
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return afterCompletion })

		// First-time verification succeeds after event completion.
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
		require.NotNil(t, res.Invoice)
		assert.Len(t, issuedTickets, 2)

		// Second identical verification stays idempotent and does not duplicate tickets.
		resRepeat, err := uc.VerifyPayment(context.Background(), VerifyPaymentRequest{
			UserID:            userID,
			ProviderOrderID:   orderID,
			RazorpayPaymentID: txID,
			RazorpaySignature: "sig_ok",
		})
		require.NoError(t, err)
		require.NotNil(t, resRepeat)
		assert.Equal(t, domain.BookingStatusConfirmed, resRepeat.Booking.Status)
		assert.Len(t, issuedTickets, 2)
	})

	t.Run("CreatePayment logs expected lifecycle rejections once at WARN and never at ERROR", func(t *testing.T) {
		afterCompletion := time.Date(2026, 12, 2, 10, 0, 0, 0, istLoc)
		var records []slog.Record
		capLogger := slog.New(&capturePayLogHandler{records: &records})

		checkoutObj := &domain.Checkout{
			ID:            checkoutID,
			ReservationID: resID,
			UserID:        userID,
			TotalAmount:   decimal.NewFromInt(500),
			Status:        domain.CheckoutStatusActive,
			ExpiresAt:     afterCompletion.Add(10 * time.Minute),
		}
		resObj := &domain.SeatReservation{
			ID:        resID,
			UserID:    userID,
			EventID:   eventID,
			Status:    domain.ReservationStatusActive,
			ExpiresAt: afterCompletion.Add(10 * time.Minute),
		}
		repos := &stubPayTxRepos{
			checkoutRepo: &lifecycleFinalizeCheckoutRepo{checkout: checkoutObj},
			resRepo:      &lifecycleFinalizeResRepo{res: resObj},
			bookingRepo:  &lifecycleNoExistingBookingRepo{},
			eventRepo:    &stubPayEventRepo{event: &domain.Event{ID: eventID, Status: domain.EventStatusPublished}},
			scheduleRepo: &stubPayScheduleRepo{
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			settingRepo: &stubPaySettingRepo{},
		}

		txMgr := &stubPayTxManager{repos: repos}
		bkUC := bookingusecase.NewBookingUsecase(txMgr, nil, capLogger)
		bkUC.SetAppLocation(istLoc)
		bkUC.SetNowFunc(func() time.Time { return afterCompletion })

		uc, ucErr := NewPaymentUsecase(txMgr, bkUC, &stubFinanceUsecase{}, &stubPayProvider{}, capLogger)
		require.NoError(t, ucErr)
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return afterCompletion })

		_, err := uc.CreatePayment(context.Background(), CreatePaymentRequest{
			CheckoutID: checkoutID,
			UserID:     userID,
			Method:     domain.PaymentMethodUPI,
		})
		require.ErrorIs(t, err, domain.ErrInvalidReservationRequest)
		require.ErrorIs(t, err, domain.ErrEventCompleted)

		var warnCount, errorCount int
		for _, rec := range records {
			if rec.Level == slog.LevelWarn {
				warnCount++
			}
			if rec.Level == slog.LevelError {
				errorCount++
			}
		}
		assert.Equal(t, 1, warnCount)
		assert.Equal(t, 0, errorCount)

		// Also verify Phase 1 tx validateCheckout rejection inside CreatePayment logs once at WARN with zero ERROR logs.
		records = nil
		// Simulate booking already created (e.g., created right before conclusion), now event is concluded before payment initiation.
		repos2 := &stubPayTxRepos{
			checkoutRepo: &lifecycleFinalizeCheckoutRepo{checkout: checkoutObj},
			resRepo:      &lifecycleFinalizeResRepo{res: resObj},
			bookingRepo: &lifecycleFinalizeBookingRepo{booking: &domain.Booking{
				ID:            bookingID,
				UserID:        userID,
				EventID:       eventID,
				ReservationID: &resID,
				Total:         decimal.NewFromInt(500),
				Status:        domain.BookingStatusPending,
			}},
			eventRepo: &stubPayEventRepo{event: &domain.Event{ID: eventID, Status: domain.EventStatusPublished}},
			scheduleRepo: &stubPayScheduleRepo{
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			settingRepo: &stubPaySettingRepo{},
		}
		txMgr2 := &stubPayTxManager{repos: repos2}
		bkUC2 := bookingusecase.NewBookingUsecase(txMgr2, nil, capLogger)
		bkUC2.SetAppLocation(istLoc)
		bkUC2.SetNowFunc(func() time.Time { return afterCompletion })
		uc2, ucErr2 := NewPaymentUsecase(txMgr2, bkUC2, &stubFinanceUsecase{}, &stubPayProvider{}, capLogger)
		require.NoError(t, ucErr2)
		uc2.SetAppLocation(istLoc)
		uc2.SetNowFunc(func() time.Time { return afterCompletion })

		_, err2 := uc2.CreatePayment(context.Background(), CreatePaymentRequest{
			CheckoutID: checkoutID,
			UserID:     userID,
			Method:     domain.PaymentMethodUPI,
		})
		require.ErrorIs(t, err2, domain.ErrCheckoutNotPayable)
		require.ErrorIs(t, err2, domain.ErrEventCompleted)

		warnCount, errorCount = 0, 0
		for _, rec := range records {
			if rec.Level == slog.LevelWarn {
				warnCount++
			}
			if rec.Level == slog.LevelError {
				errorCount++
			}
		}
		assert.Equal(t, 1, warnCount)
		assert.Equal(t, 0, errorCount)
	})
}

type capturePayLogHandler struct {
	records *[]slog.Record
}

func (h *capturePayLogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *capturePayLogHandler) Handle(_ context.Context, r slog.Record) error {
	*h.records = append(*h.records, r)
	return nil
}
func (h *capturePayLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *capturePayLogHandler) WithGroup(string) slog.Handler      { return h }

type lifecycleNoExistingBookingRepo struct {
	domain.BookingRepository
}

func (r *lifecycleNoExistingBookingRepo) FindByReservationID(ctx context.Context, reservationID uuid.UUID) (*domain.Booking, error) {
	return nil, domain.ErrBookingNotFound
}

type lifecycleFinalizePaymentRepo struct {
	domain.PaymentRepository
	payment *domain.Payment
}

func (r *lifecycleFinalizePaymentRepo) FindByProviderOrderID(ctx context.Context, orderID string) (*domain.Payment, error) {
	cp := *r.payment
	return &cp, nil
}
func (r *lifecycleFinalizePaymentRepo) FindByProviderOrderIDForUpdate(ctx context.Context, orderID string) (*domain.Payment, error) {
	cp := *r.payment
	return &cp, nil
}
func (r *lifecycleFinalizePaymentRepo) MarkSuccessful(ctx context.Context, id, transactionID string, paidAt time.Time) error {
	r.payment.Status = domain.PaymentStatusSuccess
	r.payment.TransactionID = &transactionID
	r.payment.PaidAt = &paidAt
	return nil
}

type lifecycleFinalizeBookingRepo struct {
	domain.BookingRepository
	booking *domain.Booking
	items   []domain.BookingItem
}

func (r *lifecycleFinalizeBookingRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Booking, error) {
	cp := *r.booking
	return &cp, nil
}
func (r *lifecycleFinalizeBookingRepo) FindByReservationID(ctx context.Context, reservationID uuid.UUID) (*domain.Booking, error) {
	cp := *r.booking
	return &cp, nil
}
func (r *lifecycleFinalizeBookingRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Booking, error) {
	cp := *r.booking
	return &cp, nil
}
func (r *lifecycleFinalizeBookingRepo) ConfirmPending(ctx context.Context, bookingID uuid.UUID) error {
	r.booking.Status = domain.BookingStatusConfirmed
	return nil
}
func (r *lifecycleFinalizeBookingRepo) FindItemsByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.BookingItem, error) {
	return r.items, nil
}

type lifecycleFinalizeInvoiceRepo struct {
	domain.InvoiceRepository
	invoicePtr **domain.Invoice
}

func (r *lifecycleFinalizeInvoiceRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) (*domain.Invoice, error) {
	if *r.invoicePtr != nil {
		return *r.invoicePtr, nil
	}
	return nil, domain.ErrInvoiceNotFound
}
func (r *lifecycleFinalizeInvoiceRepo) NextReceiptNumber(ctx context.Context, issuedAt time.Time) (string, error) {
	return "EH-RCPT-TEST-001", nil
}
func (r *lifecycleFinalizeInvoiceRepo) Create(ctx context.Context, invoice *domain.Invoice, items []domain.InvoiceItem) error {
	*r.invoicePtr = invoice
	return nil
}

type lifecycleFinalizeTicketRepo struct {
	domain.TicketRepository
	ticketsPtr *[]domain.Ticket
}

func (r *lifecycleFinalizeTicketRepo) CreateMany(ctx context.Context, tickets []domain.Ticket) error {
	*r.ticketsPtr = append(*r.ticketsPtr, tickets...)
	return nil
}

type lifecycleFinalizeCheckoutRepo struct {
	domain.CheckoutRepository
	checkout *domain.Checkout
}

func (r *lifecycleFinalizeCheckoutRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Checkout, error) {
	return r.checkout, nil
}
func (r *lifecycleFinalizeCheckoutRepo) FindByReservationID(ctx context.Context, reservationID uuid.UUID) (*domain.Checkout, error) {
	return r.checkout, nil
}
func (r *lifecycleFinalizeCheckoutRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	r.checkout.Status = status
	return nil
}

type lifecycleFinalizeResRepo struct {
	domain.SeatReservationRepository
	res *domain.SeatReservation
}

func (r *lifecycleFinalizeResRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.SeatReservation, error) {
	return r.res, nil
}
func (r *lifecycleFinalizeResRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.SeatReservation, error) {
	return r.res, nil
}
func (r *lifecycleFinalizeResRepo) CompleteIfActive(ctx context.Context, reservationID uuid.UUID) (bool, error) {
	if r.res.Status != domain.ReservationStatusActive {
		return false, nil
	}
	r.res.Status = domain.ReservationStatusCompleted
	return true, nil
}
func (r *lifecycleFinalizeResRepo) FindItemsByReservationID(ctx context.Context, reservationID uuid.UUID) ([]domain.SeatReservationItem, error) {
	return []domain.SeatReservationItem{{ID: uuid.New(), Quantity: 2}}, nil
}

type lifecycleFinalizeUserRepo struct {
	domain.UserRepository
}

func (r *lifecycleFinalizeUserRepo) FindByID(id uuid.UUID) (*domain.User, error) {
	return &domain.User{ID: id, FullName: "Test User", Email: "user@example.com"}, nil
}

type lifecycleFinalizeOrgProfRepo struct {
	domain.OrganizerProfileRepository
}

func (r *lifecycleFinalizeOrgProfRepo) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerProfile, error) {
	return &domain.OrganizerProfile{OrganizerID: organizerID, BusinessName: "Test Organizer"}, nil
}

type lifecycleFinalizeTTRepo struct {
	domain.TicketTypeRepository
}

func (r *lifecycleFinalizeTTRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.TicketType, error) {
	return &domain.TicketType{ID: id, Name: "General"}, nil
}

func TestPaymentUsecase_DeterministicTimestampsAndRequestIDLogging(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	fixedUTC := time.Date(2025, 6, 15, 9, 45, 12, 0, time.UTC)
	expectedNow := fixedUTC.In(istLoc)
	eventDayUTC := time.Date(2025, 6, 20, 0, 0, 0, 0, time.UTC)

	userID := uuid.New()
	eventID := uuid.New()
	checkoutID := uuid.New()
	resID := uuid.New()
	bookingID := uuid.New()
	ttID := uuid.New()
	payID := uuid.New().String()
	orderID := "order_fixed_clock_1"
	txID := "pay_fixed_clock_1"

	checkoutObj := &domain.Checkout{
		ID:            checkoutID,
		ReservationID: resID,
		UserID:        userID,
		Subtotal:      decimal.NewFromInt(500),
		TotalAmount:   decimal.NewFromInt(500),
		Status:        domain.CheckoutStatusActive,
		ExpiresAt:     expectedNow.Add(10 * time.Minute),
	}
	resObj := &domain.SeatReservation{
		ID:        resID,
		UserID:    userID,
		EventID:   eventID,
		Status:    domain.ReservationStatusActive,
		ExpiresAt: expectedNow.Add(10 * time.Minute),
	}
	bookingObj := &domain.Booking{
		ID:            bookingID,
		BookingNumber: "EVH-TIME-1",
		UserID:        userID,
		EventID:       eventID,
		ReservationID: &resID,
		Subtotal:      decimal.NewFromInt(500),
		Total:         decimal.NewFromInt(500),
		Status:        domain.BookingStatusPending,
	}
	paymentObj := &domain.Payment{
		ID:              payID,
		BookingID:       bookingID.String(),
		Provider:        domain.PaymentProviderRazorpay,
		ProviderOrderID: &orderID,
		Amount:          decimal.NewFromInt(500),
		Status:          domain.PaymentStatusPending,
	}

	var issuedTickets []domain.Ticket
	var createdInvoice *domain.Invoice
	bookingItems := []domain.BookingItem{
		{
			ID:           uuid.New(),
			BookingID:    bookingID,
			TicketTypeID: &ttID,
			Quantity:     1,
			UnitPrice:    decimal.NewFromInt(500),
		},
	}

	repos := &stubPayTxRepos{
		checkoutRepo: &lifecycleFinalizeCheckoutRepo{checkout: checkoutObj},
		resRepo:      &lifecycleFinalizeResRepo{res: resObj},
		eventRepo: &stubPayEventRepo{event: &domain.Event{
			ID:          eventID,
			OrganizerID: uuid.New(),
			Title:       "Deterministic Event",
			EventType:   domain.EventTypeOnline,
			OnlineURL:   "https://example.com/stream",
			Status:      domain.EventStatusPublished,
		}},
		scheduleRepo: &stubPayScheduleRepo{
			schedule: &domain.EventSchedule{
				EventDate: eventDayUTC,
				IsAllDay:  true,
			},
		},
		paymentRepo: &lifecycleFinalizePaymentRepo{payment: paymentObj},
		bookingRepo: &lifecycleFinalizeBookingRepo{booking: bookingObj, items: bookingItems},
		invoiceRepo: &lifecycleFinalizeInvoiceRepo{invoicePtr: &createdInvoice},
		ticketRepo:  &lifecycleFinalizeTicketRepo{ticketsPtr: &issuedTickets},
		userRepo:    &lifecycleFinalizeUserRepo{},
		orgProfRepo: &lifecycleFinalizeOrgProfRepo{},
		ttRepo:      &lifecycleFinalizeTTRepo{},
	}

	var logBuf bytes.Buffer
	jsonLogger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	txMgr := &stubPayTxManager{repos: repos}
	bkUC := bookingusecase.NewBookingUsecase(txMgr, nil, jsonLogger)
	bkUC.SetAppLocation(istLoc)
	bkUC.SetNowFunc(func() time.Time { return fixedUTC })

	uc, err := NewPaymentUsecase(txMgr, bkUC, &stubFinanceUsecase{}, &stubPayProvider{}, jsonLogger)
	require.NoError(t, err)
	uc.SetAppLocation(istLoc)
	uc.SetNowFunc(func() time.Time { return fixedUTC })

	reqCtx := appLogger.WithRequestID(context.Background(), "req-pay-trace-42")
	res, err := uc.VerifyPayment(reqCtx, VerifyPaymentRequest{
		UserID:            userID,
		ProviderOrderID:   orderID,
		RazorpayPaymentID: txID,
		RazorpaySignature: "sig_secret_do_not_log",
	})
	require.NoError(t, err)
	require.NotNil(t, res)
	require.NotNil(t, res.Payment.PaidAt)
	require.NotNil(t, res.Invoice)

	assert.True(t, res.Payment.PaidAt.Equal(expectedNow), "expected PaidAt %v, got %v", expectedNow, *res.Payment.PaidAt)
	assert.True(t, res.Invoice.CreatedAt.Equal(expectedNow), "expected Invoice.CreatedAt %v, got %v", expectedNow, res.Invoice.CreatedAt)

	logged := logBuf.String()
	assert.Contains(t, logged, `"request_id":"req-pay-trace-42"`)
	assert.Contains(t, logged, `"msg":"payment verified and booking confirmed"`)
	assert.NotContains(t, logged, "sig_secret_do_not_log")
}
