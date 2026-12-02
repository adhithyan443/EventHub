package settlement

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	domainfinance "github.com/adhithyan443/EventHub/backend/internal/domain/finance"
	"github.com/adhithyan443/EventHub/backend/internal/service/payout"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type settlementTestStore struct {
	mu          sync.Mutex
	org         *domain.Organizer
	bankAccount *domain.OrganizerBankAccount
	events      []*domain.OrganizerEvent
	refunds     map[uuid.UUID][]domain.Refund
	settlements map[uuid.UUID]*domain.Settlement
	ledgerGross map[uuid.UUID]decimal.Decimal
	settledOut  map[uuid.UUID]decimal.Decimal
	accounts    map[string]*domainfinance.Account
	journals    map[string]*domainfinance.JournalTransaction

	organizerLocks atomic.Int64
	settlementLocks atomic.Int64
	txActive        atomic.Bool
}

func newSettlementTestStore(userID, orgID, eventID uuid.UUID, gross decimal.Decimal) *settlementTestStore {
	acc2010, _ := domainfinance.NewAccount(uuid.New(), domainfinance.AccountCodeOrganizerPayable, "Organizer Payable", domainfinance.AccountTypeLiability, domainfinance.NormalBalanceCredit, domainfinance.CurrencyINR, true)
	acc1010, _ := domainfinance.NewAccount(uuid.New(), domainfinance.AccountCodeRazorpayClearing, "Razorpay Clearing", domainfinance.AccountTypeAsset, domainfinance.NormalBalanceDebit, domainfinance.CurrencyINR, true)

	return &settlementTestStore{
		org: &domain.Organizer{ID: orgID, UserID: userID, Status: "ACTIVE"},
		bankAccount: &domain.OrganizerBankAccount{
			ID:                 uuid.New(),
			OrganizerID:        orgID,
			AccountNumberLast4: "4321",
			IFSCCode:           "HDFC0001234",
		},
		events: []*domain.OrganizerEvent{
			{
				ID:        eventID,
				Title:     "Completed Music Fest",
				Status:    domain.EventStatusPublished,
				EventDate: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
				IsAllDay:  true,
			},
		},
		refunds:     make(map[uuid.UUID][]domain.Refund),
		settlements: make(map[uuid.UUID]*domain.Settlement),
		ledgerGross: map[uuid.UUID]decimal.Decimal{eventID: gross},
		settledOut:  make(map[uuid.UUID]decimal.Decimal),
		accounts: map[string]*domainfinance.Account{
			domainfinance.AccountCodeOrganizerPayable: acc2010,
			domainfinance.AccountCodeRazorpayClearing: acc1010,
		},
		journals: make(map[string]*domainfinance.JournalTransaction),
	}
}

type settlementTestTxManager struct {
	store *settlementTestStore
}

func (m *settlementTestTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	m.store.mu.Lock()
	defer m.store.mu.Unlock()
	m.store.txActive.Store(true)
	defer m.store.txActive.Store(false)
	return fn(&settlementTestTxRepos{store: m.store})
}

type settlementTestTxRepos struct {
	domain.TransactionRepositories
	store *settlementTestStore
}

func (r *settlementTestTxRepos) OrganizerRepository() domain.OrganizerRepository {
	return &settlementTestOrgRepo{store: r.store, requireTx: true}
}
func (r *settlementTestTxRepos) OrganizerBankAccountRepository() domain.OrganizerBankAccountRepository {
	return &settlementTestBankRepo{store: r.store}
}
func (r *settlementTestTxRepos) FinanceJournalRepository() domain.FinanceJournalRepository {
	return &settlementTestJournalRepo{store: r.store}
}
func (r *settlementTestTxRepos) FinanceAccountRepository() domain.FinanceAccountRepository {
	return &settlementTestAccountRepo{store: r.store}
}
func (r *settlementTestTxRepos) EventRepository() domain.EventRepository {
	return &settlementTestEventRepo{store: r.store}
}
func (r *settlementTestTxRepos) RefundRepository() domain.RefundRepository {
	return &settlementTestRefundRepo{store: r.store}
}
func (r *settlementTestTxRepos) SettlementRepository() domain.SettlementRepository {
	return &settlementTestSettlementRepo{store: r.store}
}

