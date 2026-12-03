package repository_test

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/delivery/http/handler"
	"github.com/adhithyan443/EventHub/backend/internal/delivery/http/middleware"
	"github.com/adhithyan443/EventHub/backend/internal/domain"
	domainfinance "github.com/adhithyan443/EventHub/backend/internal/domain/finance"
	"github.com/adhithyan443/EventHub/backend/internal/repository"
	financeuc "github.com/adhithyan443/EventHub/backend/internal/usecase/finance"
	reportuc "github.com/adhithyan443/EventHub/backend/internal/usecase/report"
	"github.com/gin-gonic/gin"
	"github.com/golang-migrate/migrate/v4"
	migratepostgres "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func loadEnvVarFromRepoRoot(key string) string {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val
	}
	for _, envPath := range []string{
		filepath.Join("..", "..", "..", ".env"),
		filepath.Join("..", "..", ".env"),
		".env",
	} {
		raw, err := os.ReadFile(envPath)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if strings.HasPrefix(trimmed, key+"=") {
				v := strings.TrimSpace(strings.TrimPrefix(trimmed, key+"="))
				v = strings.Trim(v, `"'`)
				return v
			}
		}
	}
	return ""
}

func replaceDSNDatabase(dsn, targetDB string) (string, string) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		re := regexp.MustCompile(`(postgres(?:ql)?://[^/]+/)([^?]+)(.*)`)
		if m := re.FindStringSubmatch(dsn); len(m) == 4 {
			return m[2], m[1] + targetDB + m[3]
		}
		return "", dsn
	}

	reKV := regexp.MustCompile(`\bdbname=([^\s]+)`)
	origDB := ""
	if m := reKV.FindStringSubmatch(dsn); len(m) == 2 {
		origDB = m[1]
		return origDB, reKV.ReplaceAllString(dsn, "dbname="+targetDB)
	}
	return "", strings.TrimSpace(dsn) + " dbname=" + targetDB
}

