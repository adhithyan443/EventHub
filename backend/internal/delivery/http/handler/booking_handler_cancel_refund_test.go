package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/booking"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type httpCancelTxManager struct {
	mu    sync.Mutex
	repos *httpCancelRepos
}

func (m *httpCancelTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(m.repos)
}

type httpCancelRepos struct {
	domain.TransactionRepositories
	booking    *domain.Booking
	tickets    []domain.Ticket
	refunds    map[uuid.UUID]*domain.Refund
	payment    *domain.Payment
	schedule   *domain.EventSchedule
	event      *domain.Event
	bookingRep *httpCancelBookingRepo
	ticketRep  *httpCancelTicketRepo
	refundRep  *httpCancelRefundRepo
	paymentRep *httpCancelPaymentRepo
	schedRep   *httpCancelScheduleRepo
	eventRep   *httpCancelEventRepo
	ttRep      *httpCancelTicketTypeRepo
}

func (r *httpCancelRepos) BookingRepository() domain.BookingRepository { return r.bookingRep }
func (r *httpCancelRepos) TicketRepository() domain.TicketRepository   { return r.ticketRep }
func (r *httpCancelRepos) RefundRepository() domain.RefundRepository   { return r.refundRep }
func (r *httpCancelRepos) PaymentRepository() domain.PaymentRepository { return r.paymentRep }
func (r *httpCancelRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return r.schedRep
}
func (r *httpCancelRepos) EventRepository() domain.EventRepository         { return r.eventRep }
func (r *httpCancelRepos) TicketTypeRepository() domain.TicketTypeRepository { return r.ttRep }

type httpCancelBookingRepo struct {
	domain.BookingRepository
	parent *httpCancelRepos
}

func (r *httpCancelBookingRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Booking, error) {
	if r.parent.booking == nil || r.parent.booking.ID != id {
		return nil, domain.ErrBookingNotFound
	}
	cp := *r.parent.booking
	return &cp, nil
}
func (r *httpCancelBookingRepo) FindWithItemsByID(ctx context.Context, id uuid.UUID) (*domain.Booking, []domain.BookingItem, error) {
	bk, err := r.FindByIDForUpdate(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return bk, []domain.BookingItem{}, nil
}
func (r *httpCancelBookingRepo) FindItemsByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.BookingItem, error) {
	return []domain.BookingItem{}, nil
}
func (r *httpCancelBookingRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	r.parent.booking.Status = status
	return nil
}

type httpCancelTicketRepo struct {
	domain.TicketRepository
	parent *httpCancelRepos
}

func (r *httpCancelTicketRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Ticket, error) {
	out := make([]domain.Ticket, len(r.parent.tickets))
	copy(out, r.parent.tickets)
	return out, nil
}
func (r *httpCancelTicketRepo) UpdateStatusForTicketIDs(ctx context.Context, ids []uuid.UUID, status string) error {
	set := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	for i := range r.parent.tickets {
		if set[r.parent.tickets[i].ID] {
			r.parent.tickets[i].Status = status
		}
	}
	return nil
}

type httpCancelRefundRepo struct {
	domain.RefundRepository
	parent *httpCancelRepos
}

func (r *httpCancelRefundRepo) Create(ctx context.Context, ref *domain.Refund) error {
	cp := *ref
	r.parent.refunds[ref.ID] = &cp
	return nil
}
func (r *httpCancelRefundRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Refund, error) {
	ref, ok := r.parent.refunds[id]
	if !ok {
		return nil, domain.ErrRefundNotFound
	}
	cp := *ref
	return &cp, nil
}
func (r *httpCancelRefundRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Refund, error) {
	var out []domain.Refund
	for _, ref := range r.parent.refunds {
		if ref.BookingID == bookingID {
			out = append(out, *ref)
		}
	}
	return out, nil
}
func (r *httpCancelRefundRepo) Update(ctx context.Context, ref *domain.Refund) error {
	cp := *ref
	r.parent.refunds[ref.ID] = &cp
	return nil
}

type httpCancelPaymentRepo struct {
	domain.PaymentRepository
	parent *httpCancelRepos
}