type settlementTestOrgRepo struct {
	domain.OrganizerRepository
	store     *settlementTestStore
	requireTx bool
}

func (r *settlementTestOrgRepo) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	if r.store.org == nil || r.store.org.UserID != userID {
		return nil, domain.ErrOrganizerNotFound
	}
	cp := *r.store.org
	return &cp, nil
}
func (r *settlementTestOrgRepo) FindByIDForUpdate(id uuid.UUID) (*domain.Organizer, error) {
	if r.requireTx && !r.store.txActive.Load() {
		return nil, errors.New("FindByIDForUpdate called outside transaction")
	}
	r.store.organizerLocks.Add(1)
	if r.store.org == nil || r.store.org.ID != id {
		return nil, domain.ErrOrganizerNotFound
	}
	cp := *r.store.org
	return &cp, nil
}

type settlementTestBankRepo struct {
	domain.OrganizerBankAccountRepository
	store *settlementTestStore
	err   error
}

func (r *settlementTestBankRepo) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerBankAccount, error) {
	if r.err != nil {
		return nil, r.err
	}
	if r.store.bankAccount == nil || r.store.bankAccount.OrganizerID != organizerID {
		return nil, domain.ErrOrganizerBankAccountNotFound
	}
	cp := *r.store.bankAccount
	return &cp, nil
}

type settlementTestEventRepo struct {
	domain.EventRepository
	store *settlementTestStore
}

func (r *settlementTestEventRepo) FindByOrganizerID(organizerID uuid.UUID, page, limit int, status, search string) ([]*domain.OrganizerEvent, int64, error) {
	if limit <= 0 {
		limit = 10
	}
	if page < 1 {
		page = 1
	}
	total := int64(len(r.store.events))
	start := (page - 1) * limit
	if start >= len(r.store.events) {
		return nil, total, nil
	}
	end := start + limit
	if end > len(r.store.events) {
		end = len(r.store.events)
	}
	return r.store.events[start:end], total, nil
}

type settlementTestRefundRepo struct {
	domain.RefundRepository
	store *settlementTestStore
	err   error
}

func (r *settlementTestRefundRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]domain.Refund, error) {
	if r.err != nil {
		return nil, r.err
	}
	out := make([]domain.Refund, len(r.store.refunds[eventID]))
	copy(out, r.store.refunds[eventID])
	return out, nil
}

type settlementTestAccountRepo struct {
	domain.FinanceAccountRepository
	store *settlementTestStore
}

func (r *settlementTestAccountRepo) FindByCode(ctx context.Context, code string) (*domainfinance.Account, error) {
	acc, ok := r.store.accounts[code]
	if !ok {
		return nil, domain.ErrFinanceAccountNotFound
	}
	return acc, nil
}

type settlementTestJournalRepo struct {
	domain.FinanceJournalRepository
	store *settlementTestStore
}

func (r *settlementTestJournalRepo) RecordJournal(ctx context.Context, journal *domainfinance.JournalTransaction) (*domainfinance.JournalTransaction, error) {
	posted, err := domainfinance.ReconstituteJournalTransaction(
		journal.ID(),
		journal.TransactionType(),
		journal.FinancialEventType(),
		journal.SourceType(),
		journal.SourceID(),
		journal.IdempotencyKey(),
		journal.Currency(),
		journal.Description(),
		journal.Entries(),
		journal.ReversalReferenceID(),
		domainfinance.PostingStatusPosted,
		journal.CreatedAt(),
		&[]time.Time{journal.CreatedAt()}[0],
		false, nil, nil,
	)
	if err != nil {
		return nil, err
	}
	r.store.journals[journal.IdempotencyKey()] = posted
	for _, e := range journal.Entries() {
		if e.AccountID() == r.store.accounts[domainfinance.AccountCodeOrganizerPayable].ID() && e.EntryType() == domainfinance.EntryTypeDebit && e.EventID() != nil {
			r.store.settledOut[*e.EventID()] = r.store.settledOut[*e.EventID()].Add(e.Amount().Amount())
		}
	}
	return posted, nil
}

