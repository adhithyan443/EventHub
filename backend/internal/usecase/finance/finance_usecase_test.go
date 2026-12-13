package finance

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

type mockFinanceAccountRepo struct {
	byCode  map[string]*domainfinance.Account
	findErr error
}

func newMockFinanceAccountRepo(t *testing.T) *mockFinanceAccountRepo {
	t.Helper()
	repo := &mockFinanceAccountRepo{byCode: make(map[string]*domainfinance.Account)}
	accounts := []struct {
		code   string
		name   string
		typ    domainfinance.AccountType
		bal    domainfinance.NormalBalance
		active bool
	}{
		{domainfinance.AccountCodeRazorpayClearing, "Razorpay Clearing", domainfinance.AccountTypeAsset, domainfinance.NormalBalanceDebit, true},
		{domainfinance.AccountCodeOrganizerPayable, "Organizer Payable", domainfinance.AccountTypeLiability, domainfinance.NormalBalanceCredit, true},
		{domainfinance.AccountCodeCustomerRefundPayable, "Customer Refund Payable", domainfinance.AccountTypeLiability, domainfinance.NormalBalanceCredit, true},
		{domainfinance.AccountCodeTaxPayable, "Tax Payable", domainfinance.AccountTypeLiability, domainfinance.NormalBalanceCredit, true},
		{domainfinance.AccountCodePlatformFeeRevenue, "Platform Fee Revenue", domainfinance.AccountTypeRevenue, domainfinance.NormalBalanceCredit, true},
	}
	for _, a := range accounts {
		acc, err := domainfinance.NewAccount(uuid.New(), a.code, a.name, a.typ, a.bal, domainfinance.CurrencyINR, a.active)
		require.NoError(t, err)
		repo.byCode[a.code] = acc
	}
	return repo
}

func (m *mockFinanceAccountRepo) Create(ctx context.Context, account *domainfinance.Account) error {
	m.byCode[account.Code()] = account
	return nil
}

func (m *mockFinanceAccountRepo) FindByID(ctx context.Context, id uuid.UUID) (*domainfinance.Account, error) {
	for _, a := range m.byCode {
		if a.ID() == id {
			return a, nil
		}
	}
	return nil, domain.ErrFinanceAccountNotFound
}

func (m *mockFinanceAccountRepo) FindByCode(ctx context.Context, code string) (*domainfinance.Account, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	acc, ok := m.byCode[code]
	if !ok {
		return nil, domain.ErrFinanceAccountNotFound
	}
	return acc, nil
}

type mockFinanceJournalRepo struct {
	domain.FinanceJournalRepository
	recorded  []*domainfinance.JournalTransaction
	recordErr error
}

func (m *mockFinanceJournalRepo) RecordJournal(ctx context.Context, journal *domainfinance.JournalTransaction) (*domainfinance.JournalTransaction, error) {
	if m.recordErr != nil {
		return nil, m.recordErr
	}
	m.recorded = append(m.recorded, journal)
	return journal, nil
}

type mockFinanceTxRepos struct {
	domain.TransactionRepositories
	accRepo     domain.FinanceAccountRepository
	journalRepo domain.FinanceJournalRepository
}

func (m *mockFinanceTxRepos) FinanceAccountRepository() domain.FinanceAccountRepository {
	return m.accRepo
}

func (m *mockFinanceTxRepos) FinanceJournalRepository() domain.FinanceJournalRepository {
	return m.journalRepo
}

type mockFinanceTxManager struct {
	repos *mockFinanceTxRepos
	txErr error
}

func (m *mockFinanceTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	if m.txErr != nil {
		return m.txErr
	}
	return fn(m.repos)
}

type financeTestEnv struct {
	uc          *FinanceUsecase
	accRepo     *mockFinanceAccountRepo
	journalRepo *mockFinanceJournalRepo
	txRepos     *mockFinanceTxRepos
	txManager   *mockFinanceTxManager
}