func openIsolatedReportPostgresDB(t *testing.T) *gorm.DB {
	t.Helper()

	baseDSN := strings.TrimSpace(os.Getenv("EVENTHUB_TEST_DATABASE_URL"))
	if baseDSN == "" {
		baseDSN = strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	}
	if baseDSN == "" {
		baseDSN = loadEnvVarFromRepoRoot("DATABASE_URL")
	}
	if baseDSN == "" {
		t.Skip("skipping PostgreSQL integration tests: no TEST_DATABASE_URL or DATABASE_URL found")
		return nil
	}

	_, adminDSN := replaceDSNDatabase(baseDSN, "postgres")
	adminSQLDB, err := sql.Open("pgx", adminDSN)
	if err != nil {
		t.Skipf("skipping PostgreSQL integration tests: failed to open maintenance connection: %v", err)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if pingErr := adminSQLDB.PingContext(ctx); pingErr != nil {
		_ = adminSQLDB.Close()
		t.Skipf("skipping PostgreSQL integration tests: local Postgres unreachable: %v", pingErr)
		return nil
	}

	testDBName := fmt.Sprintf("eventhub_report_it_%d", time.Now().UTC().UnixNano())
	// Safety assertion: never touch development database names.
	require.True(t, strings.HasPrefix(testDBName, "eventhub_report_it_"))

	_, err = adminSQLDB.Exec(fmt.Sprintf("CREATE DATABASE %s", testDBName))
	require.NoError(t, err)

	t.Cleanup(func() {
		_, _ = adminSQLDB.Exec(fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", testDBName))
		_ = adminSQLDB.Close()
	})

	_, testDSN := replaceDSNDatabase(baseDSN, testDBName)
	gormDB, err := gorm.Open(postgres.Open(testDSN), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	require.NoError(t, err)

	sqlDB, err := gormDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	// Force DB session timezone to UTC to verify appLocation timezone safety against real Postgres.
	require.NoError(t, gormDB.Exec("SET TIME ZONE 'UTC'").Error)

	conn, err := sqlDB.Conn(context.Background())
	require.NoError(t, err)
	driver, err := migratepostgres.WithConnection(context.Background(), conn, &migratepostgres.Config{})
	require.NoError(t, err)

	migrationsDir := filepath.ToSlash(filepath.Join("..", "..", "migrations"))
	m, err := migrate.NewWithDatabaseInstance("file://"+migrationsDir, "postgres", driver)
	require.NoError(t, err)
	// Migration 000001 (pg_dump baseline) sets search_path='' on the session; apply it then restore search_path=public.
	if stepErr := m.Steps(1); stepErr != nil && stepErr != migrate.ErrNoChange {
		require.NoError(t, stepErr)
	}
	_, err = conn.ExecContext(context.Background(), "SET search_path TO public")
	require.NoError(t, err)
	if upErr := m.Up(); upErr != nil && upErr != migrate.ErrNoChange {
		require.NoError(t, upErr)
	}
	_, _ = m.Close()
	require.NoError(t, gormDB.Exec("SET search_path TO public").Error)

	return gormDB
}

func TestReportPostgresIntegration_FullEndToEndScenarios(t *testing.T) {
	db := openIsolatedReportPostgresDB(t)
	ctx := context.Background()
	istLoc, err := domain.LoadEventLocation(domain.DefaultAppTimezone)
	require.NoError(t, err)
	logger := slog.Default()

	txMgr := repository.NewTransactionManager(db, logger)
	txMgr.SetAppLocation(istLoc)
	finUC, err := financeuc.NewFinanceUsecase(txMgr, logger)
	require.NoError(t, err)

	reportRepo := repository.NewReportRepository(db, logger, istLoc)
	orgRepo := repository.NewOrganizerRepository(db, logger)
	eventRepo := repository.NewEventRepositoryWithLocation(db, logger, istLoc)
	bookingRepo := repository.NewBookingRepository(db, logger)
	ticketRepo := repository.NewTicketRepository(db, logger)

	adminUC, err := reportuc.NewAdminReportUsecase(reportRepo, logger)
	require.NoError(t, err)
	orgUC, err := reportuc.NewOrganizerReportUsecase(reportRepo, orgRepo, eventRepo, bookingRepo, ticketRepo, nil, logger)
	require.NoError(t, err)

	reportHandler := handler.NewReportHandler(adminUC, orgUC, logger)
	reportHandler.SetAppLocation(istLoc)

	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	// Seed users, organizers, category, venue
	adminUserID := uuid.New()
	orgUserA := uuid.New()
	orgUserB := uuid.New()
	custUser1 := uuid.New()
	custUser2 := uuid.New()

	insertUser := func(id uuid.UUID, name, email, phone, role string) {
		require.NoError(t, db.Exec(`
			INSERT INTO users (id, full_name, email, phone, password_hash, role, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'hash', ?, 'ACTIVE', ?, ?)
		`, id, name, email, phone, role, now, now).Error)
	}
	insertUser(adminUserID, "Admin User", "admin@test.local", "9000000001", "ADMIN")
	insertUser(orgUserA, "Org Alpha User", "orga@test.local", "9000000002", "ORGANIZER")
	insertUser(orgUserB, "Org Beta User", "orgb@test.local", "9000000003", "ORGANIZER")
	insertUser(custUser1, "=HYPERLINK(\"http://evil\",\"Riya\")", "riya@example.com", "9000000004", "CUSTOMER")
	insertUser(custUser2, "  +Kabir Mehta", "kabir@example.com", "9000000005", "CUSTOMER")

	orgAID := uuid.New()
	orgBID := uuid.New()
	for _, o := range []struct {
		id, uid uuid.UUID
		bname, pan, email string
	}{
		{orgAID, orgUserA, "-Alpha Events", "AAAAA0000A", "alpha@org.test"},
		{orgBID, orgUserB, "Beta Events", "BBBBB0000B", "beta@org.test"},
	} {
		require.NoError(t, db.Exec(`
			INSERT INTO organizers (id, user_id, status, created_at, updated_at)
			VALUES (?, ?, 'APPROVED', ?, ?)
		`, o.id, o.uid, now, now).Error)
		require.NoError(t, db.Exec(`
			INSERT INTO organizer_profiles (id, organizer_id, business_name, business_type, phone, email, pan_number, created_at, updated_at)
			VALUES (?, ?, ?, 'COMPANY', '9800000000', ?, ?, ?, ?)
		`, uuid.New(), o.id, o.bname, o.email, o.pan, now, now).Error)
	}

	catID := uuid.New()
	require.NoError(t, db.Exec(`
		INSERT INTO categories (id, name, status, created_at, updated_at)
		VALUES (?, 'Music', 'ACTIVE', ?, ?)
	`, catID, now, now).Error)

	venueID := uuid.New()
	require.NoError(t, db.Exec(`
		INSERT INTO venues (id, google_place_id, name, address, city, state, country, latitude, longitude, created_at, updated_at)
		VALUES (?, ?, 'Grand Hall', '1 Main St', 'Bengaluru', 'KA', 'India', 12.97, 77.59, ?, ?)
	`, venueID, "place_"+venueID.String(), now, now).Error)

	// Events:
	// evSeated: Org A, Dec 3 IST, SEATED capacity = 3 ACTIVE + 1 DISABLED = 3
	// evGeneral: Org A, Dec 4 IST, GENERAL capacity = 10
	// evZeroCap: Org A, unscheduled (created at 2026-12-03 23:59:59 IST = 2026-12-03T18:29:59Z), GENERAL with 0 ticket types
	// evNextDayCreated: Org A, unscheduled (created at 2026-12-04 00:00:00 IST = 2026-12-03T18:30:00Z) -> must NOT match Dec 3!
	// evOrgB: Org B, Dec 3 IST, for isolation & formula CSV check
	evSeated := uuid.New()
	evGeneral := uuid.New()
	evZeroCap := uuid.New()
	evNextDayCreated := uuid.New()
	evOrgB := uuid.New()

	insertEvent := func(id, oid uuid.UUID, title, seatType, status string, schedDate *string, createdAt time.Time) {
		require.NoError(t, db.Exec(`
			INSERT INTO events (id, organizer_id, category_id, venue_id, event_type, title, description, age_restriction, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'VENUE', ?, 'Desc', 0, ?, ?, ?)
		`, id, oid, catID, venueID, title, status, createdAt, createdAt).Error)
		require.NoError(t, db.Exec(`
			INSERT INTO event_settings (id, event_id, seat_layout_type, booking_limit_per_user, created_at, updated_at)
			VALUES (?, ?, ?, 10, ?, ?)
		`, uuid.New(), id, seatType, createdAt, createdAt).Error)
		if schedDate != nil {
			require.NoError(t, db.Exec(`
				INSERT INTO event_schedules (id, event_id, event_date, is_all_day, created_at, updated_at)
				VALUES (?, ?, CAST(? AS date), true, ?, ?)
			`, uuid.New(), id, *schedDate, createdAt, createdAt).Error)
		}
	}

	dec3 := "2026-12-03"
	dec4 := "2026-12-04"
	insertEvent(evSeated, orgAID, "@Concert Seated", "SEATED", "PUBLISHED", &dec3, now)
	insertEvent(evGeneral, orgAID, "Workshop General", "GENERAL", "PUBLISHED", &dec4, now)
	insertEvent(evZeroCap, orgAID, "\r=Zero Cap Cr", "GENERAL", "DRAFT", nil, time.Date(2026, 12, 3, 18, 29, 59, 0, time.UTC))
	insertEvent(evNextDayCreated, orgAID, "Dec4 Midnight Draft", "GENERAL", "DRAFT", nil, time.Date(2026, 12, 3, 18, 30, 0, 0, time.UTC))
	insertEvent(evOrgB, orgBID, "\t=Beta Exclusive", "GENERAL", "PUBLISHED", &dec3, now)

	// Scenario 8: SEATED event with 3 AVAILABLE + 1 DISABLED seats
	layoutID := uuid.New()
	sectionID := uuid.New()
	rowID := uuid.New()
	seat1 := uuid.New()
	seat2 := uuid.New()
	seat3 := uuid.New()
	seatDisabled := uuid.New()
	require.NoError(t, db.Exec(`INSERT INTO seat_layouts (id, event_id, layout_name, created_at, updated_at) VALUES (?, ?, 'Main', ?, ?)`, layoutID, evSeated, now, now).Error)
	require.NoError(t, db.Exec(`INSERT INTO seat_sections (id, seat_layout_id, name, price, created_at, updated_at) VALUES (?, ?, 'VIP', 1000.00, ?, ?)`, sectionID, layoutID, now, now).Error)
	require.NoError(t, db.Exec(`INSERT INTO seat_rows (id, section_id, row_name, created_at) VALUES (?, ?, 'A', ?)`, rowID, sectionID, now).Error)
	for i, s := range []struct {
		id     uuid.UUID
		status string
	}{{seat1, "BOOKED"}, {seat2, "BOOKED"}, {seat3, "AVAILABLE"}, {seatDisabled, "DISABLED"}} {
		require.NoError(t, db.Exec(`INSERT INTO seats (id, row_id, seat_number, status, created_at) VALUES (?, ?, ?, ?, ?)`, s.id, rowID, i+1, s.status, now).Error)
	}

	// Scenario 9: GENERAL event with ticket_types total_quantity = 10
	ttGen := uuid.New()
	require.NoError(t, db.Exec(`INSERT INTO ticket_types (id, event_id, name, price, total_quantity, available_quantity) VALUES (?, ?, 'GA Pass', 500.00, 10, 6)`, ttGen, evGeneral).Error)

	ttOrgB := uuid.New()
	require.NoError(t, db.Exec(`INSERT INTO ticket_types (id, event_id, name, price, total_quantity, available_quantity) VALUES (?, ?, 'Beta Pass', 200.00, 5, 4)`, ttOrgB, evOrgB).Error)

	// Financial Scenarios on evSeated & evGeneral:
	// BK-FULL (evSeated): full refund (subtotal 1000, fee 100, tax 18, total 1118) -> SUCCESS payment captured then SUCCESS full refund 1118
	// BK-PART (evSeated): partially cancelled (2 seats, subtotal 2000, fee 200, tax 36, total 2236) -> multiple payment attempts (FAILED + SUCCESS + duplicate REFUND_REQUIRED), plus partial refund (500 org + 50 fee + 9 tax = 559) + 1 PENDING refund (100) + 1 PROCESSING refund (50) -> 1 VALID + 1 CANCELLED ticket!
	// BK-FAIL (evGeneral): FAILED payment attempt only
	// BK-SOFTDEL (evSeated): soft-deleted booking with 1 VALID ticket, SUCCESS payment, SUCCESS refund -> MUST BE EXCLUDED EVERYWHERE
	// BK-ORGB (evOrgB): confirmed booking on Org B
	bkFull := uuid.New()
	bkPart := uuid.New()
	bkFail := uuid.New()
	bkSoftDel := uuid.New()
	bkOrgB := uuid.New()

	insertBooking := func(id uuid.UUID, num string, uid, eid uuid.UUID, sub, fee, tax, tot, status string, deletedAt *time.Time) {
		require.NoError(t, db.Exec(`
			INSERT INTO bookings (id, booking_number, user_id, event_id, subtotal, platform_fee, tax, discount, total, status, created_at, updated_at, deleted_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 0.00, ?, ?, ?, ?, ?)
		`, id, num, uid, eid, sub, fee, tax, tot, status, now, now, deletedAt).Error)
	}
	delTime := now.Add(time.Hour)
	insertBooking(bkFull, "BK-FULL-1", custUser1, evSeated, "1000.00", "100.00", "18.00", "1118.00", "CANCELLED", nil)
	insertBooking(bkPart, "BK-PART-2", custUser2, evSeated, "2000.00", "200.00", "36.00", "2236.00", "PARTIALLY_CANCELLED", nil)
	insertBooking(bkFail, "BK-FAIL-3", custUser1, evGeneral, "500.00", "50.00", "9.00", "559.00", "FAILED", nil)
	insertBooking(bkSoftDel, "BK-DEL-4", custUser1, evSeated, "1000.00", "100.00", "18.00", "1118.00", "CONFIRMED", &delTime)
	insertBooking(bkOrgB, "BK-ORGB-5", custUser1, evOrgB, "200.00", "20.00", "3.60", "223.60", "CONFIRMED", nil)

	// Booking items & tickets
	biFull := uuid.New()
	biPart1 := uuid.New()
	biPart2 := uuid.New()
	biSoftDel := uuid.New()
	biOrgB := uuid.New()
	require.NoError(t, db.Exec(`INSERT INTO booking_items (id, booking_id, seat_id, quantity, unit_price, total_price, created_at, updated_at) VALUES (?, ?, ?, 1, 1000.00, 1000.00, ?, ?)`, biFull, bkFull, seat1, now, now).Error)
	require.NoError(t, db.Exec(`INSERT INTO booking_items (id, booking_id, seat_id, quantity, unit_price, total_price, created_at, updated_at) VALUES (?, ?, ?, 1, 1000.00, 1000.00, ?, ?)`, biPart1, bkPart, seat1, now, now).Error)
	require.NoError(t, db.Exec(`INSERT INTO booking_items (id, booking_id, seat_id, quantity, unit_price, total_price, created_at, updated_at) VALUES (?, ?, ?, 1, 1000.00, 1000.00, ?, ?)`, biPart2, bkPart, seat2, now, now).Error)
	require.NoError(t, db.Exec(`INSERT INTO booking_items (id, booking_id, seat_id, quantity, unit_price, total_price, created_at, updated_at) VALUES (?, ?, ?, 1, 1000.00, 1000.00, ?, ?)`, biSoftDel, bkSoftDel, seat3, now, now).Error)
	require.NoError(t, db.Exec(`INSERT INTO booking_items (id, booking_id, ticket_type_id, quantity, unit_price, total_price, created_at, updated_at) VALUES (?, ?, ?, 1, 200.00, 200.00, ?, ?)`, biOrgB, bkOrgB, ttOrgB, now, now).Error)

	insertTicket := func(code string, bid, biid, uid, eid uuid.UUID, price, status string, usedAt *time.Time) {
		require.NoError(t, db.Exec(`
			INSERT INTO tickets (id, ticket_code, admission_number, booking_id, booking_item_id, user_id, event_id, price, status, issued_at, used_at, created_at, updated_at)
			VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, uuid.New(), code, bid, biid, uid, eid, price, status, now, usedAt, now, now).Error)
	}
	insertTicket("TCK-FULL-REF", bkFull, biFull, custUser1, evSeated, "1000.00", "REFUNDED", nil)
	insertTicket("TCK-PART-USED", bkPart, biPart1, custUser2, evSeated, "1000.00", "USED", &now)
	insertTicket("TCK-PART-CANC", bkPart, biPart2, custUser2, evSeated, "1000.00", "CANCELLED", nil)
	insertTicket("TCK-DEL-VALID", bkSoftDel, biSoftDel, custUser1, evSeated, "1000.00", "VALID", nil)
	insertTicket("TCK-ORGB-VALID", bkOrgB, biOrgB, custUser1, evOrgB, "200.00", "VALID", nil)

	// Payments (Scenarios 1-4, 7)
	payFull := uuid.New()
	payPartFailed := uuid.New()
	payPartSuccess := uuid.New()
	payPartDuplicate := uuid.New()
	payFail := uuid.New()
	paySoftDel := uuid.New()
	payOrgB := uuid.New()

	insertPayment := func(id, bid uuid.UUID, txID *string, amt, status string, paidAt *time.Time) {
		require.NoError(t, db.Exec(`
			INSERT INTO payments (id, booking_id, transaction_id, payment_method, provider, amount, status, paid_at, created_at, updated_at)
			VALUES (?, ?, ?, 'UPI', 'RAZORPAY', ?, ?, ?, ?, ?)
		`, id, bid, txID, amt, status, paidAt, now, now).Error)
	}
	txFull := "tx_full_001"
	txPartSucc := "tx_part_002"
	txPartDup := "tx_dup_003"
	txSoftDel := "tx_del_004"
	txOrgB := "tx_orgb_005"

	insertPayment(payFull, bkFull, &txFull, "1118.00", "SUCCESS", &now)
	insertPayment(payPartFailed, bkPart, nil, "2236.00", "FAILED", nil)
	insertPayment(payPartSuccess, bkPart, &txPartSucc, "2236.00", "SUCCESS", &now)
	tDup := now.Add(time.Minute)
	insertPayment(payPartDuplicate, bkPart, &txPartDup, "2236.00", "REFUND_REQUIRED", &tDup)
	insertPayment(payFail, bkFail, nil, "559.00", "FAILED", nil)
	insertPayment(paySoftDel, bkSoftDel, &txSoftDel, "1118.00", "SUCCESS", &now)
	insertPayment(payOrgB, bkOrgB, &txOrgB, "223.60", "SUCCESS", &now)

	// Refunds (Scenarios 1, 2, 5, 7)
	refFull := uuid.New()
	refPart := uuid.New()
	refPending := uuid.New()
	refProcessing := uuid.New()
	refFailed := uuid.New()
	refDupSuccess := uuid.New()
	refSoftDel := uuid.New()

	insertRefund := func(id, bid, pid uuid.UUID, gwID *string, amt, status, reason string, procAt *time.Time) {
		require.NoError(t, db.Exec(`
			INSERT INTO refunds (id, booking_id, payment_id, gateway_refund_id, amount, status, reason, created_at, updated_at, processed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, id, bid, pid, gwID, amt, status, reason, now, now, procAt).Error)
	}
	gw1, gw2, gw3, gw4 := "rf_full", "rf_part", "rf_dup", "rf_del"
	insertRefund(refFull, bkFull, payFull, &gw1, "1118.00", "SUCCESS", "FULL_CANCEL", &now)
	insertRefund(refPart, bkPart, payPartSuccess, &gw2, "559.00", "SUCCESS", "PARTIAL_CANCEL", &now)
	insertRefund(refPending, bkPart, payPartSuccess, nil, "100.00", "PENDING", "AWAITING", nil)
	insertRefund(refProcessing, bkPart, payPartSuccess, nil, "50.00", "PROCESSING", "IN_FLIGHT", nil)
	insertRefund(refFailed, bkPart, payPartSuccess, nil, "25.00", "FAILED", "RETRY_FAILED", nil)
	insertRefund(refDupSuccess, bkPart, payPartDuplicate, &gw3, "2236.00", "SUCCESS", "DUPLICATE_CAPTURE", &tDup)
	insertRefund(refSoftDel, bkSoftDel, paySoftDel, &gw4, "1118.00", "SUCCESS", "SOFT_DELETED", &now)

	// Record double-entry Finance Journals via FinanceUsecase (accounts 1010, 2010, 4010, 2030)
	recordCapture := func(pid, bid, eid, oid, uid uuid.UUID, sub, fee, tax, tot string) {
		_, recErr := finUC.RecordPaymentCapture(ctx, domain.RecordPaymentCaptureInput{
			PaymentID: pid, PaymentAmount: decimal.RequireFromString(tot), Currency: domainfinance.CurrencyINR,
			BookingID: bid, Subtotal: decimal.RequireFromString(sub), PlatformFee: decimal.RequireFromString(fee),
			Tax: decimal.RequireFromString(tax), Discount: decimal.Zero, Total: decimal.RequireFromString(tot),
			EventID: eid, OrganizerID: oid, UserID: uid, CapturedAt: now,
		})
		require.NoError(t, recErr)
	}
	recordCapture(payFull, bkFull, evSeated, orgAID, custUser1, "1000.00", "100.00", "18.00", "1118.00")
	recordCapture(payPartSuccess, bkPart, evSeated, orgAID, custUser2, "2000.00", "200.00", "36.00", "2236.00")
	recordCapture(paySoftDel, bkSoftDel, evSeated, orgAID, custUser1, "1000.00", "100.00", "18.00", "1118.00")
	recordCapture(payOrgB, bkOrgB, evOrgB, orgBID, custUser1, "200.00", "20.00", "3.60", "223.60")

	recordCustomerRefund := func(rid, pid, bid, eid, oid uuid.UUID, amt, feeRef, taxRef string) {
		_, recErr := finUC.RecordRefund(ctx, domain.RecordRefundInput{
			RefundID: rid, RefundAmount: decimal.RequireFromString(amt),
			PaymentID: pid, BookingID: bid, EventID: eid, OrganizerID: oid,
			PlatformFeeRefund: decimal.RequireFromString(feeRef), TaxRefund: decimal.RequireFromString(taxRef),
			Currency: domainfinance.CurrencyINR, ProcessedAt: now,
		})
		require.NoError(t, recErr)
	}
	recordCustomerRefund(refFull, payFull, bkFull, evSeated, orgAID, "1118.00", "100.00", "18.00")
	recordCustomerRefund(refPart, payPartSuccess, bkPart, evSeated, orgAID, "559.00", "50.00", "9.00")

	t.Run("1-4_&_7_AdminRevenueReconciliationAndSoftDeleteExclusion", func(t *testing.T) {
		res, err := adminUC.GetRevenueReport(ctx, domain.ReportFilter{OrganizerID: &orgAID})
		require.NoError(t, err)
		// Eligible non-deleted primary SUCCESS captures on Org A: payFull (1118) + payPartSuccess (2236) = 3354.00
		// Successful refunds on eligible primary captures: 1118 + 559 = 1677.00 -> Net = 1677.00
		// Note: paySoftDel excluded by (b.id IS NULL OR b.deleted_at IS NULL) across BOTH summary & ledger!
		assert.Equal(t, "3354.00", res.Summary.GrossCapturedAmount.StringFixed(2))
		assert.Equal(t, "1677.00", res.Summary.TotalRefundedAmount.StringFixed(2))
		assert.Equal(t, "1677.00", res.Summary.NetCollections.StringFixed(2))
		// Ledger net on Org A (payFull + payPartSuccess minus refFull + refPart):
		// Organizer (2010): (1000 + 2000) - (1000 + 500) = 1500.00
		// PlatformFee (4010): (100 + 200) - (100 + 50) = 150.00
		// Tax (2030): (18 + 36) - (18 + 9) = 27.00
		assert.Equal(t, "1500.00", res.Summary.OrganizerEarnings.StringFixed(2))
		assert.Equal(t, "150.00", res.Summary.PlatformFeeRevenue.StringFixed(2))
		assert.Equal(t, "27.00", res.Summary.TaxLiability.StringFixed(2))
		assert.Equal(t, int64(2), res.Summary.FailedTransactions)
		assert.Equal(t, int64(1), res.Summary.RefundRequiredTransactions)
	})

	t.Run("MediumB_FilteredRevenueSearchAndREFUNDEDStatusReconcile", func(t *testing.T) {
		cases := []struct {
			name        string
			filter      domain.ReportFilter
			wantGross   string
			wantRefund  string
			wantOrgEarn string
			wantFee     string
			wantTax     string
		}{
			{
				name:        "booking_number_search_BK-PART-2",
				filter:      domain.ReportFilter{OrganizerID: &orgAID, Search: "BK-PART-2"},
				wantGross:   "2236.00",
				wantRefund:  "559.00",
				wantOrgEarn: "1500.00",
				wantFee:     "150.00",
				wantTax:     "27.00",
			},
			{
				name:        "transaction_id_search_tx_full_001",
				filter:      domain.ReportFilter{OrganizerID: &orgAID, Search: "tx_full_001"},
				wantGross:   "1118.00",
				wantRefund:  "1118.00",
				wantOrgEarn: "0.00",
				wantFee:     "0.00",
				wantTax:     "0.00",
			},
			{
				name:        "customer_name_search_Kabir_Mehta",
				filter:      domain.ReportFilter{OrganizerID: &orgAID, Search: "Kabir Mehta"},
				wantGross:   "2236.00",
				wantRefund:  "559.00",
				wantOrgEarn: "1500.00",
				wantFee:     "150.00",
				wantTax:     "27.00",
			},
			{
				name:        "customer_email_search_kabir",
				filter:      domain.ReportFilter{OrganizerID: &orgAID, Search: "kabir@example.com"},
				wantGross:   "2236.00",
				wantRefund:  "559.00",
				wantOrgEarn: "1500.00",
				wantFee:     "150.00",
				wantTax:     "27.00",
			},
			{
				name:        "event_title_search_Concert_Seated",
				filter:      domain.ReportFilter{OrganizerID: &orgAID, Search: "Concert Seated"},
				wantGross:   "3354.00",
				wantRefund:  "1677.00",
				wantOrgEarn: "1500.00",
				wantFee:     "150.00",
				wantTax:     "27.00",
			},
			{
				name:        "paymentStatus_REFUNDED_across_platform",
				filter:      domain.ReportFilter{PaymentStatus: "REFUNDED", OrganizerID: &orgAID},
				wantGross:   "3354.00",
				wantRefund:  "1677.00",
				wantOrgEarn: "1500.00",
				wantFee:     "150.00",
				wantTax:     "27.00",
			},
			{
				name:        "no_matching_records",
				filter:      domain.ReportFilter{OrganizerID: &orgAID, Search: "NON_EXISTENT_999"},
				wantGross:   "0.00",
				wantRefund:  "0.00",
				wantOrgEarn: "0.00",
				wantFee:     "0.00",
				wantTax:     "0.00",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				res, err := adminUC.GetRevenueReport(ctx, tc.filter)
				require.NoError(t, err)
				assert.Equal(t, tc.wantGross, res.Summary.GrossCapturedAmount.StringFixed(2))
				assert.Equal(t, tc.wantRefund, res.Summary.TotalRefundedAmount.StringFixed(2))
				assert.Equal(t, tc.wantOrgEarn, res.Summary.OrganizerEarnings.StringFixed(2))
				assert.Equal(t, tc.wantFee, res.Summary.PlatformFeeRevenue.StringFixed(2))
				assert.Equal(t, tc.wantTax, res.Summary.TaxLiability.StringFixed(2))
			})
		}
	})

	t.Run("5_AdminRefundsStatusIsolation", func(t *testing.T) {
		res, err := adminUC.GetRefundReport(ctx, domain.ReportFilter{OrganizerID: &orgAID})
		require.NoError(t, err)
		// refFull (1118) + refPart (559) + refDupSuccess (2236) = 3913.00 (refSoftDel excluded!)
		// pending (100) + processing (50) = 150.00
		// failed (25)
		assert.Equal(t, int64(6), res.Summary.TotalRefunds)
		assert.Equal(t, int64(3), res.Summary.CompletedRefundsCount)
		assert.Equal(t, "3913.00", res.Summary.CompletedRefundAmount.StringFixed(2))
		assert.Equal(t, int64(1), res.Summary.PendingRefundsCount)
		assert.Equal(t, int64(1), res.Summary.ProcessingRefundsCount)
		assert.Equal(t, "150.00", res.Summary.PendingRefundAmount.StringFixed(2))
		assert.Equal(t, int64(1), res.Summary.FailedRefundsCount)
		assert.Equal(t, "25.00", res.Summary.FailedRefundAmount.StringFixed(2))
	})

	t.Run("6_PartiallyCancelledTicketsAndBookings", func(t *testing.T) {
		res, err := adminUC.GetBookingReport(ctx, domain.ReportFilter{OrganizerID: &orgAID})
		require.NoError(t, err)
		// bkFull, bkPart, bkFail = 3 bookings (bkSoftDel excluded!)
		// Only bkPart active ticket: TCK-PART-USED (1)
		assert.Equal(t, int64(3), res.Summary.TotalBookings)
		assert.Equal(t, int64(1), res.Summary.TotalTicketsSold)
		assert.Equal(t, "3354.00", res.Summary.GrossCapturedAmount.StringFixed(2))
		assert.Equal(t, "1677.00", res.Summary.TotalRefundedAmount.StringFixed(2))
		assert.Equal(t, "1677.00", res.Summary.NetCapturedAmount.StringFixed(2))
	})

	t.Run("8-10_&_MediumA_EventPerformanceCapacityZeroCapAndISTDateBoundary", func(t *testing.T) {
		resAll, err := adminUC.GetEventPerformanceReport(ctx, domain.ReportFilter{OrganizerID: &orgAID})
		require.NoError(t, err)
		require.Len(t, resAll.Events, 4)

		byID := map[uuid.UUID]domain.EventPerformanceReportItem{}
		for _, item := range resAll.Events {
			byID[item.EventID] = item
		}
		assert.Equal(t, int64(3), byID[evSeated].Capacity) // excludes seatDisabled
		assert.Equal(t, int64(1), byID[evSeated].TicketsSold)
		assert.Equal(t, int64(1), byID[evSeated].CheckedInCount)
		require.NotNil(t, byID[evSeated].OccupancyRate)
		assert.Equal(t, "33.33", byID[evSeated].OccupancyRate.StringFixed(2))

		assert.Equal(t, int64(10), byID[evGeneral].Capacity)
		assert.Equal(t, int64(0), byID[evZeroCap].Capacity)
		assert.Nil(t, byID[evZeroCap].OccupancyRate)

		// HTTP single-day IST filter: 2026-12-03 must include evSeated (Dec 3) & evZeroCap (Dec 3 23:59:59 IST),
		// and MUST EXCLUDE evGeneral (Dec 4) & evNextDayCreated (Dec 4 00:00:00 IST)!
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(middleware.ErrorHandler(nil))
		r.GET("/api/v1/admin/reports/events", reportHandler.GetAdminEventPerformanceReport)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/events?organizerId="+orgAID.String()+"&startDate=2026-12-03&endDate=2026-12-03", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)

		body := w.Body.String()
		assert.Contains(t, body, evSeated.String())
		assert.Contains(t, body, evZeroCap.String())
		assert.NotContains(t, body, evGeneral.String())
		assert.NotContains(t, body, evNextDayCreated.String())
	})

	t.Run("MediumC_OrganizerAttendeesExcludeSoftDeletedBookings", func(t *testing.T) {
		res, err := orgUC.GetAttendeeReport(ctx, orgUserA, domain.ReportFilter{})
		require.NoError(t, err)
		// bkSoftDel's TCK-DEL-VALID MUST be excluded from stats, breakdown, and list!
		assert.Equal(t, int64(3), res.Summary.TotalIssuedTickets)
		assert.Equal(t, int64(1), res.Summary.ActiveEligibleAdmissions)
		assert.Equal(t, int64(1), res.Summary.CheckedInTickets)
		assert.Equal(t, int64(0), res.Summary.PendingCheckInTickets)
		assert.Equal(t, int64(2), res.Summary.CancelledTickets)
		require.Len(t, res.EventBreakdown, 1)
		assert.Equal(t, int64(3), res.EventBreakdown[0].TotalAttendees)
		assert.Equal(t, int64(0), res.EventBreakdown[0].NotCheckedIn)
		for _, att := range res.Attendees {
			assert.NotEqual(t, "TCK-DEL-VALID", att.TicketCode)
		}

		var streamedCodes []string
		err = orgUC.StreamAttendeeReport(ctx, orgUserA, domain.ReportFilter{}, func(item domain.OrganizerAttendeeListItem) error {
			streamedCodes = append(streamedCodes, item.TicketCode)
			return nil
		})
		require.NoError(t, err)
		assert.Len(t, streamedCodes, 3)
		assert.NotContains(t, streamedCodes, "TCK-DEL-VALID")
	})

	t.Run("11_&_12_OrganizerCrossTenantRejectionAndCSVFormulaSanitization", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(middleware.RequestID())
		r.Use(middleware.ErrorHandler(nil))
		r.GET("/api/v1/admin/reports/events/export", reportHandler.ExportAdminEventPerformanceReport)
		orgGroup := r.Group("/api/v1/organizers/reports")
		orgGroup.Use(func(c *gin.Context) {
			c.Set("user_id", orgUserA)
			c.Next()
		})
		orgGroup.GET("/events", reportHandler.GetOrganizerEventPerformanceReport)
		orgGroup.GET("/revenue/export", reportHandler.ExportOrganizerRevenueReport)

		// Scenario 11: Org A requesting Org B's event -> 403 Forbidden
		reqForeign := httptest.NewRequest(http.MethodGet, "/api/v1/organizers/reports/events?eventId="+evOrgB.String(), nil)
		wForeign := httptest.NewRecorder()
		r.ServeHTTP(wForeign, reqForeign)
		require.Equal(t, http.StatusForbidden, wForeign.Code)

		// Scenario 11b: Org A passing spoofed organizerId=orgBID still stays strictly scoped to Org A
		reqSpoof := httptest.NewRequest(http.MethodGet, "/api/v1/organizers/reports/events?organizerId="+orgBID.String(), nil)
		wSpoof := httptest.NewRecorder()
		r.ServeHTTP(wSpoof, reqSpoof)
		require.Equal(t, http.StatusOK, wSpoof.Code)
		assert.NotContains(t, wSpoof.Body.String(), evOrgB.String())
		assert.Contains(t, wSpoof.Body.String(), evSeated.String())

		// Scenario 12a: Organizer revenue CSV export neutralizes =, +, @, leading spaces
		reqCSV := httptest.NewRequest(http.MethodGet, "/api/v1/organizers/reports/revenue/export", nil)
		wCSV := httptest.NewRecorder()
		r.ServeHTTP(wCSV, reqCSV)
		require.Equal(t, http.StatusOK, wCSV.Code)

		rawBytes := wCSV.Body.Bytes()
		require.True(t, len(rawBytes) >= 3 && rawBytes[0] == 0xEF && rawBytes[1] == 0xBB && rawBytes[2] == 0xBF, "missing UTF-8 BOM")
		records, parseErr := csv.NewReader(strings.NewReader(string(rawBytes[3:]))).ReadAll()
		require.NoError(t, parseErr)
		require.GreaterOrEqual(t, len(records), 3)

		joined := string(rawBytes[3:])
		assert.Contains(t, joined, "'@Concert Seated")
		assert.Contains(t, joined, "'=HYPERLINK")
		assert.Contains(t, joined, "'  +Kabir Mehta")
		assert.NotContains(t, joined, "Beta Exclusive")

		// Scenario 12b: Admin event performance CSV export neutralizes -, @, \t, \r
		reqAdminCSV := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/events/export", nil)
		wAdminCSV := httptest.NewRecorder()
		r.ServeHTTP(wAdminCSV, reqAdminCSV)
		require.Equal(t, http.StatusOK, wAdminCSV.Code)
		adminCSV := string(wAdminCSV.Body.Bytes()[3:])
		assert.Contains(t, adminCSV, "'-Alpha Events")
		assert.Contains(t, adminCSV, "'\t=Beta Exclusive")
		assert.Contains(t, adminCSV, "'\r=Zero Cap Cr")
		assert.Contains(t, adminCSV, "'@Concert Seated")
	})
}
