package repository

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type sqlRecorderLogger struct {
	queries *[]string
}

func (l *sqlRecorderLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface { return l }
func (l *sqlRecorderLogger) Info(ctx context.Context, msg string, data ...interface{}) {
}
func (l *sqlRecorderLogger) Warn(ctx context.Context, msg string, data ...interface{}) {
}
func (l *sqlRecorderLogger) Error(ctx context.Context, msg string, data ...interface{}) {
}
func (l *sqlRecorderLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if fc != nil {
		sql, _ := fc()
		if sql != "" {
			*l.queries = append(*l.queries, sql)
		}
	}
}

func openSQLRecordingDryRunDB(t *testing.T) (*gorm.DB, *[]string) {
	t.Helper()

	var queries []string
	db, err := gorm.Open(postgres.New(postgres.Config{
		Conn: &dummyConnPool{},
	}), &gorm.Config{
		DryRun: true,
		Logger: &sqlRecorderLogger{queries: &queries},
	})
	if err != nil {
		t.Skipf("skipping SQL generation test due to dialector initialization: %v", err)
		return nil, nil
	}

	return db, &queries
}

func TestGetBookingStatsByEventID_SQLContract(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	repo := NewBookingRepository(db, slog.Default())
	eventID := uuid.New()

	_, err := repo.GetBookingStatsByEventID(context.Background(), eventID)
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
	require.Len(t, *queries, 1)

	sql := (*queries)[0]

	// Must ignore soft-deleted bookings.
	assert.Contains(t, sql, "b.deleted_at IS NULL")

	// Must require CONFIRMED or PARTIALLY_CANCELLED plus authoritative paid payment.
	assert.Contains(t, sql, "b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')")
	assert.Contains(t, sql, "p_paid.status = 'SUCCESS'")
	assert.Contains(t, sql, "p_paid.paid_at IS NOT NULL")

	// Partial cancellation and incomplete ticket record protection:
	// when tickets exist, count strictly VALID or USED rows; never fall back for PARTIALLY_CANCELLED or refunded bookings.
	assert.Contains(t, sql, "EXISTS (SELECT 1 FROM tickets t WHERE t.booking_id = b.id)")
	assert.Contains(t, sql, "t.status IN ('VALID', 'USED')")
	assert.Contains(t, sql, "b.status = 'PARTIALLY_CANCELLED'")
	assert.Contains(t, sql, "EXISTS (SELECT 1 FROM refunds r WHERE r.booking_id = b.id AND r.status = 'SUCCESS')")

	// Multiple successful payment attempts must use single primary capture per booking.
	assert.Contains(t, sql, "ORDER BY p.paid_at DESC NULLS LAST, p.created_at DESC, p.id DESC")
	assert.Contains(t, sql, "LIMIT 1")

	// Gross captured and eligible refunded totals must be queried in distinct columns,
	// with refunds scoped strictly to the primary SUCCESS payment and REFUND_REQUIRED tracked separately.
	assert.Contains(t, sql, "AS gross_captured_revenue")
	assert.Contains(t, sql, "AS total_refunded_amount")
	assert.Contains(t, sql, "r.payment_id = (")
	assert.Contains(t, sql, "AS exceptional_captured_amount")
	assert.Contains(t, sql, "AS exceptional_refunded_amount")
	assert.Contains(t, sql, "p.status = 'REFUND_REQUIRED'")
}

func TestGetConfirmedSoldByTicketTypeByEventID_SQLContract(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	repo := NewBookingRepository(db, slog.Default())
	eventID := uuid.New()

	_, err := repo.GetConfirmedSoldByTicketTypeByEventID(context.Background(), eventID)
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
	require.Len(t, *queries, 1)

	sql := (*queries)[0]
	assert.Contains(t, sql, "t.status IN ('VALID', 'USED')")
	assert.Contains(t, sql, "b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')")
	assert.Contains(t, sql, "b.status = 'CONFIRMED'")
	assert.Contains(t, sql, "NOT EXISTS (SELECT 1 FROM tickets t WHERE t.booking_id = b.id)")
	assert.Contains(t, sql, "NOT EXISTS (SELECT 1 FROM refunds r WHERE r.booking_id = b.id AND r.status = 'SUCCESS')")
	assert.Contains(t, sql, "p_paid.status = 'SUCCESS'")
	assert.Contains(t, sql, "p_paid.paid_at IS NOT NULL")
}

func TestEventRepositoryFindByOrganizerID_UsesConfirmedTicketsSQL(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	repo := NewEventRepository(db, slog.Default())
	organizerID := uuid.New()

	_, _, err := repo.FindByOrganizerID(organizerID, 1, 10, "", "")
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
	require.GreaterOrEqual(t, len(*queries), 2)

	listSQL := (*queries)[1]
	assert.Contains(t, listSQL, "AS tickets_sold")
	assert.Contains(t, listSQL, "b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')")
	assert.Contains(t, listSQL, "t.status IN ('VALID', 'USED')")
	assert.Contains(t, listSQL, "p_paid.status = 'SUCCESS'")
	assert.Contains(t, listSQL, "p_paid.paid_at IS NOT NULL")
	// Extract only the tickets_sold column expression and verify it uses bookings, not ticket_types subtraction.
	soldStart := strings.Index(listSQL, "AS tickets_available,")
	soldEnd := strings.Index(listSQL, "AS tickets_sold,")
	require.Greater(t, soldStart, -1)
	require.Greater(t, soldEnd, soldStart)
	ticketsSoldExpr := listSQL[soldStart:soldEnd]
	assert.NotContains(t, ticketsSoldExpr, "SUM(tt.total_quantity)")
	assert.NotContains(t, ticketsSoldExpr, "SUM(tt.available_quantity)")
	assert.Contains(t, ticketsSoldExpr, "FROM bookings b")
}

func TestPaymentRepositoryOrganizerSummaries_SQLContract(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	repo := NewPaymentRepository(db, slog.Default())
	organizerID := uuid.New()
	eventID := uuid.New()

	_, err := repo.GetOrganizerEventPaymentSummaries(context.Background(), domain.OrganizerPaymentFilter{
		OrganizerID: organizerID,
		EventID:     &eventID,
		Page:        1,
		Limit:       20,
	})
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
	require.NotEmpty(t, *queries)

	joinedSQL := strings.Join(*queries, "\n---\n")

	// Soft-deleted bookings excluded.
	assert.Contains(t, joinedSQL, "b.deleted_at IS NULL")

	// Partially cancelled bookings included in tickets_sold and completed payments.
	assert.Contains(t, joinedSQL, "b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')")

	// Gross captured revenue uses single primary captured payment per booking (no double counting multiple attempts).
	assert.Contains(t, joinedSQL, "p_primary.paid_at IS NOT NULL")
	assert.Contains(t, joinedSQL, "ORDER BY p_primary.paid_at DESC NULLS LAST, p_primary.created_at DESC, p_primary.id DESC")

	// Incomplete ticket records / partial cancellations never inflate via SUM(bi.quantity).
	assert.Contains(t, joinedSQL, "EXISTS (SELECT 1 FROM tickets t WHERE t.booking_id = b.id)")
	assert.Contains(t, joinedSQL, "t.status IN ('VALID', 'USED')")
	assert.Contains(t, joinedSQL, "OR EXISTS (SELECT 1 FROM refunds r WHERE r.booking_id = b.id AND r.status = 'SUCCESS')")

	// Eligible refunds must be scoped to primaryCapturedPaymentCondition; REFUND_REQUIRED tracked separately.
	assert.Contains(t, joinedSQL, "AS exceptional_captured_amount")
	assert.Contains(t, joinedSQL, "AS exceptional_refunded_amount")
	assert.Contains(t, joinedSQL, "p.status = 'REFUND_REQUIRED' AND p.paid_at IS NOT NULL")
}

func TestOrganizerAndAdminBookingStats_AlignedSQLContract(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	repo := NewBookingRepository(db, slog.Default())
	orgID := uuid.New()
	eventID := uuid.New()

	_, err := repo.GetOrganizerBookingStats(context.Background(), domain.OrganizerBookingFilter{
		OrganizerID: orgID,
		EventID:     &eventID,
	})
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)

	_, err = repo.GetAdminBookingStats(context.Background(), domain.AdminBookingFilter{
		EventID: &eventID,
	})
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)

	require.GreaterOrEqual(t, len(*queries), 2)
	for _, sql := range *queries {
		assert.Contains(t, sql, "b.deleted_at IS NULL")
		assert.Contains(t, sql, "b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')")
		assert.Contains(t, sql, "t.status IN ('VALID', 'USED')")
		assert.Contains(t, sql, "p_paid.status = 'SUCCESS'")
		assert.Contains(t, sql, "r.payment_id = (")
	}
}

