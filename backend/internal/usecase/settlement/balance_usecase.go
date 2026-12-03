package settlement

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	domainfinance "github.com/adhithyan443/EventHub/backend/internal/domain/finance"
	appLogger "github.com/adhithyan443/EventHub/backend/internal/logger"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	ErrNilFinanceJournalRepository = errors.New("finance journal repository cannot be nil")
	ErrNilOrganizerRepository      = errors.New("organizer repository cannot be nil")
	ErrNilEventRepository          = errors.New("event repository cannot be nil")
	ErrNilOrganizerBankAccountRepo = errors.New("organizer bank account repository cannot be nil")
	ErrNilRefundRepository         = errors.New("refund repository cannot be nil")
	ErrInvalidUserID               = errors.New("invalid or empty user ID")
	ErrUnauthorizedOrganizer       = errors.New("organizer access required or account not active")
)

type OrganizerBalanceUsecase struct {
	journalRepo     domain.FinanceJournalRepository
	organizerRepo   domain.OrganizerRepository
	eventRepo       domain.EventRepository
	bankAccountRepo domain.OrganizerBankAccountRepository
	refundRepo      domain.RefundRepository
	settlementRepo  domain.SettlementRepository
	logger          *slog.Logger
	appLocation     *time.Location
	nowFunc         func() time.Time
}

func NewOrganizerBalanceUsecase(
	journalRepo domain.FinanceJournalRepository,
	organizerRepo domain.OrganizerRepository,
	eventRepo domain.EventRepository,
	bankAccountRepo domain.OrganizerBankAccountRepository,
	refundRepo domain.RefundRepository,
	logger *slog.Logger,
) (*OrganizerBalanceUsecase, error) {
	if journalRepo == nil {
		return nil, ErrNilFinanceJournalRepository
	}
	if organizerRepo == nil {
		return nil, ErrNilOrganizerRepository
	}
	if eventRepo == nil {
		return nil, ErrNilEventRepository
	}
	if bankAccountRepo == nil {
		return nil, ErrNilOrganizerBankAccountRepo
	}
	if refundRepo == nil {
		return nil, ErrNilRefundRepository
	}
	if logger == nil {
		logger = slog.Default()
	}
	defaultLoc, _ := domain.LoadEventLocation("")

	return &OrganizerBalanceUsecase{
		journalRepo:     journalRepo,
		organizerRepo:   organizerRepo,
		eventRepo:       eventRepo,
		bankAccountRepo: bankAccountRepo,
		refundRepo:      refundRepo,
		logger:          appLogger.WithContextRequestID(logger),
		appLocation:     defaultLoc,
	}, nil
}

func (u *OrganizerBalanceUsecase) SetAppLocation(loc *time.Location) {
	if loc != nil {
		u.appLocation = loc
	}
}

func (u *OrganizerBalanceUsecase) SetNowFunc(fn func() time.Time) {
	u.nowFunc = fn
}

func (u *OrganizerBalanceUsecase) appLoc() *time.Location {
	if u.appLocation != nil {
		return u.appLocation
	}
	defaultLoc, _ := domain.LoadEventLocation("")
	return defaultLoc
}

func (u *OrganizerBalanceUsecase) now() time.Time {
	if u.nowFunc != nil {
		return u.nowFunc()
	}
	return time.Now()
}

type TransactionalOrganizerBalanceUsecase interface {
	domain.OrganizerBalanceUsecase
	GetOrganizerBalanceProjectionWithinTx(
		ctx context.Context,
		tx domain.TransactionRepositories,
		userID uuid.UUID,
	) (*domain.OrganizerBalanceProjection, error)
	GetOrganizerBalanceProjectionExcludingWithinTx(
		ctx context.Context,
		tx domain.TransactionRepositories,
		userID uuid.UUID,
		excludeSettlement *domain.Settlement,
	) (*domain.OrganizerBalanceProjection, error)
}

type balanceProjectionDeps struct {
	journalRepo     domain.FinanceJournalRepository
	organizerRepo   domain.OrganizerRepository
	eventRepo       domain.EventRepository
	bankAccountRepo domain.OrganizerBankAccountRepository
	refundRepo      domain.RefundRepository
	settlementRepo  domain.SettlementRepository
}

func (u *OrganizerBalanceUsecase) SetSettlementRepository(repo domain.SettlementRepository) {
	u.settlementRepo = repo
}

