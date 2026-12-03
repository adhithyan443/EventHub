package events

import (
	"context"
	"errors"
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

type stubEvCancelTxManager struct {
	mu    sync.Mutex
	repos *stubEvCancelRepos
}

func (m *stubEvCancelTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(m.repos)
}

type stubEvCancelRepos struct {
	domain.TransactionRepositories
	org      *domain.Organizer
	event    *domain.Event
	schedule *domain.EventSchedule
	cancel   *domain.EventCancellation
	bookings []domain.Booking
	tickets  []domain.Ticket
	refunds  map[uuid.UUID]*domain.Refund
	payments []domain.Payment
	res      []domain.SeatReservation
	resItems map[uuid.UUID][]domain.SeatReservationItem
	releasedQty int
}

func (r *stubEvCancelRepos) OrganizerRepository() domain.OrganizerRepository       { return &evCxlOrgRepo{p: r} }
func (r *stubEvCancelRepos) EventRepository() domain.EventRepository               { return &evCxlEventRepo{p: r} }
func (r *stubEvCancelRepos) EventScheduleRepository() domain.EventScheduleRepository { return &evCxlSchedRepo{p: r} }
func (r *stubEvCancelRepos) SettlementRepository() domain.SettlementRepository     { return nil }
func (r *stubEvCancelRepos) EventCancellationRepository() domain.EventCancellationRepository {
	return &evCxlRecordRepo{p: r}
}
func (r *stubEvCancelRepos) BookingRepository() domain.BookingRepository     { return &evCxlBookingRepo{p: r} }
func (r *stubEvCancelRepos) RefundRepository() domain.RefundRepository       { return &evCxlRefundRepo{p: r} }
func (r *stubEvCancelRepos) TicketRepository() domain.TicketRepository       { return &evCxlTicketRepo{p: r} }
func (r *stubEvCancelRepos) PaymentRepository() domain.PaymentRepository     { return &evCxlPaymentRepo{p: r} }
func (r *stubEvCancelRepos) SeatReservationRepository() domain.SeatReservationRepository {
	return &evCxlResRepo{p: r}
}
func (r *stubEvCancelRepos) TicketTypeRepository() domain.TicketTypeRepository {
	return &evCxlTTRepo{p: r}
}
func (r *stubEvCancelRepos) UserRepository() domain.UserRepository         { return nil }
func (r *stubEvCancelRepos) CheckoutRepository() domain.CheckoutRepository { return nil }

type evCxlOrgRepo struct {
	domain.OrganizerRepository
	p *stubEvCancelRepos
}

func (r *evCxlOrgRepo) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	if r.p.org == nil || r.p.org.UserID != userID {
		return nil, domain.ErrOrganizerNotFound
	}
	return r.p.org, nil
}
func (r *evCxlOrgRepo) FindByID(id uuid.UUID) (*domain.Organizer, error) { return r.p.org, nil }

type evCxlEventRepo struct {
	domain.EventRepository
	p *stubEvCancelRepos
}

func (r *evCxlEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) { return r.p.event, nil }
func (r *evCxlEventRepo) FindByIDForUpdate(id uuid.UUID) (*domain.Event, error) {
	return r.p.event, nil
}
func (r *evCxlEventRepo) Update(ev *domain.Event) error {
	r.p.event = ev
	return nil
}

type evCxlSchedRepo struct {
	domain.EventScheduleRepository
	p *stubEvCancelRepos
}

func (r *evCxlSchedRepo) FindByEventID(id uuid.UUID) (*domain.EventSchedule, error) {
	return r.p.schedule, nil
}

type evCxlRecordRepo struct {
	domain.EventCancellationRepository
	p *stubEvCancelRepos
}

func (r *evCxlRecordRepo) FindByEventID(id uuid.UUID) (*domain.EventCancellation, error) {
	return r.p.cancel, nil
}
func (r *evCxlRecordRepo) Create(c *domain.EventCancellation) error {
	r.p.cancel = c
	return nil
}
func (r *evCxlRecordRepo) Update(c *domain.EventCancellation) error {
	r.p.cancel = c
	return nil
}

type evCxlBookingRepo struct {
	domain.BookingRepository
	p *stubEvCancelRepos
}