func (r *settlementTestJournalRepo) GetOrganizerBalance(ctx context.Context, organizerID uuid.UUID) (*domain.OrganizerSubledgerBalance, error) {
	gross := decimal.Zero
	refunded := decimal.Zero
	settled := decimal.Zero
	for evtID, g := range r.store.ledgerGross {
		gross = gross.Add(g)
		for _, rf := range r.store.refunds[evtID] {
			if rf.Status == domain.RefundStatusSuccess {
				refunded = refunded.Add(rf.Amount)
			}
		}
		settled = settled.Add(r.store.settledOut[evtID])
	}
	debits := refunded.Add(settled)
	return &domain.OrganizerSubledgerBalance{
		OrganizerID:     organizerID,
		GrossEarnings:   gross,
		RefundsDeducted: refunded,
		NetEarnings:     gross.Sub(refunded),
		SettledAmount:   settled,
		TotalCredits:    gross,
		TotalDebits:     debits,
		NetPayable:      gross.Sub(debits),
		Currency:        domainfinance.CurrencyINR,
	}, nil
}

func (r *settlementTestJournalRepo) GetOrganizerEventBalances(ctx context.Context, organizerID uuid.UUID) ([]domain.EventSubledgerBalance, error) {
	var out []domain.EventSubledgerBalance
	for evtID, g := range r.store.ledgerGross {
		refunded := decimal.Zero
		for _, rf := range r.store.refunds[evtID] {
			if rf.Status == domain.RefundStatusSuccess {
				refunded = refunded.Add(rf.Amount)
			}
		}
		settled := r.store.settledOut[evtID]
		debits := refunded.Add(settled)
		out = append(out, domain.EventSubledgerBalance{
			EventID:         evtID,
			OrganizerID:     organizerID,
			GrossEarnings:   g,
			RefundsDeducted: refunded,
			NetEarnings:     g.Sub(refunded),
			SettledAmount:   settled,
			TotalCredits:    g,
			TotalDebits:     debits,
			NetPayable:      g.Sub(debits),
			Currency:        domainfinance.CurrencyINR,
		})
	}
	return out, nil
}

type settlementTestSettlementRepo struct {
	domain.SettlementRepository
	store *settlementTestStore
	err   error
}

func (r *settlementTestSettlementRepo) Create(ctx context.Context, s *domain.Settlement) error {
	cp := *s
	r.store.settlements[s.ID] = &cp
	return nil
}
func (r *settlementTestSettlementRepo) Update(ctx context.Context, s *domain.Settlement) error {
	cp := *s
	r.store.settlements[s.ID] = &cp
	return nil
}
func (r *settlementTestSettlementRepo) FindByIDForUpdate(ctx context.Context, id uuid.UUID) (*domain.Settlement, error) {
	r.store.settlementLocks.Add(1)
	s, ok := r.store.settlements[id]
	if !ok {
		return nil, domain.ErrSettlementNotFound
	}
	cp := *s
	return &cp, nil
}
func (r *settlementTestSettlementRepo) GetInFlightSettlementAmount(ctx context.Context, organizerID uuid.UUID) (decimal.Decimal, error) {
	if r.err != nil {
		return decimal.Zero, r.err
	}
	sum := decimal.Zero
	for _, s := range r.store.settlements {
		if s.OrganizerID == organizerID && (s.Status == domain.SettlementStatusPending || s.Status == domain.SettlementStatusApproved || s.Status == domain.SettlementStatusProcessing) {
			sum = sum.Add(s.Amount)
		}
	}
	return sum, nil
}
func (r *settlementTestSettlementRepo) GetInFlightSettlementAmountForEvent(ctx context.Context, eventID uuid.UUID) (decimal.Decimal, error) {
	if r.err != nil {
		return decimal.Zero, r.err
	}
	sum := decimal.Zero
	for _, s := range r.store.settlements {
		if s.EventID != nil && *s.EventID == eventID && (s.Status == domain.SettlementStatusPending || s.Status == domain.SettlementStatusApproved || s.Status == domain.SettlementStatusProcessing) {
			sum = sum.Add(s.Amount)
		}
	}
	return sum, nil
}

// failingNonTxJournalRepo proves transactional settlement calls use tx repositories rather than non-tx repos.
type failingNonTxJournalRepo struct {
	domain.FinanceJournalRepository
}

func (f *failingNonTxJournalRepo) GetOrganizerBalance(ctx context.Context, organizerID uuid.UUID) (*domain.OrganizerSubledgerBalance, error) {
	return nil, errors.New("non-transactional journal repo must not be used during settlement tx")
}