func newFinanceTestEnv(t *testing.T) *financeTestEnv {
	t.Helper()
	accRepo := newMockFinanceAccountRepo(t)
	journalRepo := &mockFinanceJournalRepo{}
	txRepos := &mockFinanceTxRepos{accRepo: accRepo, journalRepo: journalRepo}
	txManager := &mockFinanceTxManager{repos: txRepos}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	uc, err := NewFinanceUsecase(txManager, logger)
	require.NoError(t, err)
	return &financeTestEnv{
		uc:          uc,
		accRepo:     accRepo,
		journalRepo: journalRepo,
		txRepos:     txRepos,
		txManager:   txManager,
	}
}

func assertJournalBalanced(t *testing.T, j *domainfinance.JournalTransaction, expectedTotal decimal.Decimal) {
	t.Helper()
	debits := decimal.Zero
	credits := decimal.Zero
	for _, e := range j.Entries() {
		if e.EntryType() == domainfinance.EntryTypeDebit {
			debits = debits.Add(e.Amount().Amount())
		} else {
			credits = credits.Add(e.Amount().Amount())
		}
	}
	assert.True(t, debits.Equal(expectedTotal), "expected debits=%s, got %s", expectedTotal, debits)
	assert.True(t, credits.Equal(expectedTotal), "expected credits=%s, got %s", expectedTotal, credits)
}

func TestNewFinanceUsecase(t *testing.T) {
	_, err := NewFinanceUsecase(nil, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "txManager cannot be nil")

	env := newFinanceTestEnv(t)
	assert.NotNil(t, env.uc)
}