func (r *evCxlBookingRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]domain.Booking, error) {
	return r.p.bookings, nil
}
func (r *evCxlBookingRepo) FindByReservationID(ctx context.Context, resID uuid.UUID) (*domain.Booking, error) {
	return nil, domain.ErrBookingNotFound
}
func (r *evCxlBookingRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	for i := range r.p.bookings {
		if r.p.bookings[i].ID == id {
			r.p.bookings[i].Status = status
		}
	}
	return nil
}

type evCxlTicketRepo struct {
	domain.TicketRepository
	p *stubEvCancelRepos
}

func (r *evCxlTicketRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Ticket, error) {
	var out []domain.Ticket
	for _, tk := range r.p.tickets {
		if tk.BookingID == bookingID {
			out = append(out, tk)
		}
	}
	return out, nil
}
func (r *evCxlTicketRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]domain.Ticket, error) {
	return r.p.tickets, nil
}
func (r *evCxlTicketRepo) UpdateStatusForTicketIDs(ctx context.Context, ids []uuid.UUID, status string) error {
	set := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	for i := range r.p.tickets {
		if set[r.p.tickets[i].ID] {
			r.p.tickets[i].Status = status
		}
	}
	return nil
}

type evCxlRefundRepo struct {
	domain.RefundRepository
	p *stubEvCancelRepos
}

func (r *evCxlRefundRepo) Create(ctx context.Context, ref *domain.Refund) error {
	cp := *ref
	r.p.refunds[ref.ID] = &cp
	return nil
}
func (r *evCxlRefundRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]domain.Refund, error) {
	var out []domain.Refund
	for _, ref := range r.p.refunds {
		out = append(out, *ref)
	}
	return out, nil
}

type evCxlPaymentRepo struct {
	domain.PaymentRepository
	p *stubEvCancelRepos
}

func (r *evCxlPaymentRepo) FindByBookingID(ctx context.Context, bookingID string) ([]domain.Payment, error) {
	var out []domain.Payment
	for _, pay := range r.p.payments {
		if pay.BookingID == bookingID {
			out = append(out, pay)
		}
	}
	return out, nil
}

type evCxlResRepo struct {
	domain.SeatReservationRepository
	p *stubEvCancelRepos
}

func (r *evCxlResRepo) FindActiveByEventID(ctx context.Context, eventID uuid.UUID) ([]domain.SeatReservation, error) {
	return r.p.res, nil
}
func (r *evCxlResRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.SeatReservation, error) {
	for i := range r.p.res {
		if r.p.res[i].ID == id {
			return &r.p.res[i], nil
		}
	}
	return nil, errors.New("reservation not found")
}
func (r *evCxlResRepo) FindItemsByReservationID(ctx context.Context, id uuid.UUID) ([]domain.SeatReservationItem, error) {
	return r.p.resItems[id], nil
}
func (r *evCxlResRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	for i := range r.p.res {
		if r.p.res[i].ID == id {
			r.p.res[i].Status = status
		}
	}
	return nil
}

type evCxlTTRepo struct {
	domain.TicketTypeRepository
	p *stubEvCancelRepos
}

func (r *evCxlTTRepo) ReleaseReservedQuantity(ctx context.Context, id uuid.UUID, qty int) error {
	r.p.releasedQty += qty
	return nil
}

type stubEvRefundProcessor struct {
	mu           sync.Mutex
	processedIDs []uuid.UUID
	doneCh       chan uuid.UUID
}

func (s *stubEvRefundProcessor) ProcessPendingRefund(ctx context.Context, refundID uuid.UUID) (*domain.Refund, error) {
	s.mu.Lock()
	s.processedIDs = append(s.processedIDs, refundID)
	s.mu.Unlock()
	if s.doneCh != nil {
		s.doneCh <- refundID
	}
	return &domain.Refund{ID: refundID, Status: domain.RefundStatusSuccess}, nil
}
func (s *stubEvRefundProcessor) ReconcileStuckRefunds(ctx context.Context, olderThan time.Duration, limit int) (int, error) {
	return 0, nil
}
func (s *stubEvRefundProcessor) GetRefundByID(ctx context.Context, refundID uuid.UUID) (*domain.Refund, error) {
	return nil, nil
}
func (r *stubEvCancelRepos) BookingRefundsCount() int { return len(r.refunds) }
func (s *stubEvRefundProcessor) GetRefundsByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Refund, error) {
	return nil, nil
}