func TestOrganizerBalanceUsecase_PaginationAndErrorPropagation(t *testing.T) {
	ctx := context.Background()
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	userID := uuid.New()
	orgID := uuid.New()
	firstEventID := uuid.New()

	store := newSettlementTestStore(userID, orgID, firstEventID, decimal.NewFromInt(1000))
	// Generate 255 completed events to ensure pagination fetches beyond a single 200-item page (and removes any 10k cap assumption).
	store.events = make([]*domain.OrganizerEvent, 255)
	for i := range 255 {
		id := uuid.New()
		if i == 254 {
			id = firstEventID
		}
		store.events[i] = &domain.OrganizerEvent{
			ID:        id,
			Title:     fmt.Sprintf("Event %d", i+1),
			Status:    domain.EventStatusPublished,
			EventDate: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		}
	}

	t.Run("paginates across multiple batches cleanly", func(t *testing.T) {
		uc, err := NewOrganizerBalanceUsecase(
			&settlementTestJournalRepo{store: store},
			&settlementTestOrgRepo{store: store},
			&settlementTestEventRepo{store: store},
			&settlementTestBankRepo{store: store},
			&settlementTestRefundRepo{store: store},
			slog.Default(),
		)
		require.NoError(t, err)
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, istLoc) })
		uc.SetSettlementRepository(&settlementTestSettlementRepo{store: store})

		proj, err := uc.GetOrganizerBalanceProjection(ctx, userID)
		require.NoError(t, err)
		assert.Len(t, proj.EventBalances, 255)
		assert.True(t, proj.AvailableBalance.Equal(decimal.NewFromInt(1000)))
	})

	t.Run("propagates refund query failure instead of returning zero hold", func(t *testing.T) {
		refundErr := errors.New("refunds db unavailable")
		uc, err := NewOrganizerBalanceUsecase(
			&settlementTestJournalRepo{store: store},
			&settlementTestOrgRepo{store: store},
			&settlementTestEventRepo{store: store},
			&settlementTestBankRepo{store: store},
			&settlementTestRefundRepo{store: store, err: refundErr},
			slog.Default(),
		)
		require.NoError(t, err)
		uc.SetSettlementRepository(&settlementTestSettlementRepo{store: store})

		_, err = uc.GetOrganizerBalanceProjection(ctx, userID)
		require.Error(t, err)
		assert.ErrorIs(t, err, refundErr)
	})

	t.Run("propagates settlement query failure instead of returning zero hold", func(t *testing.T) {
		settleErr := errors.New("settlements db unavailable")
		uc, err := NewOrganizerBalanceUsecase(
			&settlementTestJournalRepo{store: store},
			&settlementTestOrgRepo{store: store},
			&settlementTestEventRepo{store: store},
			&settlementTestBankRepo{store: store},
			&settlementTestRefundRepo{store: store},
			slog.Default(),
		)
		require.NoError(t, err)
		uc.SetSettlementRepository(&settlementTestSettlementRepo{store: store, err: settleErr})

		_, err = uc.GetOrganizerBalanceProjection(ctx, userID)
		require.Error(t, err)
		assert.ErrorIs(t, err, settleErr)
	})
}