func (r *httpCancelPaymentRepo) FindByBookingID(ctx context.Context, bookingID string) ([]domain.Payment, error) {
	if r.parent.payment == nil {
		return nil, nil
	}
	return []domain.Payment{*r.parent.payment}, nil
}

type httpCancelScheduleRepo struct {
	domain.EventScheduleRepository
	parent *httpCancelRepos
}

func (r *httpCancelScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return r.parent.schedule, nil
}

type httpCancelEventRepo struct {
	domain.EventRepository
	parent *httpCancelRepos
}

func (r *httpCancelEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	return r.parent.event, nil
}

type httpCancelTicketTypeRepo struct {
	domain.TicketTypeRepository
}

func (r *httpCancelTicketTypeRepo) ReleaseReservedQuantity(ctx context.Context, ticketTypeID uuid.UUID, quantity int) error {
	return nil
}

type httpMockRefundGW struct {
	err error
}

func (p *httpMockRefundGW) Refund(ctx context.Context, gatewayPaymentID string, amount decimal.Decimal, currency string, idempotencyKey string) (*domain.RefundResult, error) {
	if p.err != nil {
		return nil, p.err
	}
	return &domain.RefundResult{
		RefundID: "rfnd_http_123",
		Amount:   amount,
		Status:   domain.RefundStatusSuccess,
		Receipt:  idempotencyKey,
	}, nil
}
func (p *httpMockRefundGW) FetchRefunds(ctx context.Context, gatewayPaymentID string) ([]domain.RefundResult, error) {
	return nil, nil
}

