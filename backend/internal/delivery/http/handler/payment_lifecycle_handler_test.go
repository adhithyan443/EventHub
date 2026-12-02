package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/delivery/http/middleware"
	"github.com/adhithyan443/EventHub/backend/internal/domain"
	domainfinance "github.com/adhithyan443/EventHub/backend/internal/domain/finance"
	appLogger "github.com/adhithyan443/EventHub/backend/internal/logger"
	bookingUC "github.com/adhithyan443/EventHub/backend/internal/usecase/booking"
	checkoutUC "github.com/adhithyan443/EventHub/backend/internal/usecase/checkout"
	paymentUC "github.com/adhithyan443/EventHub/backend/internal/usecase/payment"
	reservationUC "github.com/adhithyan443/EventHub/backend/internal/usecase/reservation"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubOrderTxManager struct {
	repos domain.TransactionRepositories
}

func (m *stubOrderTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.repos)
}

type stubOrderTxRepos struct {
	domain.TransactionRepositories
	eventRepo    domain.EventRepository
	scheduleRepo domain.EventScheduleRepository
	settingRepo  domain.EventSettingRepository
	resRepo      domain.SeatReservationRepository
	checkoutRepo domain.CheckoutRepository
	bookingRepo  domain.BookingRepository
}

func (r *stubOrderTxRepos) EventRepository() domain.EventRepository { return r.eventRepo }
func (r *stubOrderTxRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return r.scheduleRepo
}
func (r *stubOrderTxRepos) EventSettingRepository() domain.EventSettingRepository {
	return r.settingRepo
}
func (r *stubOrderTxRepos) SeatReservationRepository() domain.SeatReservationRepository {
	return r.resRepo
}
func (r *stubOrderTxRepos) CheckoutRepository() domain.CheckoutRepository { return r.checkoutRepo }
func (r *stubOrderTxRepos) BookingRepository() domain.BookingRepository   { return r.bookingRepo }

type stubHandlerEventRepo struct {
	domain.EventRepository
	event *domain.Event
	err   error
}

func (r *stubHandlerEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	return r.event, r.err
}
func (r *stubHandlerEventRepo) FindByIDForUpdate(id uuid.UUID) (*domain.Event, error) {
	return r.event, r.err
}

type stubHandlerScheduleRepo struct {
	domain.EventScheduleRepository
	schedule *domain.EventSchedule
	err      error
}

func (r *stubHandlerScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return r.schedule, r.err
}

type stubHandlerSettingRepo struct {
	domain.EventSettingRepository
	setting *domain.EventSetting
	err     error
}

func (r *stubHandlerSettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	return r.setting, r.err
}

type stubHandlerResRepo struct {
	domain.SeatReservationRepository
	res *domain.SeatReservation
}

func (r *stubHandlerResRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.SeatReservation, error) {
	return r.res, nil
}
func (r *stubHandlerResRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.SeatReservation, error) {
	return r.res, nil
}

type stubHandlerCheckoutRepo struct {
	domain.CheckoutRepository
	checkout *domain.Checkout
}

func (r *stubHandlerCheckoutRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Checkout, error) {
	return r.checkout, nil
}

type stubHandlerBookingRepo struct {
	domain.BookingRepository
}

func (r *stubHandlerBookingRepo) FindByReservationID(ctx context.Context, reservationID uuid.UUID) (*domain.Booking, error) {
	return nil, domain.ErrBookingNotFound
}

type stubHandlerProvider struct {
	paymentUC.PaymentProvider
}

type stubHandlerFinanceUsecase struct {
	domain.FinanceUsecase
}

func (s *stubHandlerFinanceUsecase) RecordPaymentCaptureWithinTx(ctx context.Context, tx domain.TransactionRepositories, input domain.RecordPaymentCaptureInput) (*domainfinance.JournalTransaction, error) {
	return &domainfinance.JournalTransaction{}, nil
}

