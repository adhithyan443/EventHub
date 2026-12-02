package booking

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	refundUC "github.com/adhithyan443/EventHub/backend/internal/usecase/refund"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type cancelTestTxManager struct {
	mu    sync.Mutex
	repos *cancelTestTxRepos
}

func (m *cancelTestTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fn(m.repos)
}

type cancelTestTxRepos struct {
	domain.TransactionRepositories
	bookingRepo    *cancelTestBookingRepo
	ticketRepo     *cancelTestTicketRepo
	refundRepo     *cancelTestRefundRepo
	paymentRepo    *cancelTestPaymentRepo
	scheduleRepo   *stubBkScheduleRepo
	eventRepo      *stubBkEventRepo
	ticketTypeRepo *cancelTestTicketTypeRepo
	seatRepo       *cancelTestSeatRepo
}

func (r *cancelTestTxRepos) BookingRepository() domain.BookingRepository { return r.bookingRepo }
func (r *cancelTestTxRepos) TicketRepository() domain.TicketRepository   { return r.ticketRepo }
func (r *cancelTestTxRepos) RefundRepository() domain.RefundRepository   { return r.refundRepo }
func (r *cancelTestTxRepos) PaymentRepository() domain.PaymentRepository { return r.paymentRepo }
func (r *cancelTestTxRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return r.scheduleRepo
}
func (r *cancelTestTxRepos) EventRepository() domain.EventRepository         { return r.eventRepo }
func (r *cancelTestTxRepos) TicketTypeRepository() domain.TicketTypeRepository { return r.ticketTypeRepo }
func (r *cancelTestTxRepos) SeatRepository() domain.SeatRepository           { return r.seatRepo }

type cancelTestBookingRepo struct {
	domain.BookingRepository
	booking *domain.Booking
	items   []domain.BookingItem
}

func (r *cancelTestBookingRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Booking, error) {
	if r.booking == nil || r.booking.ID != id {
		return nil, domain.ErrBookingNotFound
	}
	cp := *r.booking
	return &cp, nil
}
func (r *cancelTestBookingRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Booking, error) {
	return r.FindByID(ctx, id)
}
func (r *cancelTestBookingRepo) FindWithItemsByID(ctx context.Context, id uuid.UUID) (*domain.Booking, []domain.BookingItem, error) {
	bk, err := r.FindByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	return bk, r.items, nil
}
func (r *cancelTestBookingRepo) FindItemsByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.BookingItem, error) {
	return r.items, nil
}
func (r *cancelTestBookingRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	if r.booking == nil || r.booking.ID != id {
		return domain.ErrBookingNotFound
	}
	r.booking.Status = status
	return nil
}

type cancelTestTicketRepo struct {
	domain.TicketRepository
	tickets []domain.Ticket
}

func (r *cancelTestTicketRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Ticket, error) {
	out := make([]domain.Ticket, len(r.tickets))
	copy(out, r.tickets)
	return out, nil
}
func (r *cancelTestTicketRepo) UpdateStatusForTicketIDs(ctx context.Context, ids []uuid.UUID, status string) error {
	idSet := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	for i := range r.tickets {
		if idSet[r.tickets[i].ID] {
			r.tickets[i].Status = status
		}
	}
	return nil
}

type cancelTestRefundRepo struct {
	domain.RefundRepository
	refunds map[uuid.UUID]*domain.Refund
}

func (r *cancelTestRefundRepo) Create(ctx context.Context, refund *domain.Refund) error {
	cp := *refund
	r.refunds[refund.ID] = &cp
	return nil
}
func (r *cancelTestRefundRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Refund, error) {
	ref, ok := r.refunds[id]
	if !ok {
		return nil, domain.ErrRefundNotFound
	}
	cp := *ref
	return &cp, nil
}
func (r *cancelTestRefundRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Refund, error) {
	var out []domain.Refund
	for _, ref := range r.refunds {
		if ref.BookingID == bookingID {
			out = append(out, *ref)
		}
	}
	return out, nil
}
func (r *cancelTestRefundRepo) FindByPaymentID(ctx context.Context, paymentID uuid.UUID) ([]domain.Refund, error) {
	var out []domain.Refund
	for _, ref := range r.refunds {
		if ref.PaymentID == paymentID {
			out = append(out, *ref)
		}
	}
	return out, nil
}
func (r *cancelTestRefundRepo) Update(ctx context.Context, refund *domain.Refund) error {
	cp := *refund
	r.refunds[refund.ID] = &cp
	return nil
}