func TestBookingHandler_CancelAndRefundRoutes(t *testing.T) {
	ownerID := uuid.New()
	otherID := uuid.New()
	bookingID := uuid.New()
	eventID := uuid.New()
	paymentID := uuid.New()
	ttID := uuid.New()
	gwPayID := "pay_http_123"
	istLoc, _ := domain.LoadEventLocation("Asia/Kolkata")

	repos := &httpCancelRepos{
		booking: &domain.Booking{
			ID:                        bookingID,
			BookingNumber:             "BK-HTTP-CXL",
			UserID:                    ownerID,
			EventID:                   eventID,
			Subtotal:                  decimal.NewFromInt(1000),
			Total:                     decimal.NewFromInt(1000),
			CancellationAllowed:       true,
			CancellationDeadlineHours: 12,
			RefundPolicy:              domain.RefundPolicyPartial,
			RefundPercentage:          50,
			Status:                    domain.BookingStatusConfirmed,
		},
		tickets: []domain.Ticket{
			{ID: uuid.New(), BookingID: bookingID, UserID: ownerID, EventID: eventID, TicketTypeID: &ttID, Price: decimal.NewFromInt(500), Status: domain.TicketStatusValid},
			{ID: uuid.New(), BookingID: bookingID, UserID: ownerID, EventID: eventID, TicketTypeID: &ttID, Price: decimal.NewFromInt(500), Status: domain.TicketStatusValid},
		},
		refunds: make(map[uuid.UUID]*domain.Refund),
		payment: &domain.Payment{
			ID:            paymentID.String(),
			BookingID:     bookingID.String(),
			Amount:        decimal.NewFromInt(1000),
			Status:        domain.PaymentStatusSuccess,
			TransactionID: &gwPayID,
		},
		schedule: &domain.EventSchedule{
			EventID:   eventID,
			EventDate: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC),
			StartTime: time.Date(0, 1, 1, 18, 0, 0, 0, time.UTC),
			EndTime:   time.Date(0, 1, 1, 21, 0, 0, 0, time.UTC),
		},
		event: &domain.Event{ID: eventID, Status: domain.EventStatusPublished, EventType: domain.EventTypeHybrid},
	}
	repos.bookingRep = &httpCancelBookingRepo{parent: repos}
	repos.ticketRep = &httpCancelTicketRepo{parent: repos}
	repos.refundRep = &httpCancelRefundRepo{parent: repos}
	repos.paymentRep = &httpCancelPaymentRepo{parent: repos}
	repos.schedRep = &httpCancelScheduleRepo{parent: repos}
	repos.eventRep = &httpCancelEventRepo{parent: repos}
	repos.ttRep = &httpCancelTicketTypeRepo{}

	gw := &httpMockRefundGW{err: errors.New("gateway 502")}
	uc := booking.NewBookingUsecase(&httpCancelTxManager{repos: repos}, gw, slog.Default())
	uc.SetAppLocation(istLoc)
	uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, istLoc) })
	h := NewBookingHandler(uc, nil, slog.Default())

	buildRouter := func(user *uuid.UUID) *gin.Engine {
		gin.SetMode(gin.TestMode)
		r := gin.New()
		grp := r.Group("/api/v1/bookings")
		if user != nil {
			grp.Use(func(c *gin.Context) {
				c.Set("user_id", *user)
				c.Next()
			})
		}
		grp.POST("/:id/cancel", h.CancelBooking)
		grp.GET("/:id/refunds", h.GetBookingRefunds)
		grp.POST("/:id/refunds/:refundId/retry", h.RetryBookingRefund)
		return r
	}

	t.Run("another customer receives 404 on cancel and refunds endpoints", func(t *testing.T) {
		router := buildRouter(&otherID)
		req, _ := http.NewRequest("POST", "/api/v1/bookings/"+bookingID.String()+"/cancel", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusNotFound, w.Code)

		req2, _ := http.NewRequest("GET", "/api/v1/bookings/"+bookingID.String()+"/refunds", nil)
		w2 := httptest.NewRecorder()
		router.ServeHTTP(w2, req2)
		assert.Equal(t, http.StatusNotFound, w2.Code)
	})

	t.Run("individual ticket cancellation with gateway failure returns 502, GET /refunds lists FAILED, and retry returns 200", func(t *testing.T) {
		router := buildRouter(&ownerID)
		body, _ := json.Marshal(map[string]interface{}{
			"ticket_ids": []string{repos.tickets[0].ID.String()},
		})
		req, _ := http.NewRequest("POST", "/api/v1/bookings/"+bookingID.String()+"/cancel", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusBadGateway, w.Code)
		assert.Equal(t, domain.BookingStatusPartiallyCancelled, repos.booking.Status)

		reqRefs, _ := http.NewRequest("GET", "/api/v1/bookings/"+bookingID.String()+"/refunds", nil)
		wRefs := httptest.NewRecorder()
		router.ServeHTTP(wRefs, reqRefs)
		require.Equal(t, http.StatusOK, wRefs.Code)

		var refsResp struct {
			Data []domain.Refund `json:"data"`
		}
		require.NoError(t, json.Unmarshal(wRefs.Body.Bytes(), &refsResp))
		require.Len(t, refsResp.Data, 1)
		assert.Equal(t, domain.RefundStatusFailed, refsResp.Data[0].Status)
		assert.True(t, refsResp.Data[0].Amount.Equal(decimal.NewFromInt(250)))

		// Gateway recovers -> retry endpoint processes refund cleanly
		gw.err = nil
		reqRetry, _ := http.NewRequest("POST", "/api/v1/bookings/"+bookingID.String()+"/refunds/"+refsResp.Data[0].ID.String()+"/retry", nil)
		wRetry := httptest.NewRecorder()
		router.ServeHTTP(wRetry, reqRetry)
		require.Equal(t, http.StatusOK, wRetry.Code)

		var retryResp struct {
			Data domain.Refund `json:"data"`
		}
		require.NoError(t, json.Unmarshal(wRetry.Body.Bytes(), &retryResp))
		assert.Equal(t, domain.RefundStatusSuccess, retryResp.Data.Status)

		// Second retry returns 409 conflict (already processed)
		reqDup, _ := http.NewRequest("POST", "/api/v1/bookings/"+bookingID.String()+"/refunds/"+refsResp.Data[0].ID.String()+"/retry", nil)
		wDup := httptest.NewRecorder()
		router.ServeHTTP(wDup, reqDup)
		assert.Equal(t, http.StatusConflict, wDup.Code)
	})
}
