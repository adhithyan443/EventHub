package refund

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	domainfinance "github.com/adhithyan443/EventHub/backend/internal/domain/finance"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockRefundRepo struct {
	byID           map[uuid.UUID]*domain.Refund
	stuck          []domain.Refund
	findForUpdErr  error
	findForUpdCall int
	findByIDErr    error
	findByPayErr   error
	findByBookErr  error
	findStuckErr   error
	updateErr      error
	updateOnCall   int
	updateCalls    int
}

func newMockRefundRepo() *mockRefundRepo {
	return &mockRefundRepo{byID: make(map[uuid.UUID]*domain.Refund)}
}

func (m *mockRefundRepo) seed(r *domain.Refund) {
	cp := *r
	m.byID[cp.ID] = &cp
}

func (m *mockRefundRepo) Create(ctx context.Context, r *domain.Refund) error {
	m.seed(r)
	return nil
}

func (m *mockRefundRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Refund, error) {
	if m.findByIDErr != nil {
		return nil, m.findByIDErr
	}
	r, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrRefundNotFound
	}
	cp := *r
	return &cp, nil
}

func (m *mockRefundRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Refund, error) {
	m.findForUpdCall++
	if m.findForUpdErr != nil {
		return nil, m.findForUpdErr
	}
	r, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrRefundNotFound
	}
	cp := *r
	return &cp, nil
}