func executeHandlerJSON(t *testing.T, handlerFn gin.HandlerFunc, userID uuid.UUID, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler(slog.Default()))
	r.POST(path, func(c *gin.Context) {
		c.Set("user_id", userID)
		handlerFn(c)
	})

	bodyBytes, err := json.Marshal(payload)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestPaymentHandler_CreatePayment_LifecycleAndNotFoundMappings(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	nowIST := time.Date(2026, 12, 2, 12, 0, 0, 0, istLoc)

	userID := uuid.New()
	eventID := uuid.New()
	resID := uuid.New()
	checkoutID := uuid.New()

	makePaymentHandler := func(evRepo domain.EventRepository, schedRepo domain.EventScheduleRepository, settingRepo domain.EventSettingRepository) *PaymentHandler {
		repos := &stubOrderTxRepos{
			eventRepo:    evRepo,
			scheduleRepo: schedRepo,
			settingRepo:  settingRepo,
			checkoutRepo: &stubHandlerCheckoutRepo{
				checkout: &domain.Checkout{
					ID:            checkoutID,
					ReservationID: resID,
					UserID:        userID,
					TotalAmount:   decimal.NewFromInt(500),
					Status:        domain.CheckoutStatusActive,
					ExpiresAt:     nowIST.Add(10 * time.Minute),
				},
			},
			resRepo: &stubHandlerResRepo{
				res: &domain.SeatReservation{
					ID:        resID,
					UserID:    userID,
					EventID:   eventID,
					Status:    domain.ReservationStatusActive,
					ExpiresAt: nowIST.Add(10 * time.Minute),
				},
			},
			bookingRepo: &stubHandlerBookingRepo{},
		}
		txMgr := &stubOrderTxManager{repos: repos}
		bkUC := bookingUC.NewBookingUsecase(txMgr, nil, slog.Default())
		bkUC.SetAppLocation(istLoc)
		bkUC.SetNowFunc(func() time.Time { return nowIST })

		payUC, ucErr := paymentUC.NewPaymentUsecase(txMgr, bkUC, &stubHandlerFinanceUsecase{}, &stubHandlerProvider{}, slog.Default())
		require.NoError(t, ucErr)
		payUC.SetAppLocation(istLoc)
		payUC.SetNowFunc(func() time.Time { return nowIST })

		return NewPaymentHandler(payUC, "rzp_test_key", slog.Default())
	}

	t.Run("missing event returns HTTP 404 NOT_FOUND", func(t *testing.T) {
		h := makePaymentHandler(
			&stubHandlerEventRepo{err: domain.ErrEventNotFound},
			&stubHandlerScheduleRepo{},
			&stubHandlerSettingRepo{err: domain.ErrEventNotFound},
		)

		w := executeHandlerJSON(t, h.CreatePayment, userID, "/payments", map[string]any{
			"checkoutId": checkoutID.String(),
			"method":     "UPI",
		})

		assert.Equal(t, http.StatusNotFound, w.Code)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "NOT_FOUND", resp["code"])
	})

	t.Run("DRAFT or CANCELLED event returns HTTP 403", func(t *testing.T) {
		for _, status := range []string{domain.EventStatusDraft, domain.EventStatusCancelled} {
			h := makePaymentHandler(
				&stubHandlerEventRepo{event: &domain.Event{ID: eventID, Status: status}},
				&stubHandlerScheduleRepo{},
				&stubHandlerSettingRepo{err: domain.ErrEventNotFound},
			)
			w := executeHandlerJSON(t, h.CreatePayment, userID, "/payments", map[string]any{
				"checkoutId": checkoutID.String(),
				"method":     "UPI",
			})
			assert.Equal(t, http.StatusForbidden, w.Code)
		}
	})

	t.Run("completed, invalid-schedule, sales-not-started, and sales-closed return 400 with meaningful messages", func(t *testing.T) {
		futureDay := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
		pastDay := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		futureSalesStart := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
		pastSalesEnd := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

		cases := []struct {
			name        string
			sched       *domain.EventSchedule
			schedErr    error
			setting     *domain.EventSetting
			settingErr  error
			expectInMsg string
		}{
			{
				name:        "completed event",
				sched:       &domain.EventSchedule{EventDate: pastDay, IsAllDay: true},
				settingErr:  domain.ErrEventNotFound,
				expectInMsg: "already completed",
			},
			{
				name:        "missing schedule",
				schedErr:    domain.ErrEventNotFound,
				settingErr:  domain.ErrEventNotFound,
				expectInMsg: "schedule is unavailable",
			},
			{
				name:        "sales not started",
				sched:       &domain.EventSchedule{EventDate: futureDay, IsAllDay: true},
				setting:     &domain.EventSetting{SalesStartDate: &futureSalesStart},
				expectInMsg: "sales for this event have not started",
			},
			{
				name:        "sales closed",
				sched:       &domain.EventSchedule{EventDate: futureDay, IsAllDay: true},
				setting:     &domain.EventSetting{SalesEndDate: &pastSalesEnd},
				expectInMsg: "sales for this event have closed",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h := makePaymentHandler(
					&stubHandlerEventRepo{event: &domain.Event{ID: eventID, Status: domain.EventStatusPublished}},
					&stubHandlerScheduleRepo{schedule: tc.sched, err: tc.schedErr},
					&stubHandlerSettingRepo{setting: tc.setting, err: tc.settingErr},
				)
				w := executeHandlerJSON(t, h.CreatePayment, userID, "/payments", map[string]any{
					"checkoutId": checkoutID.String(),
					"method":     "UPI",
				})
				assert.Equal(t, http.StatusBadRequest, w.Code)
				var resp map[string]any
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
				assert.Contains(t, resp["message"], tc.expectInMsg)
			})
		}
	})
}

