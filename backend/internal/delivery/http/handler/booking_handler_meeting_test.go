package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/booking"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubMeetingHandlerTxManager struct {
	repos domain.TransactionRepositories
}

func (m *stubMeetingHandlerTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.repos)
}

type stubMeetingHandlerTxRepos struct {
	domain.TransactionRepositories
	bookingRepo domain.BookingRepository
	eventRepo   domain.EventRepository
	ticketRepo  domain.TicketRepository
	paymentRepo domain.PaymentRepository
	refundRepo  domain.RefundRepository
}

func (r *stubMeetingHandlerTxRepos) BookingRepository() domain.BookingRepository { return r.bookingRepo }
func (r *stubMeetingHandlerTxRepos) EventRepository() domain.EventRepository     { return r.eventRepo }
func (r *stubMeetingHandlerTxRepos) TicketRepository() domain.TicketRepository   { return r.ticketRepo }
func (r *stubMeetingHandlerTxRepos) PaymentRepository() domain.PaymentRepository { return r.paymentRepo }
func (r *stubMeetingHandlerTxRepos) RefundRepository() domain.RefundRepository   { return r.refundRepo }

type stubBkMtgBookingRepo struct {
	domain.BookingRepository
	booking *domain.Booking
}

func (r *stubBkMtgBookingRepo) FindWithItemsByID(ctx context.Context, id uuid.UUID) (*domain.Booking, []domain.BookingItem, error) {
	if r.booking == nil || r.booking.ID != id {
		return nil, nil, domain.ErrBookingNotFound
	}
	return r.booking, []domain.BookingItem{}, nil
}

type stubBkMtgEventRepo struct {
	domain.EventRepository
	event *domain.Event
}

func (r *stubBkMtgEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	if r.event == nil || r.event.ID != id {
		return nil, domain.ErrEventNotFound
	}
	return r.event, nil
}

type stubBkMtgTicketRepo struct {
	domain.TicketRepository
	tickets []domain.Ticket
}

func (r *stubBkMtgTicketRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Ticket, error) {
	return r.tickets, nil
}

type stubBkMtgPaymentRepo struct {
	domain.PaymentRepository
	payments []domain.Payment
}

func (r *stubBkMtgPaymentRepo) FindByBookingID(ctx context.Context, bookingID string) ([]domain.Payment, error) {
	return r.payments, nil
}

type stubBkMtgRefundRepo struct {
	domain.RefundRepository
	refunds []domain.Refund
}

func (r *stubBkMtgRefundRepo) FindByPaymentID(ctx context.Context, paymentID uuid.UUID) ([]domain.Refund, error) {
	return r.refunds, nil
}

func (r *stubBkMtgRefundRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Refund, error) {
	return r.refunds, nil
}

func setupCustomerBookingTestRouter(h *BookingHandler, authedUser *uuid.UUID) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	grp := r.Group("/api/v1/bookings")
	if authedUser != nil {
		grp.Use(func(c *gin.Context) {
			c.Set("user_id", *authedUser)
			c.Next()
		})
	}
	grp.GET("/:id", h.GetBookingByID)
	grp.GET("/:id/meeting-link", h.GetBookingMeetingAccess)
	return r
}

func TestBookingHandler_HybridMeetingAccessHTTP(t *testing.T) {
	ownerID := uuid.New()
	otherID := uuid.New()
	bookingID := uuid.New()
	eventID := uuid.New()
	paymentID := uuid.New()
	meetingURL := "https://meet.eventhub.example/hybrid-stage"

	bk := &domain.Booking{
		ID:            bookingID,
		BookingNumber: "BK-HTTP-01",
		UserID:        ownerID,
		EventID:       eventID,
		Total:         decimal.NewFromInt(750),
		Status:        domain.BookingStatusConfirmed,
	}
	repos := &stubMeetingHandlerTxRepos{
		bookingRepo: &stubBkMtgBookingRepo{booking: bk},
		eventRepo: &stubBkMtgEventRepo{
			event: &domain.Event{
				ID:        eventID,
				EventType: domain.EventTypeHybrid,
				OnlineURL: meetingURL,
			},
		},
		ticketRepo: &stubBkMtgTicketRepo{
			tickets: []domain.Ticket{{ID: uuid.New(), BookingID: bookingID, Status: domain.TicketStatusValid}},
		},
		paymentRepo: &stubBkMtgPaymentRepo{
			payments: []domain.Payment{{ID: paymentID.String(), BookingID: bookingID.String(), Amount: decimal.NewFromInt(750), Status: domain.PaymentStatusSuccess}},
		},
		refundRepo: &stubBkMtgRefundRepo{},
	}

	uc := booking.NewBookingUsecase(&stubMeetingHandlerTxManager{repos: repos}, nil, slog.Default())
	h := NewBookingHandler(uc, nil, slog.Default())

	t.Run("unauthenticated request receives 401 Unauthorized", func(t *testing.T) {
		router := setupCustomerBookingTestRouter(h, nil)
		req, _ := http.NewRequest("GET", "/api/v1/bookings/"+bookingID.String()+"/meeting-link", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.NotContains(t, w.Body.String(), meetingURL)
	})

	t.Run("confirmed booking owner receives 200 with online_url and private no-store cache header", func(t *testing.T) {
		router := setupCustomerBookingTestRouter(h, &ownerID)

		req, _ := http.NewRequest("GET", "/api/v1/bookings/"+bookingID.String()+"/meeting-link", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))

		var resp struct {
			Data domain.BookingMeetingAccess `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, bookingID, resp.Data.BookingID)
		assert.Equal(t, domain.EventTypeHybrid, resp.Data.EventType)
		assert.Equal(t, meetingURL, resp.Data.OnlineURL)

		// Also verify GET /bookings/:id includes online_url when confirmed
		reqDetail, _ := http.NewRequest("GET", "/api/v1/bookings/"+bookingID.String(), nil)
		wDetail := httptest.NewRecorder()
		router.ServeHTTP(wDetail, reqDetail)
		require.Equal(t, http.StatusOK, wDetail.Code)
		assert.Contains(t, wDetail.Body.String(), meetingURL)
	})

	t.Run("another customer receives 404 Not Found without URL leakage", func(t *testing.T) {
		router := setupCustomerBookingTestRouter(h, &otherID)
		req, _ := http.NewRequest("GET", "/api/v1/bookings/"+bookingID.String()+"/meeting-link", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.NotContains(t, w.Body.String(), meetingURL)
	})

	t.Run("cancelled booking receives 403 Forbidden and GET /bookings/:id omits online_url", func(t *testing.T) {
		bk.Status = domain.BookingStatusCancelled
		router := setupCustomerBookingTestRouter(h, &ownerID)

		req, _ := http.NewRequest("GET", "/api/v1/bookings/"+bookingID.String()+"/meeting-link", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.NotContains(t, w.Body.String(), meetingURL)

		reqDetail, _ := http.NewRequest("GET", "/api/v1/bookings/"+bookingID.String(), nil)
		wDetail := httptest.NewRecorder()
		router.ServeHTTP(wDetail, reqDetail)
		assert.Equal(t, http.StatusOK, wDetail.Code)
		assert.NotContains(t, wDetail.Body.String(), meetingURL)
	})
}