func TestEventRepositoryFindAllEvents_UsesConfirmedTicketsSQL(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	repo := NewEventRepository(db, slog.Default())
	_, _, err := repo.FindAllEvents(domain.AdminEventFilter{Page: 1, Limit: 10})
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
	require.GreaterOrEqual(t, len(*queries), 2)

	listSQL := (*queries)[1]
	soldStart := strings.Index(listSQL, "AS tickets_available,")
	soldEnd := strings.Index(listSQL, "AS tickets_sold,")
	require.Greater(t, soldStart, -1)
	require.Greater(t, soldEnd, soldStart)
	ticketsSoldExpr := listSQL[soldStart:soldEnd]
	assert.NotContains(t, ticketsSoldExpr, "SUM(tt.total_quantity)")
	assert.Contains(t, ticketsSoldExpr, "FROM bookings b")
	assert.Contains(t, ticketsSoldExpr, "t.status IN ('VALID', 'USED')")
}

func TestComputeAuthoritativeBookingFinancials_RefundAttributionAndExceptionalCaptures(t *testing.T) {
	now := time.Now().UTC()
	primaryID := uuid.New()
	duplicateID := uuid.New()

	t.Run("duplicate capture refund (REFUND_REQUIRED) does not reduce original SUCCESS payment net revenue", func(t *testing.T) {
		payments := []paymentSummaryRow{
			{ID: primaryID.String(), Amount: decimal.NewFromInt(1000), Status: "SUCCESS", PaidAt: &now},
			{ID: duplicateID.String(), Amount: decimal.NewFromInt(1000), Status: "REFUND_REQUIRED", PaidAt: &now},
		}
		refunds := []refundSummaryRow{
			{ID: uuid.New(), PaymentID: duplicateID, Amount: decimal.NewFromInt(1000), Status: "SUCCESS"},
		}

		gross, refunded, net := computeAuthoritativeBookingFinancials(payments, refunds)
		assert.True(t, gross.Equal(decimal.NewFromInt(1000)))
		assert.True(t, refunded.IsZero(), "refund on REFUND_REQUIRED duplicate capture must not reduce eligible refunded amount")
		assert.True(t, net.Equal(decimal.NewFromInt(1000)), "organizer-eligible net revenue must remain 1000")
	})

	t.Run("expired reservation capture (REFUND_REQUIRED only) is excluded from organizer gross and net revenue", func(t *testing.T) {
		payments := []paymentSummaryRow{
			{ID: duplicateID.String(), Amount: decimal.NewFromInt(1000), Status: "REFUND_REQUIRED", PaidAt: &now},
		}
		refunds := []refundSummaryRow{
			{ID: uuid.New(), PaymentID: duplicateID, Amount: decimal.NewFromInt(1000), Status: "SUCCESS"},
		}

		gross, refunded, net := computeAuthoritativeBookingFinancials(payments, refunds)
		assert.True(t, gross.IsZero())
		assert.True(t, refunded.IsZero())
		assert.True(t, net.IsZero())
	})

	t.Run("partial refund on primary SUCCESS payment reduces eligible net revenue accurately", func(t *testing.T) {
		payments := []paymentSummaryRow{
			{ID: primaryID.String(), Amount: decimal.NewFromInt(1000), Status: "SUCCESS", PaidAt: &now},
			{ID: duplicateID.String(), Amount: decimal.NewFromInt(1000), Status: "REFUND_REQUIRED", PaidAt: &now},
		}
		refunds := []refundSummaryRow{
			{ID: uuid.New(), PaymentID: primaryID, Amount: decimal.NewFromInt(400), Status: "SUCCESS"},
			{ID: uuid.New(), PaymentID: duplicateID, Amount: decimal.NewFromInt(1000), Status: "SUCCESS"},
		}

		gross, refunded, net := computeAuthoritativeBookingFinancials(payments, refunds)
		assert.True(t, gross.Equal(decimal.NewFromInt(1000)))
		assert.True(t, refunded.Equal(decimal.NewFromInt(400)))
		assert.True(t, net.Equal(decimal.NewFromInt(600)))
	})

	t.Run("multiple SUCCESS payment rows attribute only primary capture and its own refunds", func(t *testing.T) {
		olderSuccessID := uuid.New()
		payments := []paymentSummaryRow{
			{ID: primaryID.String(), Amount: decimal.NewFromInt(1000), Status: "SUCCESS", PaidAt: &now},
			{ID: olderSuccessID.String(), Amount: decimal.NewFromInt(1000), Status: "SUCCESS", PaidAt: &now},
		}
		refunds := []refundSummaryRow{
			{ID: uuid.New(), PaymentID: olderSuccessID, Amount: decimal.NewFromInt(1000), Status: "SUCCESS"},
		}

		gross, refunded, net := computeAuthoritativeBookingFinancials(payments, refunds)
		assert.True(t, gross.Equal(decimal.NewFromInt(1000)))
		assert.True(t, refunded.IsZero())
		assert.True(t, net.Equal(decimal.NewFromInt(1000)))
	})
}

type repoCapturingLogHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *repoCapturingLogHandler) Enabled(ctx context.Context, level slog.Level) bool { return true }
func (h *repoCapturingLogHandler) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r.Clone())
	return nil
}
func (h *repoCapturingLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler { return h }
func (h *repoCapturingLogHandler) WithGroup(name string) slog.Handler       { return h }

func TestAdminEventPaymentSummaries_AlignedSQLContract(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	logHandler := &repoCapturingLogHandler{}
	repo := NewPaymentRepository(db, slog.New(logHandler))
	eventID := uuid.New()

	_, err := repo.GetEventPaymentSummaries(context.Background(), domain.AdminPaymentFilter{
		Page:    1,
		Limit:   10,
		EventID: &eventID,
	})
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
	require.NotEmpty(t, *queries)

	sql := (*queries)[0]

	// Soft-deleted bookings must be excluded.
	assert.Contains(t, sql, "b.deleted_at IS NULL")

	// Eligible gross revenue and eligible refunds must use the shared primary SUCCESS capture rule.
	assert.Contains(t, sql, "p_primary.status = 'SUCCESS'")
	assert.Contains(t, sql, "p_primary.paid_at IS NOT NULL")
	assert.Contains(t, sql, "ORDER BY p_primary.paid_at DESC NULLS LAST, p_primary.created_at DESC, p_primary.id DESC")
	assert.Contains(t, sql, "AS gross_captured_amount")
	assert.Contains(t, sql, "AS total_refunded_amount")
	assert.Contains(t, sql, "CASE WHEN (p.status = 'SUCCESS' AND p.paid_at IS NOT NULL AND p.id = (")

	// Exceptional REFUND_REQUIRED captures and refunds must be tracked in separate columns.
	assert.Contains(t, sql, "AS exceptional_captured_amount")
	assert.Contains(t, sql, "AS exceptional_refunded_amount")
	assert.Contains(t, sql, "p.status = 'REFUND_REQUIRED' AND p.paid_at IS NOT NULL")

	// Confirm repository propagates DB errors without emitting duplicate ERROR logs.
	for _, rec := range logHandler.records {
		assert.NotEqual(t, slog.LevelError, rec.Level, "repository should propagate error instead of logging duplicate ERROR")
	}

	// Verify event-level Select clause directly via buildAdminEventSummaryBaseQuery + Query B structure.
	eventQuery := repo.(*paymentRepository).buildAdminEventSummaryBaseQuery(context.Background(), domain.AdminPaymentFilter{
		EventID: &eventID,
	}).Select(
		"COUNT(CASE WHEN " + primarySuccessfulPaymentCondition + " THEN 1 END) AS successfully_completed_payments_count",
	)
	var rowCount int64
	_ = eventQuery.Scan(&rowCount).Error
	require.GreaterOrEqual(t, len(*queries), 2)
	eventSQL := (*queries)[len(*queries)-1]
	assert.Contains(t, eventSQL, "b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')")
	assert.Contains(t, eventSQL, "b.deleted_at IS NULL")
	_ = io.Discard
}
