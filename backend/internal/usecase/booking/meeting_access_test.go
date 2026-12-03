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

type stubMeetingTxRepos struct {
	domain.TransactionRepositories
	bookingRepo *stubMeetingBookingRepo
	eventRepo   domain.EventRepository
	ticketRepo  domain.TicketRepository
	paymentRepo domain.PaymentRepository
	refundRepo  domain.RefundRepository
	invoiceRepo domain.InvoiceRepository
}

func (r *stubMeetingTxRepos) BookingRepository() domain.BookingRepository { return r.bookingRepo }
func (r *stubMeetingTxRepos) EventRepository() domain.EventRepository     { return r.eventRepo }
func (r *stubMeetingTxRepos) TicketRepository() domain.TicketRepository   { return r.ticketRepo }
func (r *stubMeetingTxRepos) PaymentRepository() domain.PaymentRepository { return r.paymentRepo }
func (r *stubMeetingTxRepos) RefundRepository() domain.RefundRepository   { return r.refundRepo }
func (r *stubMeetingTxRepos) InvoiceRepository() domain.InvoiceRepository { return r.invoiceRepo }

type stubMeetingBookingRepo struct {
	domain.BookingRepository
	booking *domain.Booking
	items   []domain.BookingItem
	err     error
}

func (s *stubMeetingBookingRepo) FindWithItemsByID(ctx context.Context, id uuid.UUID) (*domain.Booking, []domain.BookingItem, error) {
	if s.err != nil {
		return nil, nil, s.err
	}
	if s.booking == nil || s.booking.ID != id {
		return nil, nil, domain.ErrBookingNotFound
	}
	return s.booking, s.items, nil
}

type stubMeetingTicketRepo struct {
	domain.TicketRepository
	tickets []domain.Ticket
}

func (s *stubMeetingTicketRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Ticket, error) {
	return s.tickets, nil
}

type stubMeetingPaymentRepo struct {
	domain.PaymentRepository
	payments []domain.Payment
}

func (s *stubMeetingPaymentRepo) FindByBookingID(ctx context.Context, bookingID string) ([]domain.Payment, error) {
	return s.payments, nil
}

type stubMeetingRefundRepo struct {
	domain.RefundRepository
	refunds []domain.Refund
}

func (s *stubMeetingRefundRepo) FindByPaymentID(ctx context.Context, paymentID uuid.UUID) ([]domain.Refund, error) {
	return s.refunds, nil
}

func (s *stubMeetingRefundRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Refund, error) {
	return s.refunds, nil
}

type stubMeetingInvoiceRepo struct {
	domain.InvoiceRepository
	invoice *domain.Invoice
}

func (s *stubMeetingInvoiceRepo) FindByBookingIDWithItems(ctx context.Context, bookingID uuid.UUID) (*domain.Invoice, []domain.InvoiceItem, error) {
	if s.invoice == nil {
		return nil, nil, domain.ErrInvoiceNotFound
	}
	return s.invoice, nil, nil
}

func newMeetingFixture(userID uuid.UUID, status string, eventType string, onlineURL string) (*BookingUsecase, *stubMeetingTxRepos, uuid.UUID) {
	bookingID := uuid.New()
	eventID := uuid.New()
	paymentID := uuid.New()

	repos := &stubMeetingTxRepos{
		bookingRepo: &stubMeetingBookingRepo{
			booking: &domain.Booking{
				ID:            bookingID,
				BookingNumber: "BK-HYBRID-01",
				UserID:        userID,
				EventID:       eventID,
				Total:         decimal.NewFromInt(500),
				Status:        status,
			},
			items: []domain.BookingItem{},
		},
		eventRepo: &stubBkEventRepo{
			event: &domain.Event{
				ID:        eventID,
				Title:     "Hybrid Conference",
				EventType: eventType,
				OnlineURL: onlineURL,
			},
		},
		ticketRepo: &stubMeetingTicketRepo{
			tickets: []domain.Ticket{
				{ID: uuid.New(), BookingID: bookingID, Status: domain.TicketStatusValid},
			},
		},
		paymentRepo: &stubMeetingPaymentRepo{
			payments: []domain.Payment{
				{ID: paymentID.String(), BookingID: bookingID.String(), Amount: decimal.NewFromInt(500), Status: domain.PaymentStatusSuccess},
			},
		},
		refundRepo: &stubMeetingRefundRepo{},
	}

	uc := NewBookingUsecase(&stubBookingTxManager{repos: repos}, nil, slog.Default())
	return uc, repos, bookingID
}