func (u *OrganizerBalanceUsecase) GetOrganizerBalanceProjection(
	ctx context.Context,
	userID uuid.UUID,
) (*domain.OrganizerBalanceProjection, error) {
	deps := balanceProjectionDeps{
		journalRepo:     u.journalRepo,
		organizerRepo:   u.organizerRepo,
		eventRepo:       u.eventRepo,
		bankAccountRepo: u.bankAccountRepo,
		refundRepo:      u.refundRepo,
		settlementRepo:  u.settlementRepo,
	}
	return u.projectOrganizerBalance(ctx, deps, userID, nil)
}

// GetOrganizerBalanceProjectionWithinTx projects the organizer's financial balance using
// repositories bound to the caller's active database transaction.
func (u *OrganizerBalanceUsecase) GetOrganizerBalanceProjectionWithinTx(
	ctx context.Context,
	tx domain.TransactionRepositories,
	userID uuid.UUID,
) (*domain.OrganizerBalanceProjection, error) {
	return u.GetOrganizerBalanceProjectionExcludingWithinTx(ctx, tx, userID, nil)
}

// GetOrganizerBalanceProjectionExcludingWithinTx projects the organizer's financial balance
// inside the caller's transaction while optionally excluding an already-counted in-flight settlement.
func (u *OrganizerBalanceUsecase) GetOrganizerBalanceProjectionExcludingWithinTx(
	ctx context.Context,
	tx domain.TransactionRepositories,
	userID uuid.UUID,
	excludeSettlement *domain.Settlement,
) (*domain.OrganizerBalanceProjection, error) {
	if tx == nil {
		return nil, errors.New("transaction repositories cannot be nil")
	}
	deps := balanceProjectionDeps{
		journalRepo:     tx.FinanceJournalRepository(),
		organizerRepo:   tx.OrganizerRepository(),
		eventRepo:       tx.EventRepository(),
		bankAccountRepo: tx.OrganizerBankAccountRepository(),
		refundRepo:      tx.RefundRepository(),
		settlementRepo:  tx.SettlementRepository(),
	}
	if deps.journalRepo == nil || deps.organizerRepo == nil || deps.eventRepo == nil ||
		deps.bankAccountRepo == nil || deps.refundRepo == nil || deps.settlementRepo == nil {
		return nil, errors.New("all balance repositories must be bound to transaction")
	}
	return u.projectOrganizerBalance(ctx, deps, userID, excludeSettlement)
}

