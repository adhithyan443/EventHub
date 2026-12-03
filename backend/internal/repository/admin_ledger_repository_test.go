package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type ledgerStubHandler func(query string, args []driver.NamedValue) (cols []string, rows [][]driver.Value, err error)

type ledgerStubDriver struct {
	mu       sync.Mutex
	handlers map[string]ledgerStubHandler
}

var (
	ledgerStubOnce sync.Once
	ledgerStubInst = &ledgerStubDriver{handlers: make(map[string]ledgerStubHandler)}
)

func openStubLedgerDB(t *testing.T, handler ledgerStubHandler) *gorm.DB {
	t.Helper()
	ledgerStubOnce.Do(func() {
		sql.Register("eventhub_ledger_stub", ledgerStubInst)
	})

	dsn := t.Name() + "_" + uuid.NewString()
	ledgerStubInst.mu.Lock()
	ledgerStubInst.handlers[dsn] = handler
	ledgerStubInst.mu.Unlock()

	t.Cleanup(func() {
		ledgerStubInst.mu.Lock()
		delete(ledgerStubInst.handlers, dsn)
		ledgerStubInst.mu.Unlock()
	})

	sqlDB, err := sql.Open("eventhub_ledger_stub", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	gormDB, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)
	return gormDB
}

func (d *ledgerStubDriver) Open(name string) (driver.Conn, error) {
	d.mu.Lock()
	h := d.handlers[name]
	d.mu.Unlock()
	return &ledgerStubConn{handler: h}, nil
}

type ledgerStubConn struct {
	handler ledgerStubHandler
}

func (c *ledgerStubConn) Prepare(query string) (driver.Stmt, error) { return nil, nil }
func (c *ledgerStubConn) Close() error                              { return nil }
func (c *ledgerStubConn) Begin() (driver.Tx, error)                 { return nil, nil }
func (c *ledgerStubConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	cols, rows, err := c.handler(query, args)
	if err != nil {
		return nil, err
	}
	return &ledgerStubRows{cols: cols, rows: rows}, nil
}

type ledgerStubRows struct {
	cols []string
	rows [][]driver.Value
	idx  int
}