func TestEventCancellationUsecase_FullRefundsAndInventoryCleanup(t *testing.T) {
	istLoc, _ := domain.LoadEventLocation("Asia/Kolkata")
	orgUserID := uuid.New()
	orgID := uuid.New()
	eventID := uuid.New()
	customerID := uuid.New()
	bookingID := uuid.New()
	paymentID := uuid.New()
	resID := uuid.New()
	ttID := uuid.New()
	gwPayID := "pay_ev_cancel_1"

	priorPartialRefundID := uuid.New()
	repos := &stubEvCancelRepos{
		org: &domain.Organizer{ID: orgID, UserID: orgUserID, Status: "ACTIVE"},
		event: &domain.Event{
			ID:          eventID,
			OrganizerID: orgID,
			Title:       "Cancelled Hybrid Conf",
			Status:      domain.EventStatusPublished,
		},
		schedule: &domain.EventSchedule{
			EventID:   eventID,
			EventDate: time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		},
		bookings: []domain.Booking{
			{
				ID:            bookingID,
				BookingNumber: "BK-EV-01",
				UserID:        customerID,
				EventID:       eventID,
				Total:         decimal.NewFromInt(1100),
				Status:        domain.BookingStatusPartiallyCancelled,
			},
		},
		tickets: []domain.Ticket{
			{ID: uuid.New(), BookingID: bookingID, EventID: eventID, Status: domain.TicketStatusCancelled},
			{ID: uuid.New(), BookingID: bookingID, EventID: eventID, Status: domain.TicketStatusValid},
		},
		refunds: map[uuid.UUID]*domain.Refund{
			priorPartialRefundID: {
				ID:        priorPartialRefundID,
				BookingID: bookingID,
				PaymentID: paymentID,
				Amount:    decimal.NewFromInt(440),
				Status:    domain.RefundStatusSuccess,
				Reason:    "CUSTOMER_CANCELLATION",
			},
		},
		payments: []domain.Payment{
			{ID: paymentID.String(), BookingID: bookingID.String(), Amount: decimal.NewFromInt(1100), Status: domain.PaymentStatusSuccess, TransactionID: &gwPayID},
		},
		res: []domain.SeatReservation{
			{ID: resID, EventID: eventID, Status: domain.ReservationStatusActive},
		},
		resItems: map[uuid.UUID][]domain.SeatReservationItem{
			resID: {{TicketTypeID: &ttID, Quantity: 3}},
		},
	}

	proc := &stubEvRefundProcessor{doneCh: make(chan uuid.UUID, 2)}
	uc := NewEventCancellationUsecase(&stubEvCancelTxManager{repos: repos}, proc, slog.Default())
	uc.SetAppLocation(istLoc)
	uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, istLoc) })

	summary, err := uc.CancelEventByOrganizer(context.Background(), orgUserID, eventID, "Venue maintenance")
	require.NoError(t, err)
	assert.Equal(t, domain.EventStatusCancelled, summary.EventStatus)
	assert.Equal(t, domain.BookingStatusCancelled, repos.bookings[0].Status)
	assert.Equal(t, domain.TicketStatusCancelled, repos.tickets[1].Status)
	assert.Equal(t, 3, repos.releasedQty)
	assert.Equal(t, domain.ReservationStatusCancelled, repos.res[0].Status)

	// Event cancellation refund must refund remaining balance (1100 - 440 = 660) cleanly without exceeding payment
	require.Equal(t, 2, repos.BookingRefundsCount())
	var evRefund *domain.Refund
	for _, ref := range repos.refunds {
		if ref.Reason == "EVENT_CANCELLATION" {
			evRefund = ref
		}
	}
	require.NotNil(t, evRefund)
	assert.True(t, evRefund.Amount.Equal(decimal.NewFromInt(660)))

	select {
	case processedID := <-proc.doneCh:
		assert.Equal(t, evRefund.ID, processedID)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async event cancellation refund dispatch")
	}

	// Second cancellation attempt rejected idempotently without creating duplicate refunds
	_, dupErr := uc.CancelEventByOrganizer(context.Background(), orgUserID, eventID, "Duplicate cancel")
	require.ErrorIs(t, dupErr, domain.ErrEventAlreadyCancelled)
	assert.Equal(t, 2, repos.BookingRefundsCount())
}