type cancelTestPaymentRepo struct {
	domain.PaymentRepository
	payment *domain.Payment
}

func (r *cancelTestPaymentRepo) FindByBookingID(ctx context.Context, bookingID string) ([]domain.Payment, error) {
	if r.payment == nil || r.payment.BookingID != bookingID {
		return nil, nil
	}
	return []domain.Payment{*r.payment}, nil
}
func (r *cancelTestPaymentRepo) FindByIDForUpdate(ctx context.Context, id string) (*domain.Payment, error) {
	if r.payment == nil || r.payment.ID != id {
		return nil, domain.ErrPaymentNotFound
	}
	cp := *r.payment
	return &cp, nil
}

type cancelTestTicketTypeRepo struct {
	domain.TicketTypeRepository
	releasedQty   atomic.Int64
	releaseCalls  atomic.Int64
}

func (r *cancelTestTicketTypeRepo) ReleaseReservedQuantity(ctx context.Context, ticketTypeID uuid.UUID, quantity int) error {
	r.releasedQty.Add(int64(quantity))
	r.releaseCalls.Add(1)
	return nil
}

type cancelTestSeatRepo struct {
	domain.SeatRepository
	releasedSeats []uuid.UUID
	releaseCalls  atomic.Int64
}

func (r *cancelTestSeatRepo) ReleaseBookedSeat(ctx context.Context, seatID uuid.UUID) error {
	r.releasedSeats = append(r.releasedSeats, seatID)
	r.releaseCalls.Add(1)
	return nil
}

type mockGatewayRefundProvider struct {
	mu           sync.Mutex
	refundCalls  int
	fetchCalls   int
	refundErr    error
	refundResult *domain.RefundResult
	fetched      []domain.RefundResult
}

func (p *mockGatewayRefundProvider) Refund(ctx context.Context, gatewayPaymentID string, amount decimal.Decimal, currency string, idempotencyKey string) (*domain.RefundResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refundCalls++
	if p.refundErr != nil {
		return nil, p.refundErr
	}
	if p.refundResult != nil {
		cp := *p.refundResult
		cp.Amount = amount
		cp.Receipt = idempotencyKey
		return &cp, nil
	}
	return &domain.RefundResult{
		RefundID: "rfnd_" + idempotencyKey[:8],
		Amount:   amount,
		Status:   domain.RefundStatusSuccess,
		Receipt:  idempotencyKey,
	}, nil
}

func (p *mockGatewayRefundProvider) FetchRefunds(ctx context.Context, gatewayPaymentID string) ([]domain.RefundResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fetchCalls++
	return p.fetched, nil
}