func TestFinanceUsecase_RecordPaymentCapture(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	validCapture := func() domain.RecordPaymentCaptureInput {
		return domain.RecordPaymentCaptureInput{
			PaymentID:     uuid.New(),
			PaymentAmount: decimal.NewFromInt(1059),
			Currency:      domainfinance.CurrencyINR,
			BookingID:     uuid.New(),
			Subtotal:      decimal.NewFromInt(1000),
			PlatformFee:   decimal.NewFromInt(50),
			Tax:           decimal.NewFromInt(9),
			Discount:      decimal.Zero,
			Total:         decimal.NewFromInt(1059),
			EventID:       uuid.New(),
			OrganizerID:   uuid.New(),
			UserID:        uuid.New(),
			CapturedAt:    now,
		}
	}

	tests := []struct {
		name        string
		mutate      func(in *domain.RecordPaymentCaptureInput)
		setup       func(env *financeTestEnv)
		nilTxRepos  bool
		wantNilJour bool
		wantErr     error
		errSubstr   string
		check       func(t *testing.T, env *financeTestEnv, j *domainfinance.JournalTransaction)
	}{
		{
			name: "valid payment capture records balanced 4-leg journal",
			check: func(t *testing.T, env *financeTestEnv, j *domainfinance.JournalTransaction) {
				require.NotNil(t, j)
				assert.Len(t, j.Entries(), 4)
				assertJournalBalanced(t, j, decimal.NewFromInt(1059))
				assert.Len(t, env.journalRepo.recorded, 1)
			},
		},
		{
			name: "free booking bypasses journal creation",
			mutate: func(in *domain.RecordPaymentCaptureInput) {
				in.PaymentAmount = decimal.Zero
				in.Subtotal = decimal.Zero
				in.PlatformFee = decimal.Zero
				in.Tax = decimal.Zero
				in.Total = decimal.Zero
			},
			wantNilJour: true,
			check: func(t *testing.T, env *financeTestEnv, _ *domainfinance.JournalTransaction) {
				assert.Empty(t, env.journalRepo.recorded)
			},
		},
		{
			name:       "nil txRepos returns error",
			nilTxRepos: true,
			errSubstr:  "txRepos cannot be nil",
		},
		{
			name:      "nil payment ID fails validation",
			mutate:    func(in *domain.RecordPaymentCaptureInput) { in.PaymentID = uuid.Nil },
			errSubstr: "payment ID cannot be nil",
		},
		{
			name:    "unsupported currency fails validation",
			mutate:  func(in *domain.RecordPaymentCaptureInput) { in.Currency = "USD" },
			wantErr: domainfinance.ErrUnsupportedCurrency,
		},
		{
			name:      "fractional paise fails validation",
			mutate:    func(in *domain.RecordPaymentCaptureInput) { in.Subtotal = decimal.RequireFromString("100.123") },
			errSubstr: "fractional paise",
		},
		{
			name:    "inconsistent breakdown sum vs total fails validation",
			mutate:  func(in *domain.RecordPaymentCaptureInput) { in.Total = decimal.NewFromInt(999) },
			wantErr: domain.ErrInconsistentBookingAmounts,
		},
		{
			name:    "payment amount mismatch fails validation",
			mutate:  func(in *domain.RecordPaymentCaptureInput) { in.PaymentAmount = decimal.NewFromInt(1000) },
			wantErr: domain.ErrInconsistentBookingAmounts,
		},
		{
			name: "positive discount returns ErrUnsupportedDiscountAllocation",
			mutate: func(in *domain.RecordPaymentCaptureInput) {
				in.Discount = decimal.NewFromInt(50)
				in.Total = decimal.NewFromInt(1009)
				in.PaymentAmount = decimal.NewFromInt(1009)
			},
			wantErr: domain.ErrUnsupportedDiscountAllocation,
		},
		{
			name: "missing tax account returns ErrTaxAccountNotConfigured",
			setup: func(env *financeTestEnv) {
				delete(env.accRepo.byCode, domainfinance.AccountCodeTaxPayable)
			},
			wantErr: domain.ErrTaxAccountNotConfigured,
		},
		{
			name: "inactive organizer payable account returns ErrFinanceAccountInactive",
			setup: func(env *financeTestEnv) {
				inactive, err := domainfinance.NewAccount(uuid.New(), domainfinance.AccountCodeOrganizerPayable, "Inactive", domainfinance.AccountTypeLiability, domainfinance.NormalBalanceCredit, domainfinance.CurrencyINR, false)
				require.NoError(t, err)
				env.accRepo.byCode[domainfinance.AccountCodeOrganizerPayable] = inactive
			},
			wantErr: domain.ErrFinanceAccountInactive,
		},
		{
			name: "RecordJournal failure propagates error",
			setup: func(env *financeTestEnv) {
				env.journalRepo.recordErr = errors.New("ledger write failed")
			},
			errSubstr: "ledger write failed",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newFinanceTestEnv(t)
			if tc.setup != nil {
				tc.setup(env)
			}
			in := validCapture()
			if tc.mutate != nil {
				tc.mutate(&in)
			}

			var txRepos domain.TransactionRepositories = env.txRepos
			if tc.nilTxRepos {
				txRepos = nil
			}

			j, err := env.uc.RecordPaymentCaptureWithinTx(ctx, txRepos, in)
			if tc.wantErr != nil {
				require.Error(t, err)
				assert.ErrorIs(t, err, tc.wantErr)
				return
			}
			if tc.errSubstr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.errSubstr)
				return
			}
			require.NoError(t, err)
			if tc.wantNilJour {
				assert.Nil(t, j)
			}
			if tc.check != nil {
				tc.check(t, env, j)
			}
		})
	}

	t.Run("RecordPaymentCapture wrapper propagates transaction failure", func(t *testing.T) {
		env := newFinanceTestEnv(t)
		env.txManager.txErr = errors.New("tx failed")
		_, err := env.uc.RecordPaymentCapture(ctx, validCapture())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "tx failed")
	})
}

