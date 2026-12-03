package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type stubReportResult struct {
	cols []string
	rows [][]driver.Value
	err  error
}

type stubReportState struct {
	mu      sync.Mutex
	queries []string
	args    [][]driver.NamedValue
	handler func(query string) stubReportResult
}

var (
	stubReportOnce sync.Once
	stubReportMu   sync.Mutex
	stubReportMap  = map[string]*stubReportState{}
)

type stubReportDriver struct{}

func (d *stubReportDriver) Open(dsn string) (driver.Conn, error) {
	stubReportMu.Lock()
	st := stubReportMap[dsn]
	stubReportMu.Unlock()
	return &stubReportConn{state: st}, nil
}

type stubReportConn struct{ state *stubReportState }

func (c *stubReportConn) Prepare(string) (driver.Stmt, error) { return nil, nil }
func (c *stubReportConn) Close() error                        { return nil }
func (c *stubReportConn) Begin() (driver.Tx, error)           { return &stubReportTx{}, nil }

func (c *stubReportConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.mu.Lock()
	c.state.queries = append(c.state.queries, query)
	c.state.args = append(c.state.args, append([]driver.NamedValue(nil), args...))
	h := c.state.handler
	c.state.mu.Unlock()

	if h != nil {
		res := h(query)
		if res.err != nil {
			return nil, res.err
		}
		return &stubReportRows{cols: res.cols, rows: res.rows}, nil
	}
	return &stubReportRows{}, nil
}

type stubReportTx struct{}

func (t *stubReportTx) Commit() error   { return nil }
func (t *stubReportTx) Rollback() error { return nil }

type stubReportRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *stubReportRows) Columns() []string { return r.cols }
func (r *stubReportRows) Close() error      { return nil }
func (r *stubReportRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

func openStubReportDB(t *testing.T, fn func(query string) stubReportResult) (*gorm.DB, *stubReportState) {
	t.Helper()
	stubReportOnce.Do(func() {
		sql.Register("stub_report_pg", &stubReportDriver{})
	})

	dsn := t.Name() + "_" + time.Now().Format("150405.000000000")
	st := &stubReportState{handler: fn}
	stubReportMu.Lock()
	stubReportMap[dsn] = st
	stubReportMu.Unlock()
	t.Cleanup(func() {
		stubReportMu.Lock()
		delete(stubReportMap, dsn)
		stubReportMu.Unlock()
	})

	sqlDB, err := sql.Open("stub_report_pg", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{})
	require.NoError(t, err)
	return gormDB, st
}

func TestReportRepository_AdminRevenueSQLContractAndDecoding(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	eventID := uuid.New().String()
	orgID := uuid.New().String()

	gormDB, st := openStubReportDB(t, func(query string) stubReportResult {
		if strings.Contains(query, "gross_captured_amount") {
			return stubReportResult{
				cols: []string{
					"total_transactions", "successful_transactions", "pending_transactions",
					"failed_transactions", "refund_required_transactions", "unallocated_captured_count",
					"gross_captured_amount", "total_refunded_amount", "platform_fee_revenue",
					"tax_liability", "organizer_earnings",
				},
				rows: [][]driver.Value{{
					int64(4), int64(2), int64(1), int64(1), int64(0), int64(0),
					"2500.00", "300.00", "220.00", "40.00", "1940.00",
				}},
			}
		}
		return stubReportResult{
			cols: []string{
				"payment_id", "booking_id", "booking_number", "event_id", "event_title",
				"organizer_id", "organizer_name", "customer_name", "customer_email",
				"amount", "platform_fee", "tax", "organizer_earnings", "refunded_amount",
				"status", "method", "provider", "transaction_id", "allocation_status", "paid_at", "created_at",
			},
			rows: [][]driver.Value{{
				"pay-1", "bk-1", "EH-1001", eventID, "Tech Summit",
				orgID, "Acme Events", "Asha", "asha@example.com",
				"1500.00", "150.00", "27.00", "1323.00", "0.00",
				"SUCCESS", "UPI", "RAZORPAY", "tx_123", "ACCOUNTED", now, now,
			}},
		}
	})

	repo := NewReportRepository(gormDB, slog.Default(), time.UTC)
	res, err := repo.GetAdminRevenueReport(context.Background(), domain.ReportFilter{
		Page:          1,
		Limit:         10,
		PaymentStatus: "REFUNDED",
	})
	require.NoError(t, err)
	assert.Equal(t, "2500.00", res.Summary.GrossCapturedAmount.StringFixed(2))
	assert.Equal(t, "300.00", res.Summary.TotalRefundedAmount.StringFixed(2))
	assert.Equal(t, "2200.00", res.Summary.NetCollections.StringFixed(2))
	require.Len(t, res.Transactions, 1)
	assert.Equal(t, "EH-1001", res.Transactions[0].BookingNumber)
	assert.Equal(t, "1500.00", res.Transactions[0].NetAmount.StringFixed(2))

	st.mu.Lock()
	queries := strings.Join(st.queries, "\n")
	st.mu.Unlock()
	assert.Contains(t, queries, "finance_ledger_entries")
	assert.Contains(t, queries, "r.status = 'SUCCESS'")
	assert.Contains(t, queries, "b.deleted_at IS NULL")
}

func TestReportRepository_EventPerformanceCapacityAndOccupancy(t *testing.T) {
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	ev1 := uuid.New().String()
	ev2 := uuid.New().String()
	orgID := uuid.New()

	gormDB, st := openStubReportDB(t, func(query string) stubReportResult {
		switch {
		case strings.Contains(query, "AS total_events"):
			return stubReportResult{
				cols: []string{
					"total_events", "upcoming_events", "ongoing_events",
					"completed_events", "cancelled_events", "draft_events",
					"total_tickets_sold", "total_checked_in", "total_bookings", "total_capacity",
					"gross_revenue", "platform_fees", "organizer_earnings", "total_refunds",
				},
				rows: [][]driver.Value{{
					int64(2), int64(1), int64(0), int64(1), int64(0), int64(0),
					int64(50), int64(40), int64(25), int64(100),
					"10000.00", "1000.00", "9000.00", "500.00",
				}},
			}
		default:
			return stubReportResult{
				cols: []string{
					"event_id", "title", "organizer_id", "organizer_name", "category_name",
					"city", "event_type", "publication_status", "lifecycle_status", "event_date",
					"tickets_sold", "booking_count", "checked_in_count", "capacity",
					"gross_revenue", "platform_fees", "organizer_earnings", "total_refunds",
				},
				rows: [][]driver.Value{
					{ev1, "Arena Show", orgID.String(), "Org", "Music", "Mumbai", "VENUE", "PUBLISHED", "UPCOMING", now, int64(50), int64(25), int64(40), int64(100), "10000.00", "1000.00", "9000.00", "500.00"},
					{ev2, "Zero Cap Talk", orgID.String(), "Org", "Tech", "Online", "ONLINE", "PUBLISHED", "COMPLETED", nil, int64(0), int64(0), int64(0), int64(0), "0.00", "0.00", "0.00", "0.00"},
				},
			}
		}
	})

	repo := NewReportRepository(gormDB, slog.Default(), time.UTC)
	res, err := repo.GetEventPerformanceReport(context.Background(), domain.ReportFilter{
		OrganizerID: &orgID,
		Page:        1,
		Limit:       10,
	})
	require.NoError(t, err)
	require.NotNil(t, res.Summary.AverageOccupancyRate)
	assert.Equal(t, "50.00", res.Summary.AverageOccupancyRate.StringFixed(2))
	assert.Equal(t, "9500.00", res.Summary.NetRevenue.StringFixed(2))

	require.Len(t, res.Events, 2)
	require.NotNil(t, res.Events[0].OccupancyRate)
	assert.Equal(t, "50.00", res.Events[0].OccupancyRate.StringFixed(2))
	assert.Nil(t, res.Events[1].OccupancyRate)

	st.mu.Lock()
	queries := strings.Join(st.queries, "\n")
	st.mu.Unlock()
	assert.Contains(t, queries, "WHERE s.status != 'DISABLED'")
	assert.Contains(t, queries, "SUM(tt.total_quantity)")
}

func TestReportRepository_PropagatesSQLErrors(t *testing.T) {
	dbErr := errors.New("db query failed")
	gormDB, _ := openStubReportDB(t, func(query string) stubReportResult {
		return stubReportResult{err: dbErr}
	})

	repo := NewReportRepository(gormDB, slog.Default(), time.UTC)
	_, err := repo.GetAdminBookingReport(context.Background(), domain.ReportFilter{})
	require.Error(t, err)
	assert.ErrorContains(t, err, dbErr.Error())
}

func TestReportRepository_EventPerfISTDateFilterNoNextDayRollover(t *testing.T) {
	istLoc, err := domain.LoadEventLocation(domain.DefaultAppTimezone)
	require.NoError(t, err)

	startIST := time.Date(2026, 12, 3, 0, 0, 0, 0, istLoc).UTC()
	endIST := time.Date(2026, 12, 3, 23, 59, 59, 999_999_999, istLoc).UTC()

	gormDB, st := openStubReportDB(t, func(query string) stubReportResult {
		if strings.Contains(query, "AS total_events") {
			return stubReportResult{
				cols: []string{"total_events"},
				rows: [][]driver.Value{{int64(0)}},
			}
		}
		return stubReportResult{}
	})

	repo := NewReportRepository(gormDB, slog.Default(), istLoc)
	_, err = repo.GetEventPerformanceReport(context.Background(), domain.ReportFilter{
		StartDate: &startIST,
		EndDate:   &endIST,
	})
	require.NoError(t, err)

	st.mu.Lock()
	require.NotEmpty(t, st.queries)
	query := st.queries[0]
	boundArgs := st.args[0]
	st.mu.Unlock()

	assert.Contains(t, query, "AT TIME ZONE")
	assert.NotContains(t, query, "DATE(e.created_at)")

	var argStrings []string
	for _, a := range boundArgs {
		if s, ok := a.Value.(string); ok {
			argStrings = append(argStrings, s)
		}
	}
	assert.Contains(t, argStrings, "Asia/Kolkata")
	assert.Contains(t, argStrings, "2026-12-03")
	assert.NotContains(t, argStrings, "2026-12-04")
}

func TestReportRepository_LedgerBreakdownMatchesRevenueSearchAndRefundFilters(t *testing.T) {
	gormDB, st := openStubReportDB(t, func(query string) stubReportResult {
		if strings.Contains(query, "gross_captured_amount") {
			return stubReportResult{
				cols: []string{"total_transactions"},
				rows: [][]driver.Value{{int64(0)}},
			}
		}
		return stubReportResult{
			cols: []string{"organizer_earnings", "platform_fee_revenue", "tax_liability"},
			rows: [][]driver.Value{{"1000.00", "100.00", "18.00"}},
		}
	})

	repo := NewReportRepository(gormDB, slog.Default(), time.UTC)
	res, err := repo.GetAdminRevenueReport(context.Background(), domain.ReportFilter{
		PaymentStatus: "REFUNDED",
		Search:        "EH-BK-99",
	})
	require.NoError(t, err)
	assert.Equal(t, "1000.00", res.Summary.OrganizerEarnings.StringFixed(2))
	assert.Equal(t, "100.00", res.Summary.PlatformFeeRevenue.StringFixed(2))
	assert.Equal(t, "18.00", res.Summary.TaxLiability.StringFixed(2))

	st.mu.Lock()
	require.Len(t, st.queries, 2)
	ledgerSQL := st.queries[1]
	st.mu.Unlock()

	assert.Contains(t, ledgerSQL, "EXISTS (SELECT 1 FROM payments AS p")
	assert.Contains(t, ledgerSQL, "b.booking_number")
	assert.Contains(t, ledgerSQL, "p.transaction_id")
	assert.Contains(t, ledgerSQL, "u.full_name")
	assert.Contains(t, ledgerSQL, "u.email")
	assert.Contains(t, ledgerSQL, "r_ref.status = 'SUCCESS'")
	assert.Contains(t, ledgerSQL, "b.deleted_at IS NULL")
}

func TestReportRepository_AttendeeQueriesExcludeSoftDeletedBookings(t *testing.T) {
	orgID := uuid.New()
	gormDB, st := openStubReportDB(t, func(query string) stubReportResult {
		if strings.Contains(query, "COUNT(*)") {
			return stubReportResult{cols: []string{"count"}, rows: [][]driver.Value{{int64(0)}}}
		}
		return stubReportResult{}
	})

	reportRepo := NewReportRepository(gormDB, slog.Default(), time.UTC)
	_, err := reportRepo.GetOrganizerAttendeeEventBreakdown(context.Background(), orgID, domain.OrganizerAttendeeFilter{
		OrganizerID: orgID,
	})
	require.NoError(t, err)

	ticketRepo := NewTicketRepository(gormDB, slog.Default())
	_, err = ticketRepo.GetOrganizerAttendeeStats(context.Background(), domain.OrganizerAttendeeFilter{
		OrganizerID: orgID,
	})
	require.NoError(t, err)

	_, err = ticketRepo.FindOrganizerAttendees(context.Background(), domain.OrganizerAttendeeFilter{
		OrganizerID: orgID,
		Page:        1,
		Limit:       10,
	})
	require.NoError(t, err)

	err = ticketRepo.StreamOrganizerAttendees(context.Background(), domain.OrganizerAttendeeFilter{
		OrganizerID: orgID,
	}, func(item domain.OrganizerAttendeeListItem) error {
		return nil
	})
	require.NoError(t, err)

	st.mu.Lock()
	require.Len(t, st.queries, 4)
	for i, q := range st.queries {
		assert.Containsf(t, q, "b.deleted_at IS NULL", "attendee query #%d missing soft-delete exclusion", i)
	}
	st.mu.Unlock()
}