func newCancellationTestSetup(isSeated bool, policy string, pct int) (*BookingUsecase, *cancelTestTxRepos, *mockGatewayRefundProvider, uuid.UUID, uuid.UUID) {
	userID := uuid.New()
	bookingID := uuid.New()
	eventID := uuid.New()
	paymentID := uuid.New()
	gwPayID := "pay_rzp_123"
	ticketTypeID := uuid.New()
	seat1ID := uuid.New()
	seat2ID := uuid.New()

	var items []domain.BookingItem
	var tickets []domain.Ticket
	if isSeated {
		it1 := uuid.New()
		it2 := uuid.New()
		items = []domain.BookingItem{
			{ID: it1, BookingID: bookingID, SeatID: &seat1ID, Quantity: 1, UnitPrice: decimal.NewFromInt(500), TotalPrice: decimal.NewFromInt(500)},
			{ID: it2, BookingID: bookingID, SeatID: &seat2ID, Quantity: 1, UnitPrice: decimal.NewFromInt(500), TotalPrice: decimal.NewFromInt(500)},
		}
		tickets = []domain.Ticket{
			{ID: uuid.New(), BookingID: bookingID, BookingItemID: it1, UserID: userID, EventID: eventID, SeatID: &seat1ID, Price: decimal.NewFromInt(500), Status: domain.TicketStatusValid},
			{ID: uuid.New(), BookingID: bookingID, BookingItemID: it2, UserID: userID, EventID: eventID, SeatID: &seat2ID, Price: decimal.NewFromInt(500), Status: domain.TicketStatusValid},
		}
	} else {
		it1 := uuid.New()
		items = []domain.BookingItem{
			{ID: it1, BookingID: bookingID, TicketTypeID: &ticketTypeID, Quantity: 2, UnitPrice: decimal.NewFromInt(500), TotalPrice: decimal.NewFromInt(1000)},
		}
		tickets = []domain.Ticket{
			{ID: uuid.New(), BookingID: bookingID, BookingItemID: it1, UserID: userID, EventID: eventID, TicketTypeID: &ticketTypeID, Price: decimal.NewFromInt(500), Status: domain.TicketStatusValid},
			{ID: uuid.New(), BookingID: bookingID, BookingItemID: it1, UserID: userID, EventID: eventID, TicketTypeID: &ticketTypeID, Price: decimal.NewFromInt(500), Status: domain.TicketStatusValid},
		}
	}

	istLoc, _ := domain.LoadEventLocation("Asia/Kolkata")
	repos := &cancelTestTxRepos{
		bookingRepo: &cancelTestBookingRepo{
			booking: &domain.Booking{
				ID:                        bookingID,
				BookingNumber:             "BK-CANCEL-01",
				UserID:                    userID,
				EventID:                   eventID,
				Subtotal:                  decimal.NewFromInt(1000),
				PlatformFee:               decimal.NewFromInt(50),
				Tax:                       decimal.NewFromInt(50),
				Total:                     decimal.NewFromInt(1100),
				CancellationAllowed:       true,
				CancellationDeadlineHours: 24,
				RefundPolicy:              policy,
				RefundPercentage:          pct,
				Status:                    domain.BookingStatusConfirmed,
			},
			items: items,
		},
		ticketRepo: &cancelTestTicketRepo{tickets: tickets},
		refundRepo: &cancelTestRefundRepo{refunds: make(map[uuid.UUID]*domain.Refund)},
		paymentRepo: &cancelTestPaymentRepo{
			payment: &domain.Payment{
				ID:            paymentID.String(),
				BookingID:     bookingID.String(),
				Amount:        decimal.NewFromInt(1100),
				Status:        domain.PaymentStatusSuccess,
				TransactionID: &gwPayID,
			},
		},
		scheduleRepo: &stubBkScheduleRepo{
			schedule: &domain.EventSchedule{
				EventID:   eventID,
				EventDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
				StartTime: time.Date(0, 1, 1, 18, 0, 0, 0, time.UTC),
				EndTime:   time.Date(0, 1, 1, 21, 0, 0, 0, time.UTC),
			},
		},
		eventRepo: &stubBkEventRepo{
			event: &domain.Event{
				ID:        eventID,
				Status:    domain.EventStatusPublished,
				EventType: domain.EventTypeHybrid,
			},
		},
		ticketTypeRepo: &cancelTestTicketTypeRepo{},
		seatRepo:       &cancelTestSeatRepo{},
	}

	tm := &cancelTestTxManager{repos: repos}
	gw := &mockGatewayRefundProvider{}
	refUC := refundUC.NewRefundUsecase(tm, gw, slog.Default())
	uc := NewBookingUsecase(tm, gw, slog.Default())
	uc.SetAppLocation(istLoc)
	uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 18, 12, 0, 0, 0, istLoc) })
	uc.SetRefundProcessor(refUC)

	return uc, repos, gw, userID, bookingID
}