func TestFinanceUsecase_RecordRefund(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	validRefund := func() domain.RecordRefundInput {
		return domain.RecordRefundInput{
			RefundID:          uuid.New(),
			RefundAmount:      decimal.NewFromInt(500),
			PaymentID:         uuid.New(),
			BookingID:         uuid.New(),
			EventID:           uuid.New(),
			OrganizerID:       uuid.New(),
			PlatformFeeRefund: decimal.NewFromInt(50),
			TaxRefund:         decimal.NewFromInt(9),
			Currency:          domainfinance.CurrencyINR,
			ProcessedAt:       now,
		}
	}

	tests := []struct {
		name        string
		mutate      func(in *domain.RecordRefundInput)
		setup       func(env *financeTestEnv)
		wantNilJour bool
		wantErr     error
		errSubstr   string
		check       func(t *testing.T, env *financeTestEnv, j *domainfinance.JournalTransaction)
	}{
		{
			name: "customer cancellation refund records balanced 4-leg journal",
			check: func(t *testing.T, env *financeTestEnv, j *domainfinance.JournalTransaction) {
				require.NotNil(t, j)
				assert.Equal(t, domainfinance.FinancialEventCustomerRefund, j.FinancialEventType())
				assert.Len(t, j.Entries(), 4)
				assertJournalBalanced(t, j, decimal.NewFromInt(500))
			},
		},
		{
			name: "event cancellation refund records EVENT_CANCELLATION_REFUND journal",
			mutate: func(in *domain.RecordRefundInput) {
				in.IsEventCancellation = true
			},
			check: func(t *testing.T, env *financeTestEnv, j *domainfinance.JournalTransaction) {
				require.NotNil(t, j)
				assert.Equal(t, domainfinance.FinancialEventEventCancellationRefund, j.FinancialEventType())
				assertJournalBalanced(t, j, decimal.NewFromInt(500))
			},
		},
		{
			name: "escrow refund records 2-leg ESCROW_REFUND journal",
			mutate: func(in *domain.RecordRefundInput) {
				in.IsEscrowRefund = true
				in.PlatformFeeRefund = decimal.Zero
				in.TaxRefund = decimal.Zero
				in.EventID = uuid.Nil
				in.OrganizerID = uuid.Nil
			},
			check: func(t *testing.T, env *financeTestEnv, j *domainfinance.JournalTransaction) {
				require.NotNil(t, j)
				assert.Equal(t, domainfinance.FinancialEventEscrowRefund, j.FinancialEventType())
				assert.Len(t, j.Entries(), 2)
				assertJournalBalanced(t, j, decimal.NewFromInt(500))
			},
		},
		{
			name: "zero refund amount bypasses journal creation",
			mutate: func(in *domain.RecordRefundInput) {
				in.RefundAmount = decimal.Zero
				in.PlatformFeeRefund = decimal.Zero
				in.TaxRefund = decimal.Zero
			},
			wantNilJour: true,
			check: func(t *testing.T, env *financeTestEnv, _ *domainfinance.JournalTransaction) {
				assert.Empty(t, env.journalRepo.recorded)
			},
		},
		{
			name:    "negative refund amount returns ErrInvalidRefundAmountInput",
			mutate:  func(in *domain.RecordRefundInput) { in.RefundAmount = decimal.NewFromInt(-10) },
			wantErr: domain.ErrInvalidRefundAmountInput,
		},
		{
			name: "platform fee + tax refund exceeding total refund returns ErrInvalidRefundAmountInput",
			mutate: func(in *domain.RecordRefundInput) {
				in.PlatformFeeRefund = decimal.NewFromInt(450)
				in.TaxRefund = decimal.NewFromInt(100)
			},
			wantErr: domain.ErrInvalidRefundAmountInput,
		},
		{
			name:    "unsupported currency returns ErrUnsupportedCurrency",
			mutate:  func(in *domain.RecordRefundInput) { in.Currency = "EUR" },
			wantErr: domainfinance.ErrUnsupportedCurrency,
		},
		{
			name:      "missing event ID for non-escrow refund fails validation",
			mutate:    func(in *domain.RecordRefundInput) { in.EventID = uuid.Nil },
			errSubstr: "event ID cannot be nil",
		},
		{
			name: "missing clearing account propagates ErrFinanceAccountNotFound",
			setup: func(env *financeTestEnv) {
				delete(env.accRepo.byCode, domainfinance.AccountCodeRazorpayClearing)
			},
			wantErr: domain.ErrFinanceAccountNotFound,
		},
		{
			name: "RecordJournal failure propagates error",
			setup: func(env *financeTestEnv) {
				env.journalRepo.recordErr = errors.New("refund journal write error")
			},
			errSubstr: "refund journal write error",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newFinanceTestEnv(t)
			if tc.setup != nil {
				tc.setup(env)
			}
			in := validRefund()
			if tc.mutate != nil {
				tc.mutate(&in)
			}

			j, err := env.uc.RecordRefundWithinTx(ctx, env.txRepos, in)
			if tc.wantErr != nil {
				require.Error(t, err)
				assert.ErrorIs(t, err, tc.wantErr)
				return
			}
			if tc.errSubstr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.errSubstr)
				return
			}
			require.NoError(t, err)
			if tc.wantNilJour {
				assert.Nil(t, j)
			}
			if tc.check != nil {
				tc.check(t, env, j)
			}
		})
	}
}