func (u *OrganizerBalanceUsecase) projectOrganizerBalance(
	ctx context.Context,
	deps balanceProjectionDeps,
	userID uuid.UUID,
	excludeSettlement *domain.Settlement,
) (*domain.OrganizerBalanceProjection, error) {
	if userID == uuid.Nil {
		return nil, ErrInvalidUserID
	}

	// Step 1: Look up authenticated organizer profile
	organizer, err := deps.organizerRepo.FindByUserID(userID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerNotFound) {
			u.logger.WarnContext(ctx, "organizer balance access denied: organizer profile not found",
				slog.String("user_id", userID.String()),
			)
			return nil, ErrUnauthorizedOrganizer
		}
		u.logger.ErrorContext(ctx, "failed to lookup organizer by user ID",
			slog.String("user_id", userID.String()),
			slog.Any("error", err),
		)
		return nil, err
	}

	status := strings.ToUpper(strings.TrimSpace(organizer.Status))
	isOrganizerApproved := (status == "ACTIVE" || status == "APPROVED")

	// Step 2: Check for configured active bank account (never log full account number)
	hasActiveBankAccount := false
	bankAccount, bankErr := deps.bankAccountRepo.FindByOrganizerID(organizer.ID)
	if bankErr == nil && bankAccount != nil && strings.TrimSpace(bankAccount.AccountNumberLast4) != "" {
		hasActiveBankAccount = true
	} else if bankErr != nil && !errors.Is(bankErr, domain.ErrOrganizerBankAccountNotFound) {
		u.logger.ErrorContext(ctx, "failed to query organizer bank account",
			slog.String("organizer_id", organizer.ID.String()),
			slog.Any("error", bankErr),
		)
		return nil, fmt.Errorf("failed to query organizer bank account: %w", bankErr)
	}

	// Step 3: Query aggregate posted ledger balance for Account 2010 (Organizer Payable)
	subledger, err := deps.journalRepo.GetOrganizerBalance(ctx, organizer.ID)
	if err != nil {
		u.logger.ErrorContext(ctx, "failed to query organizer subledger balance",
			slog.String("organizer_id", organizer.ID.String()),
			slog.Any("error", err),
		)
		return nil, fmt.Errorf("failed to query ledger balance: %w", err)
	}

	// Step 4: Query event-level subledger balances from posted ledger entries
	eventSubledgerList, err := deps.journalRepo.GetOrganizerEventBalances(ctx, organizer.ID)
	if err != nil {
		u.logger.ErrorContext(ctx, "failed to query organizer event balances",
			slog.String("organizer_id", organizer.ID.String()),
			slog.Any("error", err),
		)
		return nil, fmt.Errorf("failed to query event ledger balances: %w", err)
	}

	eventSubledgerMap := make(map[uuid.UUID]domain.EventSubledgerBalance, len(eventSubledgerList))
	for _, eb := range eventSubledgerList {
		eventSubledgerMap[eb.EventID] = eb
	}

	// Step 5: Query all organizer events via bounded pagination so high-volume organizers are never truncated.
	const eventPageLimit = 200
	var organizerEvents []*domain.OrganizerEvent
	for page := 1; ; page++ {
		batch, totalEvents, err := deps.eventRepo.FindByOrganizerID(organizer.ID, page, eventPageLimit, "", "")
		if err != nil {
			u.logger.ErrorContext(ctx, "failed to query organizer events for balance projection",
				slog.String("organizer_id", organizer.ID.String()),
				slog.Int("page", page),
				slog.Any("error", err),
			)
			return nil, fmt.Errorf("failed to query organizer events: %w", err)
		}
		if len(batch) == 0 {
			break
		}
		organizerEvents = append(organizerEvents, batch...)
		if int64(len(organizerEvents)) >= totalEvents || len(batch) < eventPageLimit {
			break
		}
	}

	var excludedInFlightAmount decimal.Decimal
	var excludedInFlightEventID *uuid.UUID
	if excludeSettlement != nil &&
		excludeSettlement.OrganizerID == organizer.ID &&
		(excludeSettlement.Status == domain.SettlementStatusPending ||
			excludeSettlement.Status == domain.SettlementStatusApproved ||
			excludeSettlement.Status == domain.SettlementStatusProcessing) {
		excludedInFlightAmount = excludeSettlement.Amount
		if excludeSettlement.EventID != nil && *excludeSettlement.EventID != uuid.Nil {
			evtID := *excludeSettlement.EventID
			excludedInFlightEventID = &evtID
		}
	}

	now := u.now()
	loc := u.appLoc()
	eventProjections := make([]domain.EventBalanceProjection, 0, len(organizerEvents))
	seenEvents := make(map[uuid.UUID]bool, len(organizerEvents))

	for _, event := range organizerEvents {
		seenEvents[event.ID] = true

		// Determine event lifecycle via canonical domain resolver
		var lifecycle domain.EventFinancialLifecycle
		var scheduleInvalid bool
		if strings.EqualFold(event.Status, domain.EventStatusCancelled) {
			lifecycle = domain.EventFinancialCancelled
		} else if strings.EqualFold(event.Status, domain.EventStatusDraft) {
			lifecycle = ""
		} else {
			sched, schedErr := domain.ScheduleFromTimeStrings(event.EventDate, event.StartTime, event.EndTime, event.IsAllDay)
			if schedErr != nil {
				u.logger.WarnContext(ctx, "balance_projection_invalid_schedule_format",
					slog.String("event_id", event.ID.String()),
					slog.Any("error", schedErr),
				)
				scheduleInvalid = true
			} else {
				resolved, lcErr := domain.ResolveEventLifecycle(event.Status, sched, now, loc)
				if lcErr != nil {
					u.logger.WarnContext(ctx, "balance_projection_lifecycle_resolution_failed",
						slog.String("event_id", event.ID.String()),
						slog.String("status", event.Status),
						slog.Any("error", lcErr),
					)
					scheduleInvalid = true
				} else {
					lifecycle = domain.EventFinancialLifecycle(resolved)
				}
			}
		}

		// Pending refund protection: query in-flight refunds (PENDING or PROCESSING)
		inFlightHold, hasInFlightRefunds, rErr := u.inspectInFlightRefundHold(ctx, deps.refundRepo, event.ID)
		if rErr != nil {
			return nil, rErr
		}

		// Retrieve ledger subledger numbers for this event (defaults to 0 if no tickets sold)
		sub := eventSubledgerMap[event.ID]
		grossEarnings := sub.GrossEarnings
		refundsDeducted := sub.RefundsDeducted
		netPayable := sub.NetPayable

		var availableBalance decimal.Decimal = decimal.Zero
		var pendingBalance decimal.Decimal = decimal.Zero
		var ineligibilityReasons []string
		isEligible := false

		switch lifecycle {
		case domain.EventFinancialCancelled:
			// Event cancelled: funds cannot be settled while refunds remain in-flight or unposted
			if netPayable.IsPositive() {
				pendingBalance = netPayable
			}
			ineligibilityReasons = append(ineligibilityReasons, "EVENT_CANCELLED")
			if hasInFlightRefunds {
				ineligibilityReasons = append(ineligibilityReasons, "IN_FLIGHT_REFUNDS_PENDING")
			}

		case domain.EventFinancialUpcoming, domain.EventFinancialOngoing:
			// In-progress or upcoming: ticket revenues remain pending until conclusion
			if netPayable.IsPositive() {
				pendingBalance = netPayable
			}
			ineligibilityReasons = append(ineligibilityReasons, "EVENT_NOT_COMPLETED")
			if hasInFlightRefunds {
				ineligibilityReasons = append(ineligibilityReasons, "IN_FLIGHT_REFUNDS_PENDING")
			}

		case domain.EventFinancialCompleted:
			var compErr error
			availableBalance, pendingBalance, isEligible, ineligibilityReasons, compErr = u.evaluateCompletedEventBalance(
				ctx, deps.settlementRepo, event.ID, netPayable, inFlightHold, hasInFlightRefunds, excludedInFlightEventID, excludedInFlightAmount,
			)
			if compErr != nil {
				return nil, compErr
			}

		default:
			if netPayable.IsPositive() {
				pendingBalance = netPayable
			}
			if scheduleInvalid {
				ineligibilityReasons = append(ineligibilityReasons, "INVALID_EVENT_SCHEDULE")
			} else {
				ineligibilityReasons = append(ineligibilityReasons, "EVENT_NOT_PUBLISHED")
			}
		}

		eventProjections = append(eventProjections, domain.EventBalanceProjection{
			EventID:              event.ID,
			EventTitle:           event.Title,
			Lifecycle:            lifecycle,
			GrossEarnings:        grossEarnings,
			RefundsDeducted:      refundsDeducted,
			NetPayable:           netPayable,
			InFlightRefundHold:   inFlightHold,
			AvailableBalance:     availableBalance,
			PendingBalance:       pendingBalance,
			Currency:             domainfinance.CurrencyINR,
			IsEligible:           isEligible,
			IneligibilityReasons: ineligibilityReasons,
		})
	}

	// Safety check: include any events that have posted ledger balances but were not in the event listing
	for _, eb := range eventSubledgerList {
		if !seenEvents[eb.EventID] {
			inFlightHold, hasInFlightRefunds, rErr := u.inspectInFlightRefundHold(ctx, deps.refundRepo, eb.EventID)
			if rErr != nil {
				return nil, rErr
			}
			avail, pending, isEligible, reasons, compErr := u.evaluateCompletedEventBalance(
				ctx, deps.settlementRepo, eb.EventID, eb.NetPayable, inFlightHold, hasInFlightRefunds, excludedInFlightEventID, excludedInFlightAmount,
			)
			if compErr != nil {
				return nil, compErr
			}
			eventProjections = append(eventProjections, domain.EventBalanceProjection{
				EventID:              eb.EventID,
				EventTitle:           "Archived Event",
				Lifecycle:            domain.EventFinancialCompleted,
				GrossEarnings:        eb.GrossEarnings,
				RefundsDeducted:      eb.RefundsDeducted,
				NetPayable:           eb.NetPayable,
				InFlightRefundHold:   inFlightHold,
				AvailableBalance:     avail,
				PendingBalance:       pending,
				Currency:             domainfinance.CurrencyINR,
				IsEligible:           isEligible,
				IneligibilityReasons: reasons,
			})
		}
	}

	// Step 6: Compute Organizer-level totals from event projections & ledger
	var totalInFlightHold decimal.Decimal = decimal.Zero
	var totalPendingBalance decimal.Decimal = decimal.Zero
	var totalAvailBeforeSettlementHold decimal.Decimal = decimal.Zero

	for _, ep := range eventProjections {
		totalInFlightHold = totalInFlightHold.Add(ep.InFlightRefundHold)
		totalPendingBalance = totalPendingBalance.Add(ep.PendingBalance)
		if ep.Lifecycle == domain.EventFinancialCompleted {
			availBefore := ep.NetPayable.Sub(ep.InFlightRefundHold)
			if availBefore.IsPositive() {
				totalAvailBeforeSettlementHold = totalAvailBeforeSettlementHold.Add(availBefore)
			}
		}
	}

	// If there were ledger-level funds not linked to any event, attribute them to available/pending
	// based on net payable
	if subledger.NetPayable.GreaterThan(totalAvailBeforeSettlementHold.Add(totalPendingBalance)) {
		diff := subledger.NetPayable.Sub(totalAvailBeforeSettlementHold.Add(totalPendingBalance))
		totalAvailBeforeSettlementHold = totalAvailBeforeSettlementHold.Add(diff)
	}

	var inFlightSettlementHold decimal.Decimal = decimal.Zero
	if deps.settlementRepo != nil {
		var settleErr error
		inFlightSettlementHold, settleErr = deps.settlementRepo.GetInFlightSettlementAmount(ctx, organizer.ID)
		if settleErr != nil {
			u.logger.ErrorContext(ctx, "failed to query organizer in-flight settlements",
				slog.String("organizer_id", organizer.ID.String()),
				slog.Any("error", settleErr),
			)
			return nil, fmt.Errorf("failed to query in-flight settlements for organizer %s: %w", organizer.ID, settleErr)
		}
	}
	if excludedInFlightAmount.IsPositive() {
		inFlightSettlementHold = inFlightSettlementHold.Sub(excludedInFlightAmount)
		if inFlightSettlementHold.IsNegative() {
			inFlightSettlementHold = decimal.Zero
		}
	}
	totalAvailableBalance := totalAvailBeforeSettlementHold.Sub(inFlightSettlementHold)
	if totalAvailableBalance.IsNegative() {
		totalAvailableBalance = decimal.Zero
	}

	// Cap total available balance by aggregate posted subledger net payable
	maxPossibleAvailable := subledger.NetPayable.Sub(totalPendingBalance).Sub(inFlightSettlementHold)
	if maxPossibleAvailable.IsNegative() {
		maxPossibleAvailable = decimal.Zero
	}
	if totalAvailableBalance.GreaterThan(maxPossibleAvailable) {
		totalAvailableBalance = maxPossibleAvailable
	}

	for i := range eventProjections {
		if eventProjections[i].AvailableBalance.GreaterThan(totalAvailableBalance) {
			eventProjections[i].AvailableBalance = totalAvailableBalance
		}
	}

	// Step 7: Evaluate overall organizer settlement eligibility
	var overallEligibility domain.SettlementEligibilityStatus
	var overallReasons []string

	if !isOrganizerApproved {
		overallReasons = append(overallReasons, "ORGANIZER_ACCOUNT_NOT_APPROVED")
	}
	if !hasActiveBankAccount {
		overallReasons = append(overallReasons, "NO_ACTIVE_BANK_ACCOUNT")
	}
	if totalInFlightHold.IsPositive() {
		overallReasons = append(overallReasons, "IN_FLIGHT_REFUNDS_PENDING")
	}

	if !isOrganizerApproved || !hasActiveBankAccount {
		overallEligibility = domain.SettlementIneligible
	} else if totalAvailableBalance.IsPositive() {
		if totalPendingBalance.IsPositive() {
			overallEligibility = domain.SettlementPartiallyEligible
		} else {
			overallEligibility = domain.SettlementEligible
		}
	} else {
		overallEligibility = domain.SettlementIneligible
		if len(overallReasons) == 0 {
			overallReasons = append(overallReasons, "NO_AVAILABLE_BALANCE")
		}
	}

	u.logger.InfoContext(ctx, "organizer_balance_projected",
		slog.String("organizer_id", organizer.ID.String()),
		slog.String("payable", subledger.NetPayable.String()),
		slog.String("available", totalAvailableBalance.String()),
		slog.String("pending", totalPendingBalance.String()),
		slog.String("eligibility_status", string(overallEligibility)),
	)

	return &domain.OrganizerBalanceProjection{
		OrganizerID:            organizer.ID,
		Currency:               domainfinance.CurrencyINR,
		GrossEarnings:          subledger.GrossEarnings,
		RefundsDeducted:        subledger.RefundsDeducted,
		NetEarnings:            subledger.NetEarnings,
		OrganizerPayable:       subledger.NetPayable,
		SettledAmount:          subledger.SettledAmount,
		InFlightRefundHold:     totalInFlightHold,
		InFlightSettlementHold: inFlightSettlementHold,
		PendingBalance:         totalPendingBalance,
		AvailableBalance:       totalAvailableBalance,
		EligibilityStatus:      overallEligibility,
		EligibilityReasons:     overallReasons,
		HasActiveBankAccount:   hasActiveBankAccount,
		EventBalances:          eventProjections,
	}, nil
}