func TestCancelBooking_FullPartialAndIndividualTickets(t *testing.T) {
	ctx := context.Background()

	t.Run("individual ticket cancellation transitions PARTIALLY_CANCELLED -> CANCELLED and caps proportional refunds", func(t *testing.T) {
		uc, repos, gw, userID, bookingID := newCancellationTestSetup(true, domain.RefundPolicyPartial, 80)

		t1ID := repos.ticketRepo.tickets[0].ID
		t2ID := repos.ticketRepo.tickets[1].ID

		// Step 1: Cancel first ticket (50% of booking => 550 paid portion * 80% = 440)
		res1, err := uc.CancelBooking(ctx, userID, bookingID, t1ID)
		require.NoError(t, err)
		assert.Equal(t, domain.BookingStatusPartiallyCancelled, res1.Status)
		assert.Equal(t, domain.RefundStatusSuccess, res1.RefundStatus)
		assert.True(t, res1.RefundAmount.Equal(decimal.NewFromInt(440)))
		assert.Equal(t, 1, res1.RemainingTicketCount)
		assert.Equal(t, int64(1), repos.seatRepo.releaseCalls.Load())
		assert.Equal(t, domain.TicketStatusCancelled, repos.ticketRepo.tickets[0].Status)
		assert.Equal(t, domain.TicketStatusValid, repos.ticketRepo.tickets[1].Status)

		// Step 2: Cancel remaining ticket -> full booking becomes CANCELLED
		res2, err := uc.CancelBooking(ctx, userID, bookingID, t2ID)
		require.NoError(t, err)
		assert.Equal(t, domain.BookingStatusCancelled, res2.Status)
		assert.True(t, res2.RefundAmount.Equal(decimal.NewFromInt(440)))
		assert.Equal(t, 0, res2.RemainingTicketCount)
		assert.Equal(t, int64(2), repos.seatRepo.releaseCalls.Load())
		assert.Equal(t, 2, gw.refundCalls)

		// Step 3: Duplicate full cancel fails with ErrBookingAlreadyCancelled and does not release seats again
		_, err = uc.CancelBooking(ctx, userID, bookingID)
		require.ErrorIs(t, err, domain.ErrBookingAlreadyCancelled)
		assert.Equal(t, int64(2), repos.seatRepo.releaseCalls.Load())
	})

	t.Run("full GA booking cancellation restores quantity once", func(t *testing.T) {
		uc, repos, gw, userID, bookingID := newCancellationTestSetup(false, domain.RefundPolicyFull, 100)

		res, err := uc.CancelBooking(ctx, userID, bookingID)
		require.NoError(t, err)
		assert.Equal(t, domain.BookingStatusCancelled, res.Status)
		assert.True(t, res.RefundAmount.Equal(decimal.NewFromInt(1100)))
		assert.Equal(t, int64(2), repos.ticketTypeRepo.releasedQty.Load())
		assert.Equal(t, int64(1), repos.ticketTypeRepo.releaseCalls.Load())
		assert.Equal(t, 1, gw.refundCalls)
	})
}

func TestCancelBooking_TimezoneDeadlinePolicyAndOwnership(t *testing.T) {
	ctx := context.Background()
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	t.Run("enforces cancellation deadline in configured APP_TIMEZONE even when EventDate has UTC loc", func(t *testing.T) {
		uc, _, _, userID, bookingID := newCancellationTestSetup(false, domain.RefundPolicyFull, 100)
		// Event starts 2026-12-20 18:00:00 IST; deadline 24h before = 2026-12-19 18:00:00 IST.
		// At 2026-12-19 18:00:01 IST (only 12:30:01 UTC!), deadline has ALREADY passed in IST.
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 19, 18, 0, 1, 0, istLoc) })

		_, cancelErr := uc.CancelBooking(ctx, userID, bookingID)
		require.ErrorIs(t, cancelErr, domain.ErrCancellationDeadlinePassed)
	})

	t.Run("blocks another customer from cancelling or accessing refunds", func(t *testing.T) {
		uc, _, _, _, bookingID := newCancellationTestSetup(false, domain.RefundPolicyFull, 100)
		otherCustomer := uuid.New()

		_, cancelErr := uc.CancelBooking(ctx, otherCustomer, bookingID)
		require.ErrorIs(t, cancelErr, domain.ErrBookingNotFound)

		_, refsErr := uc.GetBookingRefunds(ctx, otherCustomer, bookingID)
		require.ErrorIs(t, refsErr, domain.ErrBookingNotFound)
	})

	t.Run("blocks used ticket cancellation and disallowed policy", func(t *testing.T) {
		uc, repos, _, userID, bookingID := newCancellationTestSetup(false, domain.RefundPolicyFull, 100)
		repos.ticketRepo.tickets[0].Status = domain.TicketStatusUsed

		_, usedErr := uc.CancelBooking(ctx, userID, bookingID)
		require.ErrorIs(t, usedErr, domain.ErrTicketAlreadyUsed)

		repos.ticketRepo.tickets[0].Status = domain.TicketStatusValid
		repos.bookingRepo.booking.CancellationAllowed = false
		_, disallowErr := uc.CancelBooking(ctx, userID, bookingID)
		require.ErrorIs(t, disallowErr, domain.ErrCancellationNotAllowed)
	})
}

