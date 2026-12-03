package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type stubDashResult struct {
	cols []string
	rows [][]driver.Value
}

type stubDashState struct {
	mu      sync.Mutex
	queries []string
	args    [][]driver.NamedValue
	handler func(query string) stubDashResult
}

var (
	stubDashOnce sync.Once
	stubDashMu   sync.Mutex
	stubDashMap  = map[string]*stubDashState{}
)

type stubDashDriver struct{}

func (d *stubDashDriver) Open(dsn string) (driver.Conn, error) {
	stubDashMu.Lock()
	st := stubDashMap[dsn]
	stubDashMu.Unlock()
	return &stubDashConn{state: st}, nil
}

type stubDashConn struct{ state *stubDashState }

func (c *stubDashConn) Prepare(string) (driver.Stmt, error) { return nil, nil }
func (c *stubDashConn) Close() error                        { return nil }
func (c *stubDashConn) Begin() (driver.Tx, error)           { return &stubDashTx{}, nil }

func (c *stubDashConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.mu.Lock()
	c.state.queries = append(c.state.queries, query)
	copiedArgs := append([]driver.NamedValue(nil), args...)
	c.state.args = append(c.state.args, copiedArgs)
	h := c.state.handler
	c.state.mu.Unlock()

	if h != nil {
		res := h(query)
		return &stubDashRows{cols: res.cols, rows: res.rows}, nil
	}
	return &stubDashRows{}, nil
}

type stubDashTx struct{}

func (t *stubDashTx) Commit() error   { return nil }
func (t *stubDashTx) Rollback() error { return nil }

type stubDashRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *stubDashRows) Columns() []string { return r.cols }
func (r *stubDashRows) Close() error      { return nil }
func (r *stubDashRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

func openStubAdminDashDB(t *testing.T, fn func(query string) stubDashResult) (*gorm.DB, *stubDashState) {
	t.Helper()
	stubDashOnce.Do(func() {
		sql.Register("stub_admin_dash_pg", &stubDashDriver{})
	})

	dsn := t.Name() + "_" + time.Now().Format("150405.000000000")
	st := &stubDashState{handler: fn}
	stubDashMu.Lock()
	stubDashMap[dsn] = st
	stubDashMu.Unlock()
	t.Cleanup(func() {
		stubDashMu.Lock()
		delete(stubDashMap, dsn)
		stubDashMu.Unlock()
	})

	sqlDB, err := sql.Open("stub_admin_dash_pg", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{})
	require.NoError(t, err)
	return gormDB, st
}

func TestAdminDashboardRepository_AuthoritativeTicketCountSQLContract(t *testing.T) {
	t.Run("GetPlatformOverview counts authoritative active tickets for CONFIRMED and PARTIALLY_CANCELLED non-deleted bookings", func(t *testing.T) {
		gormDB, st := openStubAdminDashDB(t, func(query string) stubDashResult {
			if strings.Contains(query, "AS total_users") {
				return stubDashResult{
					cols: []string{"total_users", "total_organizers", "total_events", "active_events", "total_bookings", "tickets_sold"},
					rows: [][]driver.Value{{int64(40), int64(5), int64(12), int64(8), int64(25), int64(37)}},
				}
			}
			return stubDashResult{}
		})

		repo := NewAdminDashboardRepository(gormDB, slog.Default())
		overview, err := repo.GetPlatformOverview(context.Background())
		require.NoError(t, err)
		require.NotNil(t, overview)
		assert.Equal(t, int64(37), overview.TicketsSold)

		st.mu.Lock()
		require.Len(t, st.queries, 1)
		q := st.queries[0]
		st.mu.Unlock()

		// Must use authoritativeActiveTicketsForBookingExprSQL and exclude soft-deleted bookings.
		assert.Contains(t, q, "b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')")
		assert.Contains(t, q, "t.status IN ('VALID', 'USED')")
		assert.Contains(t, q, "FROM tickets t WHERE t.booking_id = b.id")
		assert.Contains(t, q, "FROM refunds r WHERE r.booking_id = b.id AND r.status = 'SUCCESS'")
		assert.Contains(t, q, "WHERE b.deleted_at IS NULL")

		// Regression guard: must never fall back to naive WHERE b.status = 'CONFIRMED' ticket sum.
		assert.NotContains(t, q, "WHERE b.status = 'CONFIRMED'")
	})

	t.Run("GetTrends counts authoritative active tickets for monthly booking trends and excludes deleted bookings", func(t *testing.T) {
		from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		to := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)

		gormDB, st := openStubAdminDashDB(t, func(query string) stubDashResult {
			switch {
			case strings.Contains(query, "FROM \"payments\""):
				return stubDashResult{
					cols: []string{"period", "gross_volume"},
					rows: [][]driver.Value{{"2026-11", "1500.00"}, {"2026-12", "2000.00"}},
				}
			case strings.Contains(query, "FROM finance_ledger_entries"):
				return stubDashResult{
					cols: []string{"period", "platform_fees"},
					rows: [][]driver.Value{{"2026-11", "150.00"}, {"2026-12", "200.00"}},
				}
			case strings.Contains(query, "AS booking_count"):
				return stubDashResult{
					cols: []string{"period", "booking_count", "tickets_sold"},
					rows: [][]driver.Value{
						{"2026-11", int64(3), int64(5)},
						{"2026-12", int64(4), int64(7)},
					},
				}
			default:
				return stubDashResult{}
			}
		})

		repo := NewAdminDashboardRepository(gormDB, slog.Default())
		trends, err := repo.GetTrends(context.Background(), domain.AdminDashboardFilter{
			From: &from,
			To:   &to,
		})
		require.NoError(t, err)
		require.NotNil(t, trends)
		require.Len(t, trends.BookingTrends, 2)
		assert.Equal(t, int64(5), trends.BookingTrends[0].TicketsSold)
		assert.Equal(t, int64(7), trends.BookingTrends[1].TicketsSold)

		st.mu.Lock()
		var bookingQuery string
		for _, q := range st.queries {
			if strings.Contains(q, "AS booking_count") {
				bookingQuery = q
				break
			}
		}
		st.mu.Unlock()

		require.NotEmpty(t, bookingQuery)
		assert.Contains(t, bookingQuery, "b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')")
		assert.Contains(t, bookingQuery, "t.status IN ('VALID', 'USED')")
		assert.Contains(t, bookingQuery, "b.deleted_at IS NULL")
		assert.NotContains(t, bookingQuery, "CASE WHEN b.status = 'CONFIRMED'")
	})
}