func (m *mockRefundRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Refund, error) {
	if m.findByBookErr != nil {
		return nil, m.findByBookErr
	}
	var out []domain.Refund
	for _, r := range m.byID {
		if r.BookingID == bookingID {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (m *mockRefundRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]domain.Refund, error) {
	return nil, nil
}

func (m *mockRefundRepo) FindByPaymentID(ctx context.Context, paymentID uuid.UUID) ([]domain.Refund, error) {
	if m.findByPayErr != nil {
		return nil, m.findByPayErr
	}
	var out []domain.Refund
	for _, r := range m.byID {
		if r.PaymentID == paymentID {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (m *mockRefundRepo) FindByGatewayRefundID(ctx context.Context, gatewayRefundID string) (*domain.Refund, error) {
	return nil, domain.ErrRefundNotFound
}

func (m *mockRefundRepo) FindByGatewayRefundIDForUpdate(ctx context.Context, gatewayRefundID string) (*domain.Refund, error) {
	return nil, domain.ErrRefundNotFound
}

func (m *mockRefundRepo) FindStuckRefunds(ctx context.Context, olderThan time.Time, limit int) ([]domain.Refund, error) {
	if m.findStuckErr != nil {
		return nil, m.findStuckErr
	}
	return m.stuck, nil
}

func (m *mockRefundRepo) Update(ctx context.Context, r *domain.Refund) error {
	m.updateCalls++
	if m.updateErr != nil && (m.updateOnCall == 0 || m.updateCalls == m.updateOnCall) {
		return m.updateErr
	}
	m.seed(r)
	return nil
}

type mockPaymentRepo struct {
	domain.PaymentRepository
	byID map[string]*domain.Payment
	err  error
}

func newMockPaymentRepo() *mockPaymentRepo {
	return &mockPaymentRepo{byID: make(map[string]*domain.Payment)}
}

func (m *mockPaymentRepo) FindByID(ctx context.Context, id string) (*domain.Payment, error) {
	if m.err != nil {
		return nil, m.err
	}
	p, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrPaymentNotFound
	}
	cp := *p
	return &cp, nil
}

func (m *mockPaymentRepo) FindByIDForUpdate(ctx context.Context, id string) (*domain.Payment, error) {
	return m.FindByID(ctx, id)
}

type mockBookingRepo struct {
	domain.BookingRepository
	byID map[uuid.UUID]*domain.Booking
	err  error
}

func (m *mockBookingRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Booking, error) {
	if m.err != nil {
		return nil, m.err
	}
	b, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrBookingNotFound
	}
	cp := *b
	return &cp, nil
}

type mockEventRepo struct {
	domain.EventRepository
	byID map[uuid.UUID]*domain.Event
	err  error
}

func (m *mockEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	if m.err != nil {
		return nil, m.err
	}
	ev, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrEventNotFound
	}
	return ev, nil
}

type mockRefundProvider struct {
	refundCalls int
	fetchCalls  int
	refundRes   *domain.RefundResult
	refundErr   error
	fetchRes    []domain.RefundResult
	fetchErr    error
}

func (m *mockRefundProvider) Refund(
	ctx context.Context,
	gatewayPaymentID string,
	amount decimal.Decimal,
	currency string,
	idempotencyKey string,
) (*domain.RefundResult, error) {
	m.refundCalls++
	return m.refundRes, m.refundErr
}

func (m *mockRefundProvider) FetchRefunds(ctx context.Context, gatewayPaymentID string) ([]domain.RefundResult, error) {
	m.fetchCalls++
	return m.fetchRes, m.fetchErr
}

type mockFinanceUsecase struct {
	domain.FinanceUsecase
	refundInputs []domain.RecordRefundInput
	refundErr    error
}

func (m *mockFinanceUsecase) RecordRefundWithinTx(
	ctx context.Context,
	txRepos domain.TransactionRepositories,
	in domain.RecordRefundInput,
) (*domainfinance.JournalTransaction, error) {
	m.refundInputs = append(m.refundInputs, in)
	if m.refundErr != nil {
		return nil, m.refundErr
	}
	return nil, nil
}

type mockRefundTxRepos struct {
	domain.TransactionRepositories
	refundRepo  domain.RefundRepository
	paymentRepo domain.PaymentRepository
	bookingRepo domain.BookingRepository
	eventRepo   domain.EventRepository
}

func (m *mockRefundTxRepos) RefundRepository() domain.RefundRepository   { return m.refundRepo }
func (m *mockRefundTxRepos) PaymentRepository() domain.PaymentRepository { return m.paymentRepo }
func (m *mockRefundTxRepos) BookingRepository() domain.BookingRepository { return m.bookingRepo }
func (m *mockRefundTxRepos) EventRepository() domain.EventRepository     { return m.eventRepo }

type mockRefundTxManager struct {
	repos       *mockRefundTxRepos
	errOnCall   int
	txCalls     int
	txErr       error
}

func (m *mockRefundTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	m.txCalls++
	if m.txErr != nil && (m.errOnCall == 0 || m.txCalls == m.errOnCall) {
		return m.txErr
	}
	return fn(m.repos)
}

type refundTestEnv struct {
	uc          *RefundUsecase
	refundRepo  *mockRefundRepo
	paymentRepo *mockPaymentRepo
	bookingRepo *mockBookingRepo
	eventRepo   *mockEventRepo
	provider    *mockRefundProvider
	finance     *mockFinanceUsecase
	txManager   *mockRefundTxManager
}

func newRefundTestEnv(withProvider bool) *refundTestEnv {
	refundRepo := newMockRefundRepo()
	paymentRepo := newMockPaymentRepo()
	bookingRepo := &mockBookingRepo{byID: make(map[uuid.UUID]*domain.Booking)}
	eventRepo := &mockEventRepo{byID: make(map[uuid.UUID]*domain.Event)}
	provider := &mockRefundProvider{}
	finance := &mockFinanceUsecase{}

	repos := &mockRefundTxRepos{
		refundRepo:  refundRepo,
		paymentRepo: paymentRepo,
		bookingRepo: bookingRepo,
		eventRepo:   eventRepo,
	}
	txManager := &mockRefundTxManager{repos: repos}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	var p domain.PaymentRefundProvider
	if withProvider {
		p = provider
	}
	uc := NewRefundUsecase(txManager, p, logger)
	uc.SetFinanceUsecase(finance)

	return &refundTestEnv{
		uc:          uc,
		refundRepo:  refundRepo,
		paymentRepo: paymentRepo,
		bookingRepo: bookingRepo,
		eventRepo:   eventRepo,
		provider:    provider,
		finance:     finance,
		txManager:   txManager,
	}
}

func TestRefundUsecase_ProcessPendingRefund(t *testing.T) {
	ctx := context.Background()
	txID := "pay_rzp_12345"

	seedStandardGraph := func(env *refundTestEnv, payStatus domain.PaymentStatus, refundStatus string, refundAmt decimal.Decimal) (uuid.UUID, uuid.UUID, uuid.UUID) {
		refundID := uuid.New()
		paymentID := uuid.New()
		bookingID := uuid.New()
		eventID := uuid.New()
		orgID := uuid.New()

		env.eventRepo.byID[eventID] = &domain.Event{ID: eventID, OrganizerID: orgID}
		env.bookingRepo.byID[bookingID] = &domain.Booking{
			ID:          bookingID,
			EventID:     eventID,
			PlatformFee: decimal.NewFromInt(100),
			Tax:         decimal.NewFromInt(18),
			Total:       decimal.NewFromInt(1118),
		}
		env.paymentRepo.byID[paymentID.String()] = &domain.Payment{
			ID:            paymentID.String(),
			BookingID:     bookingID.String(),
			Amount:        decimal.NewFromInt(1118),
			Status:        payStatus,
			TransactionID: &txID,
		}
		env.refundRepo.seed(&domain.Refund{
			ID:        refundID,
			BookingID: bookingID,
			PaymentID: paymentID,
			Amount:    refundAmt,
			Status:    refundStatus,
			Reason:    "CUSTOMER_CANCELLATION",
			CreatedAt: time.Now().Add(-10 * time.Minute),
			UpdatedAt: time.Now().Add(-10 * time.Minute),
		})
		return refundID, paymentID, bookingID
	}

	tests := []struct {
		name      string
		setup     func(env *refundTestEnv) uuid.UUID
		noProv    bool
		wantErr   error
		errSubstr string
		check     func(t *testing.T, env *refundTestEnv, res *domain.Refund)
	}{
		{
			name: "nil refund ID returns error",
			setup: func(env *refundTestEnv) uuid.UUID {
				return uuid.Nil
			},
			errSubstr: "refund ID cannot be nil",
		},
		{
			name: "already successful refund returns immediately without calling gateway",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusSuccess, decimal.NewFromInt(500))
				return id
			},
			check: func(t *testing.T, env *refundTestEnv, res *domain.Refund) {
				assert.Equal(t, domain.RefundStatusSuccess, res.Status)
				assert.Equal(t, 0, env.provider.refundCalls)
				assert.Equal(t, 0, env.provider.fetchCalls)
			},
		},
		{
			name: "active processing lease returns ErrRefundInProgress",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusProcessing, decimal.NewFromInt(500))
				r := env.refundRepo.byID[id]
				r.UpdatedAt = time.Now().Add(-1 * time.Minute)
				return id
			},
			wantErr: domain.ErrRefundInProgress,
		},
		{
			name: "expired processing lease reclaims and processes refund",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusProcessing, decimal.NewFromInt(500))
				r := env.refundRepo.byID[id]
				r.UpdatedAt = time.Now().Add(-10 * time.Minute)
				env.provider.refundRes = &domain.RefundResult{
					RefundID: "rfnd_reclaimed",
					Amount:   decimal.NewFromInt(500),
					Status:   domain.RefundStatusSuccess,
				}
				return id
			},
			check: func(t *testing.T, env *refundTestEnv, res *domain.Refund) {
				assert.Equal(t, domain.RefundStatusSuccess, res.Status)
				require.NotNil(t, res.GatewayRefundID)
				assert.Equal(t, "rfnd_reclaimed", *res.GatewayRefundID)
			},
		},
		{
			name: "nonexistent refund returns ErrRefundNotFound",
			setup: func(env *refundTestEnv) uuid.UUID {
				return uuid.New()
			},
			wantErr: domain.ErrRefundNotFound,
		},
		{
			name: "nonexistent payment returns ErrPaymentNotFound",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, payID, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(500))
				delete(env.paymentRepo.byID, payID.String())
				return id
			},
			wantErr: domain.ErrPaymentNotFound,
		},
		{
			name: "ineligible payment status returns error",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusPending, domain.RefundStatusPending, decimal.NewFromInt(500))
				return id
			},
			errSubstr: "not eligible for refund",
		},
		{
			name: "payment missing transaction ID returns error",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, payID, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(500))
				empty := "  "
				env.paymentRepo.byID[payID.String()].TransactionID = &empty
				return id
			},
			errSubstr: "no gateway transaction ID",
		},
		{
			name: "refund exceeding payment cap returns ErrRefundExceedsPayment",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, payID, bookID := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(500))
				env.refundRepo.seed(&domain.Refund{
					ID:        uuid.New(),
					BookingID: bookID,
					PaymentID: payID,
					Amount:    decimal.NewFromInt(700),
					Status:    domain.RefundStatusSuccess,
				})
				return id
			},
			wantErr: domain.ErrRefundExceedsPayment,
		},
		{
			name:   "nil refund provider returns error",
			noProv: true,
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(500))
				return id
			},
			errSubstr: "refund provider not configured",
		},
		{
			name: "successful gateway refund persists status and records finance journal",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(1118))
				env.provider.refundRes = &domain.RefundResult{
					RefundID: "rfnd_full_1118",
					Amount:   decimal.NewFromInt(1118),
					Status:   domain.RefundStatusSuccess,
				}
				return id
			},
			check: func(t *testing.T, env *refundTestEnv, res *domain.Refund) {
				assert.Equal(t, domain.RefundStatusSuccess, res.Status)
				require.NotNil(t, res.GatewayRefundID)
				assert.Equal(t, "rfnd_full_1118", *res.GatewayRefundID)
				assert.NotNil(t, res.ProcessedAt)
				assert.Equal(t, 1, env.provider.refundCalls)
				require.Len(t, env.finance.refundInputs, 1)
				finIn := env.finance.refundInputs[0]
				assert.False(t, finIn.IsEscrowRefund)
				assert.True(t, finIn.PlatformFeeRefund.Equal(decimal.NewFromInt(100)))
				assert.True(t, finIn.TaxRefund.Equal(decimal.NewFromInt(18)))
			},
		},
		{
			name: "escrow refund (REFUND_REQUIRED payment) sets IsEscrowRefund true",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusRefundRequired, domain.RefundStatusPending, decimal.NewFromInt(1118))
				env.provider.refundRes = &domain.RefundResult{
					RefundID: "rfnd_escrow_1",
					Amount:   decimal.NewFromInt(1118),
					Status:   domain.RefundStatusSuccess,
				}
				return id
			},
			check: func(t *testing.T, env *refundTestEnv, res *domain.Refund) {
				assert.Equal(t, domain.RefundStatusSuccess, res.Status)
				require.Len(t, env.finance.refundInputs, 1)
				assert.True(t, env.finance.refundInputs[0].IsEscrowRefund)
				assert.True(t, env.finance.refundInputs[0].PlatformFeeRefund.IsZero())
				assert.True(t, env.finance.refundInputs[0].TaxRefund.IsZero())
			},
		},
		{
			name: "preflight reconciliation finds existing gateway refund and skips new Refund call",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(500))
				env.provider.fetchRes = []domain.RefundResult{
					{
						RefundID: "rfnd_preflight_1",
						Amount:   decimal.NewFromInt(500),
						Status:   "processed",
						Receipt:  id.String(),
					},
				}
				return id
			},
			check: func(t *testing.T, env *refundTestEnv, res *domain.Refund) {
				assert.Equal(t, domain.RefundStatusSuccess, res.Status)
				assert.Equal(t, 0, env.provider.refundCalls)
				require.NotNil(t, res.GatewayRefundID)
				assert.Equal(t, "rfnd_preflight_1", *res.GatewayRefundID)
			},
		},
		{
			name: "gateway refund failure marks refund FAILED and returns ErrGatewayRefundFailed",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(500))
				env.provider.refundErr = errors.New("razorpay 502")
				return id
			},
			wantErr: domain.ErrGatewayRefundFailed,
			check: func(t *testing.T, env *refundTestEnv, _ *domain.Refund) {
				assert.Empty(t, env.finance.refundInputs)
			},
		},
		{
			name: "finance journal failure in step 5 propagates error",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(500))
				env.provider.refundRes = &domain.RefundResult{
					RefundID: "rfnd_fin_fail",
					Amount:   decimal.NewFromInt(500),
					Status:   domain.RefundStatusSuccess,
				}
				env.finance.refundErr = errors.New("ledger posting failed")
				return id
			},
			errSubstr: "failed to record refund journal",
		},
		{
			name: "lease update error aborts before calling gateway",
			setup: func(env *refundTestEnv) uuid.UUID {
				id, _, _ := seedStandardGraph(env, domain.PaymentStatusSuccess, domain.RefundStatusPending, decimal.NewFromInt(500))
				env.refundRepo.updateErr = errors.New("db write error")
				return id
			},
			errSubstr: "db write error",
			check: func(t *testing.T, env *refundTestEnv, _ *domain.Refund) {
				assert.Equal(t, 0, env.provider.refundCalls)
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newRefundTestEnv(!tc.noProv)
			refundID := tc.setup(env)

			res, err := env.uc.ProcessPendingRefund(ctx, refundID)
			if tc.wantErr != nil {
				require.Error(t, err)
				assert.ErrorIs(t, err, tc.wantErr)
			} else if tc.errSubstr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.errSubstr)
			} else {
				require.NoError(t, err)
				require.NotNil(t, res)
			}

			if tc.check != nil {
				tc.check(t, env, res)
			}
		})
	}
}