func TestBookingMeetingAccess_AuthorizationAndEventTypes(t *testing.T) {
	ctx := context.Background()
	ownerID := uuid.New()
	otherCustomerID := uuid.New()
	meetingURL := "https://meet.eventhub.example/room-42"

	for _, eventType := range []string{domain.EventTypeOnline, domain.EventTypeHybrid} {
		t.Run("confirmed booking grants meeting link for "+eventType, func(t *testing.T) {
			uc, _, bookingID := newMeetingFixture(ownerID, domain.BookingStatusConfirmed, eventType, meetingURL)

			details, err := uc.GetBookingByID(ctx, ownerID, bookingID)
			require.NoError(t, err)
			assert.Equal(t, eventType, details.EventType)
			assert.Equal(t, meetingURL, details.OnlineURL)

			access, err := uc.GetBookingMeetingAccess(ctx, ownerID, bookingID)
			require.NoError(t, err)
			assert.Equal(t, bookingID, access.BookingID)
			assert.Equal(t, eventType, access.EventType)
			assert.Equal(t, meetingURL, access.OnlineURL)
		})
	}

	t.Run("physical event never returns a meeting URL", func(t *testing.T) {
		uc, _, bookingID := newMeetingFixture(ownerID, domain.BookingStatusConfirmed, domain.EventTypePhysical, "")

		details, err := uc.GetBookingByID(ctx, ownerID, bookingID)
		require.NoError(t, err)
		assert.Equal(t, domain.EventTypePhysical, details.EventType)
		assert.Empty(t, details.OnlineURL)

		_, err = uc.GetBookingMeetingAccess(ctx, ownerID, bookingID)
		require.ErrorIs(t, err, domain.ErrMeetingAccessUnavailable)
	})

	t.Run("another customer cannot access owner's HYBRID booking or meeting URL", func(t *testing.T) {
		uc, _, bookingID := newMeetingFixture(ownerID, domain.BookingStatusConfirmed, domain.EventTypeHybrid, meetingURL)

		_, err := uc.GetBookingByID(ctx, otherCustomerID, bookingID)
		require.ErrorIs(t, err, domain.ErrBookingNotFound)

		_, err = uc.GetBookingMeetingAccess(ctx, otherCustomerID, bookingID)
		require.ErrorIs(t, err, domain.ErrBookingNotFound)
	})

	for _, blockedStatus := range []string{
		domain.BookingStatusPending,
		"FAILED",
		domain.BookingStatusCancelled,
		"REFUNDED",
	} {
		t.Run("booking with status "+blockedStatus+" does not grant meeting access", func(t *testing.T) {
			uc, _, bookingID := newMeetingFixture(ownerID, blockedStatus, domain.EventTypeHybrid, meetingURL)

			details, err := uc.GetBookingByID(ctx, ownerID, bookingID)
			require.NoError(t, err)
			assert.Empty(t, details.OnlineURL)

			_, err = uc.GetBookingMeetingAccess(ctx, ownerID, bookingID)
			require.ErrorIs(t, err, domain.ErrMeetingAccessDenied)
		})
	}

	t.Run("fully refunded payment or all refunded tickets deny access even if booking status is stale", func(t *testing.T) {
		uc, repos, bookingID := newMeetingFixture(ownerID, domain.BookingStatusConfirmed, domain.EventTypeHybrid, meetingURL)
		paymentUUID := uuid.MustParse(repos.paymentRepo.(*stubMeetingPaymentRepo).payments[0].ID)
		repos.refundRepo = &stubMeetingRefundRepo{
			refunds: []domain.Refund{
				{ID: uuid.New(), PaymentID: paymentUUID, Amount: decimal.NewFromInt(500), Status: domain.RefundStatusSuccess},
			},
		}

		details, err := uc.GetBookingByID(ctx, ownerID, bookingID)
		require.NoError(t, err)
		assert.Empty(t, details.OnlineURL)

		_, err = uc.GetBookingMeetingAccess(ctx, ownerID, bookingID)
		require.ErrorIs(t, err, domain.ErrMeetingAccessDenied)

		// Also check all tickets refunded/cancelled while payment has no full refund yet
		repos.refundRepo = &stubMeetingRefundRepo{}
		repos.ticketRepo = &stubMeetingTicketRepo{
			tickets: []domain.Ticket{
				{ID: uuid.New(), BookingID: bookingID, Status: domain.TicketStatusRefunded},
			},
		}
		_, err = uc.GetBookingMeetingAccess(ctx, ownerID, bookingID)
		require.ErrorIs(t, err, domain.ErrMeetingAccessDenied)
	})

	t.Run("invoice hides online_details after cancellation or full refund", func(t *testing.T) {
		uc, repos, bookingID := newMeetingFixture(ownerID, domain.BookingStatusConfirmed, domain.EventTypeHybrid, meetingURL)
		repos.invoiceRepo = &stubMeetingInvoiceRepo{
			invoice: &domain.Invoice{
				ID:            uuid.New(),
				InvoiceNumber: "INV-HYB-01",
				BookingID:     bookingID,
				Status:        domain.InvoiceStatusIssued,
				IsOnline:      true,
				OnlineDetails: &meetingURL,
				IssuedAt:      time.Now().UTC(),
			},
		}

		confirmedInv, err := uc.GetBookingInvoice(ctx, ownerID, bookingID)
		require.NoError(t, err)
		require.NotNil(t, confirmedInv.Event.OnlineDetails)
		assert.Equal(t, meetingURL, *confirmedInv.Event.OnlineDetails)

		repos.bookingRepo.booking.Status = domain.BookingStatusCancelled
		cancelledInv, err := uc.GetBookingInvoice(ctx, ownerID, bookingID)
		require.NoError(t, err)
		assert.Nil(t, cancelledInv.Event.OnlineDetails)
	})
}