func TestCheckoutAndReservationHandlers_LifecycleMessages(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	nowIST := time.Date(2026, 12, 2, 12, 0, 0, 0, istLoc)

	userID := uuid.New()
	eventID := uuid.New()
	resID := uuid.New()

	futureDay := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	pastDay := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	pastSalesEnd := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	t.Run("CheckoutHandler exposes meaningful 400 lifecycle messages", func(t *testing.T) {
		repos := &stubOrderTxRepos{
			eventRepo:    &stubHandlerEventRepo{event: &domain.Event{ID: eventID, Status: domain.EventStatusPublished}},
			scheduleRepo: &stubHandlerScheduleRepo{schedule: &domain.EventSchedule{EventDate: pastDay, IsAllDay: true}},
			settingRepo:  &stubHandlerSettingRepo{err: domain.ErrEventNotFound},
			resRepo: &stubHandlerResRepo{
				res: &domain.SeatReservation{
					ID:        resID,
					UserID:    userID,
					EventID:   eventID,
					Status:    domain.ReservationStatusActive,
					ExpiresAt: nowIST.Add(10 * time.Minute),
				},
			},
		}
		uc := checkoutUC.NewCheckoutUsecase(&stubOrderTxManager{repos: repos}, slog.Default())
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return nowIST })
		h := NewCheckoutHandler(uc, slog.Default())

		w := executeHandlerJSON(t, h.CreateCheckout, userID, "/checkouts", map[string]any{
			"reservationId": resID.String(),
		})
		assert.Equal(t, http.StatusBadRequest, w.Code)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Contains(t, resp["message"], "already completed")
	})

	t.Run("ReservationHandler exposes meaningful 400 sales-closed message", func(t *testing.T) {
		repos := &stubOrderTxRepos{
			eventRepo:    &stubHandlerEventRepo{event: &domain.Event{ID: eventID, EventType: domain.EventTypeOnline, Status: domain.EventStatusPublished}},
			scheduleRepo: &stubHandlerScheduleRepo{schedule: &domain.EventSchedule{EventDate: futureDay, IsAllDay: true}},
			settingRepo: &stubHandlerSettingRepo{
				setting: &domain.EventSetting{
					BookingLimitPerUser: 5,
					SalesEndDate:        &pastSalesEnd,
				},
			},
		}
		uc := reservationUC.NewReservationUsecase(&stubOrderTxManager{repos: repos}, slog.Default())
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return nowIST })
		h := NewReservationHandler(uc, slog.Default())

		rec := executeHandlerJSON(t, h.CreateReservation, userID, "/reservations", map[string]any{
			"event_id": eventID.String(),
			"tickets":  []map[string]any{{"ticket_type_id": uuid.New().String(), "quantity": 1}},
		})

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		assert.Contains(t, resp["message"], "sales for this event have closed")
	})
}