func TestSettlementUsecase_ApproveValidationLocksAndConcurrency(t *testing.T) {
	ctx := context.Background()
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	fixedNow := time.Date(2026, 12, 1, 12, 0, 0, 0, istLoc)

	buildUsecase := func(store *settlementTestStore) (*SettlementUsecaseImpl, *OrganizerBalanceUsecase) {
		// BalanceUsecase intentionally has a failing non-tx journal repo to prove settlement operations read via tx.
		balUC, err := NewOrganizerBalanceUsecase(
			&failingNonTxJournalRepo{},
			&settlementTestOrgRepo{store: store},
			&settlementTestEventRepo{store: store},
			&settlementTestBankRepo{store: store},
			&settlementTestRefundRepo{store: store},
			slog.Default(),
		)
		require.NoError(t, err)
		balUC.SetAppLocation(istLoc)
		balUC.SetNowFunc(func() time.Time { return fixedNow })
		balUC.SetSettlementRepository(&settlementTestSettlementRepo{store: store})

		settleUC, err := NewSettlementUsecase(
			&settlementTestTxManager{store: store},
			&settlementTestSettlementRepo{store: store},
			&settlementTestOrgRepo{store: store},
			&settlementTestBankRepo{store: store},
			balUC,
			payout.NewMockPayoutProvider(),
			slog.Default(),
		)
		require.NoError(t, err)
		settleUC.SetNowFunc(func() time.Time { return fixedNow })
		return settleUC, balUC
	}

	t.Run("ApproveSettlement locks organizer and settlement inside tx and succeeds when balance remains valid", func(t *testing.T) {
		userID, orgID, eventID, adminID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
		store := newSettlementTestStore(userID, orgID, eventID, decimal.NewFromInt(1000))
		settleUC, _ := buildUsecase(store)

		reqSettle, err := settleUC.RequestSettlement(ctx, userID, decimal.NewFromInt(1000), &eventID)
		require.NoError(t, err)
		assert.Equal(t, domain.SettlementStatusPending, reqSettle.Status)
		assert.Equal(t, fixedNow.UTC(), reqSettle.CreatedAt)

		locksBefore := store.organizerLocks.Load()
		approved, err := settleUC.ApproveSettlement(ctx, adminID, reqSettle.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.SettlementStatusCompleted, approved.Status)
		assert.Equal(t, fixedNow.UTC(), *approved.ProcessedAt)
		assert.Greater(t, store.organizerLocks.Load(), locksBefore, "ApproveSettlement must lock organizer inside transaction")
	})

	t.Run("ApproveSettlement rejects stale request when an in-flight refund reduces available balance", func(t *testing.T) {
		userID, orgID, eventID, adminID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
		store := newSettlementTestStore(userID, orgID, eventID, decimal.NewFromInt(1000))
		settleUC, _ := buildUsecase(store)

		reqSettle, err := settleUC.RequestSettlement(ctx, userID, decimal.NewFromInt(1000), &eventID)
		require.NoError(t, err)

		// Customer initiates a partial cancellation refund after RequestSettlement
		store.refunds[eventID] = append(store.refunds[eventID], domain.Refund{
			ID:     uuid.New(),
			Amount: decimal.NewFromInt(300),
			Status: domain.RefundStatusPending,
		})

		_, err = settleUC.ApproveSettlement(ctx, adminID, reqSettle.ID)
		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrEventNotEligibleForSettlement)
		assert.Equal(t, domain.SettlementStatusPending, store.settlements[reqSettle.ID].Status)
	})

	t.Run("concurrent ApproveSettlement vs refund execution prevents overpayment", func(t *testing.T) {
		userID, orgID, eventID, adminID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
		store := newSettlementTestStore(userID, orgID, eventID, decimal.NewFromInt(1000))
		settleUC, _ := buildUsecase(store)

		reqSettle, err := settleUC.RequestSettlement(ctx, userID, decimal.NewFromInt(1000), &eventID)
		require.NoError(t, err)

		txMgr := &settlementTestTxManager{store: store}
		var wg sync.WaitGroup
		wg.Add(2)

		var approveErr error
		go func() {
			defer wg.Done()
			_, approveErr = settleUC.ApproveSettlement(ctx, adminID, reqSettle.ID)
		}()
		go func() {
			defer wg.Done()
			// Simulate concurrent customer cancellation refund committing inside tx
			_ = txMgr.WithinTransaction(func(tx domain.TransactionRepositories) error {
				_, _ = tx.OrganizerRepository().FindByIDForUpdate(orgID)
				store.refunds[eventID] = append(store.refunds[eventID], domain.Refund{
					ID:     uuid.New(),
					Amount: decimal.NewFromInt(400),
					Status: domain.RefundStatusSuccess,
				})
				return nil
			})
		}()
		wg.Wait()

		// Whichever won the lock: if refund ran first, ApproveSettlement MUST fail;
		// if ApproveSettlement ran first, only ONE payout completed and final status matches.
		if approveErr != nil {
			assert.ErrorIs(t, approveErr, domain.ErrInsufficientAvailableBalance)
			assert.Equal(t, domain.SettlementStatusPending, store.settlements[reqSettle.ID].Status)
		} else {
			assert.Equal(t, domain.SettlementStatusCompleted, store.settlements[reqSettle.ID].Status)
		}
	})
}