func (u *OrganizerBalanceUsecase) inspectInFlightRefundHold(
	ctx context.Context,
	refundRepo domain.RefundRepository,
	eventID uuid.UUID,
) (decimal.Decimal, bool, error) {
	refunds, err := refundRepo.FindByEventID(ctx, eventID)
	if err != nil {
		u.logger.ErrorContext(ctx, "failed to inspect refunds for in-flight protection",
			slog.String("event_id", eventID.String()),
			slog.Any("error", err),
		)
		return decimal.Zero, false, fmt.Errorf("failed to inspect refunds for event %s: %w", eventID, err)
	}
	inFlightHold := decimal.Zero
	hasInFlight := false
	for _, r := range refunds {
		if r.Status == domain.RefundStatusPending || r.Status == domain.RefundStatusProcessing {
			inFlightHold = inFlightHold.Add(r.Amount)
			hasInFlight = true
		}
	}
	return inFlightHold, hasInFlight, nil
}

func (u *OrganizerBalanceUsecase) evaluateCompletedEventBalance(
	ctx context.Context,
	settlementRepo domain.SettlementRepository,
	eventID uuid.UUID,
	netPayable decimal.Decimal,
	inFlightHold decimal.Decimal,
	hasInFlightRefunds bool,
	excludedInFlightEventID *uuid.UUID,
	excludedInFlightAmount decimal.Decimal,
) (decimal.Decimal, decimal.Decimal, bool, []string, error) {
	availBeforeSettlement := netPayable.Sub(inFlightHold)
	if availBeforeSettlement.IsNegative() {
		availBeforeSettlement = decimal.Zero
	}
	inFlightEvt := decimal.Zero
	if settlementRepo != nil {
		var err error
		inFlightEvt, err = settlementRepo.GetInFlightSettlementAmountForEvent(ctx, eventID)
		if err != nil {
			u.logger.ErrorContext(ctx, "failed to query in-flight settlements for event",
				slog.String("event_id", eventID.String()),
				slog.Any("error", err),
			)
			return decimal.Zero, decimal.Zero, false, nil, fmt.Errorf("failed to query in-flight settlements for event %s: %w", eventID, err)
		}
	}
	if excludedInFlightEventID != nil && *excludedInFlightEventID == eventID {
		inFlightEvt = inFlightEvt.Sub(excludedInFlightAmount)
		if inFlightEvt.IsNegative() {
			inFlightEvt = decimal.Zero
		}
	}
	availableBalance := availBeforeSettlement.Sub(inFlightEvt)
	if availableBalance.IsNegative() {
		availableBalance = decimal.Zero
	}

	var reasons []string
	if hasInFlightRefunds {
		reasons = append(reasons, "IN_FLIGHT_REFUNDS_PENDING")
	}

	isEligible := false
	if availableBalance.IsPositive() && !hasInFlightRefunds {
		isEligible = true
	} else if availableBalance.IsZero() && len(reasons) == 0 {
		reasons = append(reasons, "NO_AVAILABLE_BALANCE")
	}

	return availableBalance, inFlightHold, isEligible, reasons, nil
}

var _ domain.OrganizerBalanceUsecase = (*OrganizerBalanceUsecase)(nil)
var _ TransactionalOrganizerBalanceUsecase = (*OrganizerBalanceUsecase)(nil)