func TestPaymentHandler_RequestIDPropagation(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	nowIST := time.Date(2026, 12, 2, 12, 0, 0, 0, istLoc)
	pastDay := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	userID := uuid.New()
	eventID := uuid.New()
	resID := uuid.New()
	checkoutID := uuid.New()

	var logBuf bytes.Buffer
	jsonLog := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	repos := &stubOrderTxRepos{
		eventRepo:    &stubHandlerEventRepo{event: &domain.Event{ID: eventID, Status: domain.EventStatusPublished}},
		scheduleRepo: &stubHandlerScheduleRepo{schedule: &domain.EventSchedule{EventDate: pastDay, IsAllDay: true}},
		settingRepo:  &stubHandlerSettingRepo{err: domain.ErrEventNotFound},
		checkoutRepo: &stubHandlerCheckoutRepo{
			checkout: &domain.Checkout{
				ID:            checkoutID,
				ReservationID: resID,
				UserID:        userID,
				TotalAmount:   decimal.NewFromInt(500),
				Status:        domain.CheckoutStatusActive,
				ExpiresAt:     nowIST.Add(10 * time.Minute),
			},
		},
		resRepo: &stubHandlerResRepo{
			res: &domain.SeatReservation{
				ID:        resID,
				UserID:    userID,
				EventID:   eventID,
				Status:    domain.ReservationStatusActive,
				ExpiresAt: nowIST.Add(10 * time.Minute),
			},
		},
		bookingRepo: &stubHandlerBookingRepo{},
	}

	txMgr := &stubOrderTxManager{repos: repos}
	bkUC := bookingUC.NewBookingUsecase(txMgr, nil, jsonLog)
	bkUC.SetAppLocation(istLoc)
	bkUC.SetNowFunc(func() time.Time { return nowIST })

	payUC, ucErr := paymentUC.NewPaymentUsecase(txMgr, bkUC, &stubHandlerFinanceUsecase{}, &stubHandlerProvider{}, jsonLog)
	require.NoError(t, ucErr)
	payUC.SetAppLocation(istLoc)
	payUC.SetNowFunc(func() time.Time { return nowIST })

	h := NewPaymentHandler(payUC, "rzp_test_key", jsonLog)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.RequestID(), middleware.ErrorHandler(jsonLog))

	var seenReqCtxID string
	r.POST("/payments", func(c *gin.Context) {
		seenReqCtxID = appLogger.RequestIDFromContext(c.Request.Context())
		c.Set("user_id", userID)
		h.CreatePayment(c)
	})

	bodyBytes, err := json.Marshal(map[string]any{
		"checkoutId": checkoutID.String(),
		"method":     "UPI",
	})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/payments", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	headerReqID := rec.Header().Get("X-Request-ID")
	require.NotEmpty(t, headerReqID)
	assert.Equal(t, headerReqID, seenReqCtxID)

	logged := logBuf.String()
	assert.Contains(t, logged, `"request_id":"`+headerReqID+`"`)
	assert.Contains(t, logged, `"msg":"creating payment"`)
}