func TestRefundUsecase_ReconcileStuckRefunds(t *testing.T) {
	ctx := context.Background()
	txID := "pay_rzp_stuck"

	t.Run("no stuck refunds returns 0", func(t *testing.T) {
		env := newRefundTestEnv(true)
		count, err := env.uc.ReconcileStuckRefunds(ctx, 5*time.Minute, 10)
		require.NoError(t, err)
		assert.Equal(t, 0, count)
	})

	t.Run("FindStuckRefunds error propagates", func(t *testing.T) {
		env := newRefundTestEnv(true)
		env.refundRepo.findStuckErr = errors.New("stuck query failed")
		_, err := env.uc.ReconcileStuckRefunds(ctx, 0, 10)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "stuck query failed")
	})

	t.Run("reconciles stuck processing refund matched on gateway", func(t *testing.T) {
		env := newRefundTestEnv(true)
		refundID := uuid.New()
		paymentID := uuid.New()
		bookingID := uuid.New()
		eventID := uuid.New()

		env.eventRepo.byID[eventID] = &domain.Event{ID: eventID, OrganizerID: uuid.New()}
		env.bookingRepo.byID[bookingID] = &domain.Booking{ID: bookingID, EventID: eventID, Total: decimal.NewFromInt(500)}
		env.paymentRepo.byID[paymentID.String()] = &domain.Payment{
			ID:            paymentID.String(),
			BookingID:     bookingID.String(),
			Amount:        decimal.NewFromInt(500),
			Status:        domain.PaymentStatusSuccess,
			TransactionID: &txID,
		}
		stuck := domain.Refund{
			ID:        refundID,
			BookingID: bookingID,
			PaymentID: paymentID,
			Amount:    decimal.NewFromInt(500),
			Status:    domain.RefundStatusProcessing,
		}
		env.refundRepo.seed(&stuck)
		env.refundRepo.stuck = []domain.Refund{stuck}
		env.provider.fetchRes = []domain.RefundResult{
			{
				RefundID: "rfnd_stuck_ok",
				Amount:   decimal.NewFromInt(500),
				Status:   "processed",
				Receipt:  refundID.String(),
			},
		}

		count, err := env.uc.ReconcileStuckRefunds(ctx, 5*time.Minute, 10)
		require.NoError(t, err)
		assert.Equal(t, 1, count)
		assert.Equal(t, domain.RefundStatusSuccess, env.refundRepo.byID[refundID].Status)
	})
}

func TestRefundUsecase_Queries(t *testing.T) {
	ctx := context.Background()

	t.Run("GetRefundByID returns refund or ErrRefundNotFound", func(t *testing.T) {
		env := newRefundTestEnv(true)
		id := uuid.New()
		env.refundRepo.seed(&domain.Refund{ID: id, Amount: decimal.NewFromInt(200)})

		got, err := env.uc.GetRefundByID(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, id, got.ID)

		_, err = env.uc.GetRefundByID(ctx, uuid.New())
		assert.ErrorIs(t, err, domain.ErrRefundNotFound)
	})

	t.Run("GetRefundsByBookingID returns matching refunds and propagates errors", func(t *testing.T) {
		env := newRefundTestEnv(true)
		bookingID := uuid.New()
		env.refundRepo.seed(&domain.Refund{ID: uuid.New(), BookingID: bookingID, Amount: decimal.NewFromInt(300)})

		list, err := env.uc.GetRefundsByBookingID(ctx, bookingID)
		require.NoError(t, err)
		require.Len(t, list, 1)

		env.refundRepo.findByBookErr = errors.New("booking query failed")
		_, err = env.uc.GetRefundsByBookingID(ctx, bookingID)
		require.Error(t, err)
	})
}
