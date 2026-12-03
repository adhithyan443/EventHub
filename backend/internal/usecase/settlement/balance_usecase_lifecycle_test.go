package settlement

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

type stubFinanceJournalRepo struct {
	domain.FinanceJournalRepository
	summary *domain.OrganizerSubledgerBalance
	events  []domain.EventSubledgerBalance
}

func (s *stubFinanceJournalRepo) GetOrganizerBalance(ctx context.Context, organizerID uuid.UUID) (*domain.OrganizerSubledgerBalance, error) {
	return s.summary, nil
}
func (s *stubFinanceJournalRepo) GetOrganizerEventBalances(ctx context.Context, organizerID uuid.UUID) ([]domain.EventSubledgerBalance, error) {
	return s.events, nil
}

type stubBalanceOrganizerRepo struct {
	domain.OrganizerRepository
	org *domain.Organizer
}

func (s *stubBalanceOrganizerRepo) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	return s.org, nil
}

type stubBalanceEventRepo struct {
	domain.EventRepository
	events []*domain.OrganizerEvent
}

func (s *stubBalanceEventRepo) FindByOrganizerID(organizerID uuid.UUID, page, limit int, status, search string) ([]*domain.OrganizerEvent, int64, error) {
	return s.events, int64(len(s.events)), nil
}

type stubBankAccountRepo struct {
	domain.OrganizerBankAccountRepository
}

func (s *stubBankAccountRepo) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerBankAccount, error) {
	return &domain.OrganizerBankAccount{
		ID:                 uuid.New(),
		OrganizerID:        organizerID,
		AccountNumberLast4: "1234",
	}, nil
}

type stubRefundRepo struct {
	domain.RefundRepository
}

func (s *stubRefundRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]domain.Refund, error) {
	return nil, nil
}

func TestOrganizerBalanceUsecase_LifecycleIntegration(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	userID := uuid.New()
	orgID := uuid.New()

	upcomingID := uuid.New()
	ongoingID := uuid.New()
	completedID := uuid.New()
	cancelledID := uuid.New()
	draftID := uuid.New()
	invalidScheduleID := uuid.New()

	strPtr := func(s string) *string { return &s }

	events := []*domain.OrganizerEvent{
		{
			ID:        upcomingID,
			Title:     "Upcoming Timed",
			Status:    domain.EventStatusPublished,
			EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			StartTime: strPtr("15:00:00"),
			EndTime:   strPtr("18:00:00"),
		},
		{
			ID:        ongoingID,
			Title:     "Ongoing Timed",
			Status:    domain.EventStatusPublished,
			EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
			StartTime: strPtr("10:00:00"),
			EndTime:   strPtr("16:00:00"),
		},
		{
			ID:        completedID,
			Title:     "Completed All-Day (IST midnight passed)",
			Status:    domain.EventStatusPublished,
			EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		},
		{
			ID:        cancelledID,
			Title:     "Cancelled Event",
			Status:    domain.EventStatusCancelled,
			EventDate: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		},
		{
			ID:        draftID,
			Title:     "Past Draft Event",
			Status:    domain.EventStatusDraft,
			EventDate: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		},
		{
			ID:        invalidScheduleID,
			Title:     "Invalid Schedule Published",
			Status:    domain.EventStatusPublished,
			EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			StartTime: strPtr("20:00:00"),
			EndTime:   strPtr("02:00:00"),
		},
	}

	uc, err := NewOrganizerBalanceUsecase(
		&stubFinanceJournalRepo{
			summary: &domain.OrganizerSubledgerBalance{
				GrossEarnings: decimal.NewFromInt(1000),
				NetPayable:    decimal.NewFromInt(1000),
			},
			events: []domain.EventSubledgerBalance{
				{EventID: completedID, GrossEarnings: decimal.NewFromInt(500), NetPayable: decimal.NewFromInt(500)},
				{EventID: invalidScheduleID, GrossEarnings: decimal.NewFromInt(500), NetPayable: decimal.NewFromInt(500)},
			},
		},
		&stubBalanceOrganizerRepo{org: &domain.Organizer{ID: orgID, UserID: userID, Status: "ACTIVE"}},
		&stubBalanceEventRepo{events: events},
		&stubBankAccountRepo{},
		&stubRefundRepo{},
		slog.Default(),
	)
	require.NoError(t, err)
	uc.SetAppLocation(istLoc)
	// 2026-12-01 12:00:00 IST
	uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, istLoc) })

	proj, err := uc.GetOrganizerBalanceProjection(context.Background(), userID)
	require.NoError(t, err)

	byID := make(map[uuid.UUID]domain.EventBalanceProjection)
	for _, eb := range proj.EventBalances {
		byID[eb.EventID] = eb
	}

	assert.Equal(t, domain.EventFinancialUpcoming, byID[upcomingID].Lifecycle)
	assert.Equal(t, domain.EventFinancialOngoing, byID[ongoingID].Lifecycle)
	assert.Equal(t, domain.EventFinancialCompleted, byID[completedID].Lifecycle)
	assert.True(t, byID[completedID].IsEligible)
	assert.Equal(t, domain.EventFinancialCancelled, byID[cancelledID].Lifecycle)

	// DRAFT never turns into COMPLETED or UPCOMING
	assert.Equal(t, domain.EventFinancialLifecycle(""), byID[draftID].Lifecycle)
	assert.False(t, byID[draftID].IsEligible)

	// Invalid schedule never becomes UPCOMING or COMPLETED-eligible
	assert.Equal(t, domain.EventFinancialLifecycle(""), byID[invalidScheduleID].Lifecycle)
	assert.False(t, byID[invalidScheduleID].IsEligible)
	assert.Contains(t, byID[invalidScheduleID].IneligibilityReasons, "INVALID_EVENT_SCHEDULE")
}