func TestCancelBooking_GatewayFailureRetryAndIdempotency(t *testing.T) {
	ctx := context.Background()

	t.Run("gateway failure persists FAILED refund, restores inventory once, and retry succeeds without double release", func(t *testing.T) {
		uc, repos, gw, userID, bookingID := newCancellationTestSetup(false, domain.RefundPolicyFull, 100)
		gw.refundErr = errors.New("razorpay 504 timeout")

		_, err := uc.CancelBooking(ctx, userID, bookingID)
		require.ErrorIs(t, err, domain.ErrGatewayRefundFailed)

		// Inventory was released once and booking/tickets are cancelled
		assert.Equal(t, domain.BookingStatusCancelled, repos.bookingRepo.booking.Status)
		assert.Equal(t, int64(2), repos.ticketTypeRepo.releasedQty.Load())
		assert.Equal(t, int64(1), repos.ticketTypeRepo.releaseCalls.Load())

		refs, rErr := uc.GetBookingRefunds(ctx, userID, bookingID)
		require.NoError(t, rErr)
		require.Len(t, refs, 1)
		assert.Equal(t, domain.RefundStatusFailed, refs[0].Status)

		// Gateway recovers -> explicit RetryBookingRefund succeeds without touching inventory
		gw.refundErr = nil
		retried, retryErr := uc.RetryBookingRefund(ctx, userID, bookingID, refs[0].ID)
		require.NoError(t, retryErr)
		assert.Equal(t, domain.RefundStatusSuccess, retried.Status)
		assert.Equal(t, int64(1), repos.ticketTypeRepo.releaseCalls.Load())

		// Re-retrying an already-succeeded refund returns ErrRefundAlreadyProcessed without calling gateway again
		callsBefore := gw.refundCalls
		_, dupRetryErr := uc.RetryBookingRefund(ctx, userID, bookingID, refs[0].ID)
		require.ErrorIs(t, dupRetryErr, domain.ErrRefundAlreadyProcessed)
		assert.Equal(t, callsBefore, gw.refundCalls)
	})

	t.Run("preflight gateway reconciliation prevents duplicate refund after timeout", func(t *testing.T) {
		uc, repos, gw, userID, bookingID := newCancellationTestSetup(false, domain.RefundPolicyFull, 100)
		gw.refundErr = errors.New("network timeout after gateway accepted")

		_, err := uc.CancelBooking(ctx, userID, bookingID)
		require.ErrorIs(t, err, domain.ErrGatewayRefundFailed)

		refs, _ := uc.GetBookingRefunds(ctx, userID, bookingID)
		require.Len(t, refs, 1)

		// Next FetchRefunds shows Razorpay actually already processed that receipt idempotency key!
		gw.refundErr = nil
		gw.fetched = []domain.RefundResult{
			{
				RefundID: "rfnd_reconciled_999",
				Amount:   decimal.NewFromInt(1100),
				Status:   domain.RefundStatusSuccess,
				Receipt:  refs[0].ID.String(),
			},
		}
		callsBefore := gw.refundCalls

		retried, retryErr := uc.RetryBookingRefund(ctx, userID, bookingID, refs[0].ID)
		require.NoError(t, retryErr)
		assert.Equal(t, domain.RefundStatusSuccess, retried.Status)
		require.NotNil(t, retried.GatewayRefundID)
		assert.Equal(t, "rfnd_reconciled_999", *retried.GatewayRefundID)
		assert.Equal(t, callsBefore, gw.refundCalls, "must reconcile via FetchRefunds without issuing duplicate Refund API call")
		assert.Equal(t, int64(1), repos.ticketTypeRepo.releaseCalls.Load())
	})

	t.Run("concurrent cancellation requests execute inventory release and refund strictly once", func(t *testing.T) {
		uc, repos, gw, userID, bookingID := newCancellationTestSetup(false, domain.RefundPolicyFull, 100)

		const workers = 5
		var wg sync.WaitGroup
		wg.Add(workers)
		successCount := atomic.Int64{}
		conflictOrDoneCount := atomic.Int64{}
		unexpectedErrCount := atomic.Int64{}

		for range workers {
			go func() {
				defer wg.Done()
				res, cancelErr := uc.CancelBooking(ctx, userID, bookingID)
				if cancelErr == nil && res != nil && res.RefundStatus == domain.RefundStatusSuccess {
					successCount.Add(1)
				} else if errors.Is(cancelErr, domain.ErrBookingAlreadyCancelled) || errors.Is(cancelErr, domain.ErrRefundInProgress) || errors.Is(cancelErr, domain.ErrRefundAlreadyProcessed) {
					conflictOrDoneCount.Add(1)
				} else {
					unexpectedErrCount.Add(1)
				}
			}()
		}
		wg.Wait()

		assert.Equal(t, int64(0), unexpectedErrCount.Load())
		assert.GreaterOrEqual(t, successCount.Load(), int64(1))
		assert.Equal(t, int64(workers), successCount.Load()+conflictOrDoneCount.Load())
		assert.Equal(t, int64(1), repos.ticketTypeRepo.releaseCalls.Load())
		assert.Equal(t, 1, gw.refundCalls)
	})
}