func TestFinanceUsecase_RecordEscrowCapture(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	validEscrow := func() domain.RecordEscrowCaptureInput {
		return domain.RecordEscrowCaptureInput{
			PaymentID:     uuid.New(),
			PaymentAmount: decimal.NewFromInt(750),
			BookingID:     uuid.New(),
			Currency:      domainfinance.CurrencyINR,
			CapturedAt:    now,
		}
	}

	t.Run("valid escrow capture records balanced 2-leg journal", func(t *testing.T) {
		env := newFinanceTestEnv(t)
		j, err := env.uc.RecordEscrowCapture(ctx, validEscrow())
		require.NoError(t, err)
		require.NotNil(t, j)
		assert.Equal(t, domainfinance.FinancialEventEscrowCapture, j.FinancialEventType())
		assert.Len(t, j.Entries(), 2)
		assertJournalBalanced(t, j, decimal.NewFromInt(750))
	})

	t.Run("zero escrow payment amount bypasses journal creation", func(t *testing.T) {
		env := newFinanceTestEnv(t)
		in := validEscrow()
		in.PaymentAmount = decimal.Zero
		j, err := env.uc.RecordEscrowCaptureWithinTx(ctx, env.txRepos, in)
		require.NoError(t, err)
		assert.Nil(t, j)
		assert.Empty(t, env.journalRepo.recorded)
	})

	t.Run("negative escrow payment amount fails validation", func(t *testing.T) {
		env := newFinanceTestEnv(t)
		in := validEscrow()
		in.PaymentAmount = decimal.NewFromInt(-10)
		_, err := env.uc.RecordEscrowCaptureWithinTx(ctx, env.txRepos, in)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "payment amount cannot be negative")
	})

	t.Run("inactive customer refund payable account returns ErrFinanceAccountInactive", func(t *testing.T) {
		env := newFinanceTestEnv(t)
		inactive, err := domainfinance.NewAccount(uuid.New(), domainfinance.AccountCodeCustomerRefundPayable, "Inactive", domainfinance.AccountTypeLiability, domainfinance.NormalBalanceCredit, domainfinance.CurrencyINR, false)
		require.NoError(t, err)
		env.accRepo.byCode[domainfinance.AccountCodeCustomerRefundPayable] = inactive

		_, err = env.uc.RecordEscrowCaptureWithinTx(ctx, env.txRepos, validEscrow())
		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrFinanceAccountInactive)
	})

	t.Run("RecordEscrowCapture wrapper propagates transaction failure", func(t *testing.T) {
		env := newFinanceTestEnv(t)
		env.txManager.txErr = errors.New("escrow tx failed")
		_, err := env.uc.RecordEscrowCapture(ctx, validEscrow())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "escrow tx failed")
	})
}