func (r *ledgerStubRows) Columns() []string { return r.cols }
func (r *ledgerStubRows) Close() error      { return nil }
func (r *ledgerStubRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

func TestAdminLedgerRepository_GetFinancialOverview_SchemaAndBreakdownResults(t *testing.T) {
	eventID := uuid.New()
	organizerID := uuid.New()
	var capturedSQL []string

	db := openStubLedgerDB(t, func(query string, args []driver.NamedValue) ([]string, [][]driver.Value, error) {
		capturedSQL = append(capturedSQL, query)

		switch {
		case strings.Contains(query, "AS event_id") && strings.Contains(query, "FROM events e"):
			return []string{
				"event_id", "event_title", "organizer_id", "organizer_name", "lifecycle",
				"gross_collections", "refunds", "organizer_earnings", "platform_revenue",
				"tax_liability", "completed_settlements", "pending_settlements",
			}, [][]driver.Value{
				{
					eventID.String(), "Tech Conf 2026", organizerID.String(), "Apex Events", "PUBLISHED",
					"2500.00", "300.00", "1950.00", "250.00", "45.00", "500.00", "200.00",
				},
			}, nil
		case strings.Contains(query, "FROM organizers o"):
			return []string{
				"organizer_id", "organizer_name", "email", "total_events",
				"gross_collections", "refunds", "net_earnings", "completed_settlements", "pending_settlements",
			}, [][]driver.Value{
				{
					organizerID.String(), "Apex Events", "ops@apex.example", int64(1),
					"2500.00", "300.00", "1950.00", "500.00", "200.00",
				},
			}, nil
		case strings.Contains(query, `fa.code AS code`):
			return []string{"code", "net_credit", "net_debit", "total_credit", "total_debit"}, [][]driver.Value{
				{"4010", "250.00", "-250.00", "250.00", "0.00"},
				{"2010", "1450.00", "-1450.00", "2000.00", "550.00"},
				{"2030", "45.00", "-45.00", "45.00", "0.00"},
			}, nil
		case strings.Contains(query, `FROM payments`):
			return []string{"coalesce"}, [][]driver.Value{{"2500.00"}}, nil
		case strings.Contains(query, `FROM "refunds"`):
			return []string{"coalesce"}, [][]driver.Value{{"300.00"}}, nil
		case strings.Contains(query, `FROM "settlements"`) && strings.Contains(query, "status = 'COMPLETED'"):
			return []string{"coalesce"}, [][]driver.Value{{"500.00"}}, nil
		case strings.Contains(query, `FROM "settlements"`):
			return []string{"coalesce"}, [][]driver.Value{{"200.00"}}, nil
		default:
			return []string{"val"}, nil, nil
		}
	})

	repo := NewAdminLedgerRepository(db, slog.Default())
	resp, err := repo.GetFinancialOverview(context.Background(), domain.AdminFinancialFilter{
		EventID:     &eventID,
		OrganizerID: &organizerID,
	})
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Verify SQL correctness across all captured queries (no payments.event_id or users.name).
	joined := strings.Join(capturedSQL, "\n---\n")
	assert.False(t, regexp.MustCompile(`\bu\.name\b`).MatchString(joined))
	assert.Contains(t, joined, "u.full_name")
	assert.False(t, regexp.MustCompile(`\bp\.event_id\b`).MatchString(joined))
	assert.NotContains(t, joined, "SELECT event_id, COALESCE(SUM(amount), 0) AS gross\n\t\t\tFROM payments")
	assert.Contains(t, joined, "JOIN bookings b ON b.id = p.booking_id")
	assert.Contains(t, joined, "b.event_id =")

	// Verify metrics and accurate breakdowns
	assert.True(t, resp.Metrics.TotalGrossCollections.Equal(decimal.RequireFromString("2500.00")))
	assert.True(t, resp.Metrics.TotalRefunds.Equal(decimal.RequireFromString("300.00")))
	assert.True(t, resp.Metrics.NetCollections.Equal(decimal.RequireFromString("2200.00")))
	assert.True(t, resp.Metrics.PlatformRevenue.Equal(decimal.RequireFromString("250.00")))
	assert.True(t, resp.Metrics.TaxLiability.Equal(decimal.RequireFromString("45.00")))

	require.Len(t, resp.EventBreakdown, 1)
	assert.Equal(t, eventID, resp.EventBreakdown[0].EventID)
	assert.Equal(t, "Apex Events", resp.EventBreakdown[0].OrganizerName)
	assert.True(t, resp.EventBreakdown[0].GrossCollections.Equal(decimal.RequireFromString("2500.00")))
	assert.True(t, resp.EventBreakdown[0].NetCollections.Equal(decimal.RequireFromString("2200.00")))
	assert.True(t, resp.EventBreakdown[0].AvailableBalance.Equal(decimal.RequireFromString("1250.00")))

	require.Len(t, resp.OrganizerBreakdown, 1)
	assert.Equal(t, organizerID, resp.OrganizerBreakdown[0].OrganizerID)
	assert.Equal(t, "Apex Events", resp.OrganizerBreakdown[0].OrganizerName)
	assert.Equal(t, "ops@apex.example", resp.OrganizerBreakdown[0].Email)
	assert.True(t, resp.OrganizerBreakdown[0].AvailableBalance.Equal(decimal.RequireFromString("1250.00")))
}

func TestAdminLedgerRepository_GetFinancialOverview_PropagatesDatabaseErrors(t *testing.T) {
	tests := []struct {
		name     string
		failWhen func(query string) bool
		wantErr  string
	}{
		{
			name: "gross captured query failure",
			failWhen: func(query string) bool {
				return !strings.Contains(query, "FROM events e") && !strings.Contains(query, "FROM organizers o") && strings.Contains(query, "FROM payments")
			},
			wantErr: "failed to query gross captured amount",
		},
		{
			name: "ledger balance query failure",
			failWhen: func(query string) bool {
				return strings.Contains(query, "fa.code AS code")
			},
			wantErr: "failed to query ledger financial balances",
		},
		{
			name: "event breakdown query failure",
			failWhen: func(query string) bool {
				return strings.Contains(query, "AS event_id") && strings.Contains(query, "FROM events e")
			},
			wantErr: "failed to query financial event breakdown",
		},
		{
			name: "organizer breakdown query failure",
			failWhen: func(query string) bool {
				return strings.Contains(query, "FROM organizers o")
			},
			wantErr: "failed to query financial organizer breakdown",
		},
	}

	dbErr := errors.New("pq: column does not exist")

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := openStubLedgerDB(t, func(query string, args []driver.NamedValue) ([]string, [][]driver.Value, error) {
				if tc.failWhen(query) {
					return nil, nil, dbErr
				}
				switch {
				case strings.Contains(query, `fa.code AS code`):
					return []string{"code", "net_credit", "net_debit", "total_credit", "total_debit"}, nil, nil
				case strings.Contains(query, "FROM events e"):
					return []string{
						"event_id", "event_title", "organizer_id", "organizer_name", "lifecycle",
						"gross_collections", "refunds", "organizer_earnings", "platform_revenue",
						"tax_liability", "completed_settlements", "pending_settlements",
					}, nil, nil
				case strings.Contains(query, "FROM organizers o"):
					return []string{
						"organizer_id", "organizer_name", "email", "total_events",
						"gross_collections", "refunds", "net_earnings", "completed_settlements", "pending_settlements",
					}, nil, nil
				default:
					return []string{"coalesce"}, [][]driver.Value{{"0"}}, nil
				}
			})

			repo := NewAdminLedgerRepository(db, slog.Default())
			resp, err := repo.GetFinancialOverview(context.Background(), domain.AdminFinancialFilter{})
			require.Error(t, err)
			assert.Nil(t, resp)
			assert.ErrorIs(t, err, dbErr)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}
