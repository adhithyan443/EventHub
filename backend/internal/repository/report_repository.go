package repository

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/domain/finance"
	appLogger "github.com/adhithyan443/EventHub/backend/internal/logger"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type reportRepository struct {
	db          *gorm.DB
	logger      *slog.Logger
	appLocation *time.Location
}

// NewReportRepository constructs the PostgreSQL-backed ReportRepository.
func NewReportRepository(
	db *gorm.DB,
	logger *slog.Logger,
	appLocation *time.Location,
) domain.ReportRepository {
	if appLocation == nil {
		appLocation, _ = domain.LoadEventLocation("")
	}
	return &reportRepository{
		db:          db,
		logger:      appLogger.WithContextRequestID(logger),
		appLocation: appLocation,
	}
}

func (r *reportRepository) appLoc() *time.Location {
	if r.appLocation != nil {
		return r.appLocation
	}
	loc, _ := domain.LoadEventLocation("")
	return loc
}

func clampReportPagination(page, limit int) (int, int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 10
	} else if limit > 100 {
		limit = 100
	}
	return page, limit, (page - 1) * limit
}

func calcTotalPages(totalRecords int64, limit int) int {
	if totalRecords <= 0 || limit <= 0 {
		return 0
	}
	return int(math.Ceil(float64(totalRecords) / float64(limit)))
}

func percentDecimal(numerator, denominator int64) decimal.Decimal {
	if denominator <= 0 {
		return decimal.Zero
	}
	return decimal.NewFromInt(numerator).
		Div(decimal.NewFromInt(denominator)).
		Mul(decimal.NewFromInt(100)).
		Round(2)
}

func nullableOccupancyRate(sold, capacity int64) *decimal.Decimal {
	if capacity <= 0 {
		return nil
	}
	val := percentDecimal(sold, capacity)
	return &val
}

// --- Revenue Report ---

type revenueReportRow struct {
	PaymentID         string          `gorm:"column:payment_id"`
	BookingID         string          `gorm:"column:booking_id"`
	BookingNumber     string          `gorm:"column:booking_number"`
	EventID           *uuid.UUID      `gorm:"column:event_id"`
	EventTitle        string          `gorm:"column:event_title"`
	OrganizerID       *uuid.UUID      `gorm:"column:organizer_id"`
	OrganizerName     string          `gorm:"column:organizer_name"`
	CustomerName      string          `gorm:"column:customer_name"`
	CustomerEmail     string          `gorm:"column:customer_email"`
	Amount            decimal.Decimal `gorm:"column:amount"`
	PlatformFee       decimal.Decimal `gorm:"column:platform_fee"`
	Tax               decimal.Decimal `gorm:"column:tax"`
	OrganizerEarnings decimal.Decimal `gorm:"column:organizer_earnings"`
	RefundedAmount    decimal.Decimal `gorm:"column:refunded_amount"`
	Status            string          `gorm:"column:status"`
	Method            string          `gorm:"column:payment_method"`
	Provider          string          `gorm:"column:provider"`
	TransactionID     *string         `gorm:"column:transaction_id"`
	AllocationStatus  string          `gorm:"column:allocation_status"`
	PaidAt            *time.Time      `gorm:"column:paid_at"`
	CreatedAt         time.Time       `gorm:"column:created_at"`
}

type revenueSummaryRow struct {
	TotalTransactions          int64           `gorm:"column:total_transactions"`
	SuccessfulTransactions     int64           `gorm:"column:successful_transactions"`
	PendingTransactions        int64           `gorm:"column:pending_transactions"`
	FailedTransactions         int64           `gorm:"column:failed_transactions"`
	RefundRequiredTransactions int64           `gorm:"column:refund_required_transactions"`
	UnallocatedCapturedCount   int64           `gorm:"column:unallocated_captured_count"`
	GrossCapturedAmount        decimal.Decimal `gorm:"column:gross_captured_amount"`
	TotalRefundedAmount        decimal.Decimal `gorm:"column:total_refunded_amount"`
}

type revenueLedgerSummaryRow struct {
	OrganizerEarnings  decimal.Decimal `gorm:"column:organizer_earnings"`
	PlatformFeeRevenue decimal.Decimal `gorm:"column:platform_fee_revenue"`
	TaxLiability       decimal.Decimal `gorm:"column:tax_liability"`
}

func applyRevenuePaymentFilters(
	query *gorm.DB,
	filter domain.ReportFilter,
	eventAlias string,
) *gorm.DB {
	if filter.OrganizerID != nil && *filter.OrganizerID != uuid.Nil {
		query = query.Where(eventAlias+".organizer_id = ?", *filter.OrganizerID)
	}
	if filter.EventID != nil && *filter.EventID != uuid.Nil {
		query = query.Where("b.event_id = ?", *filter.EventID)
	}
	if filter.PaymentStatus != "" && !strings.EqualFold(filter.PaymentStatus, "ALL") {
		status := strings.ToUpper(strings.TrimSpace(filter.PaymentStatus))
		if status == "REFUNDED" {
			query = query.Where("EXISTS (SELECT 1 FROM refunds r_ref WHERE r_ref.payment_id = p.id AND r_ref.status = 'SUCCESS')")
		} else {
			query = query.Where("p.status = ?", status)
		}
	}

	if trimmed := strings.TrimSpace(filter.Search); trimmed != "" {
		pattern := "%" + strings.ToLower(trimmed) + "%"
		query = query.Where(
			fmt.Sprintf(`(LOWER(COALESCE(b.booking_number, '')) LIKE ? OR
			  LOWER(COALESCE(p.transaction_id, '')) LIKE ? OR
			  LOWER(COALESCE(u.full_name, '')) LIKE ? OR
			  LOWER(COALESCE(u.email, '')) LIKE ? OR
			  LOWER(COALESCE(%s.title, '')) LIKE ?)`, eventAlias),
			pattern, pattern, pattern, pattern, pattern,
		)
	}

	return query
}

func (r *reportRepository) buildRevenueBaseQuery(
	ctx context.Context,
	filter domain.ReportFilter,
) *gorm.DB {
	query := r.db.WithContext(ctx).Table("payments AS p").
		Joins("LEFT JOIN bookings AS b ON b.id = p.booking_id").
		Joins("LEFT JOIN users AS u ON u.id = b.user_id").
		Joins("LEFT JOIN events AS e ON e.id = b.event_id").
		Joins("LEFT JOIN organizers AS o ON o.id = e.organizer_id").
		Joins("LEFT JOIN organizer_profiles AS op ON op.organizer_id = o.id").
		Joins("LEFT JOIN users AS ou ON ou.id = o.user_id").
		Where("(b.id IS NULL OR b.deleted_at IS NULL)")

	query = applyRevenuePaymentFilters(query, filter, "e")

	fromUTC, toUTC := normalizeDateRange(filter.StartDate, filter.EndDate)
	if fromUTC != nil {
		query = query.Where("COALESCE(p.paid_at, p.created_at) >= ?", *fromUTC)
	}
	if toUTC != nil {
		query = query.Where("COALESCE(p.paid_at, p.created_at) <= ?", *toUTC)
	}

	return query
}

func buildPaymentLedgerCreditExpr(accountCode string) string {
	return fmt.Sprintf(`COALESCE((
		SELECT SUM(fle.amount)
		FROM finance_ledger_entries fle
		JOIN finance_journals fj ON fj.id = fle.journal_id
		JOIN finance_accounts fa ON fa.id = fle.account_id
		WHERE fj.source_type = '%s'
		  AND fj.source_id = p.id::text
		  AND fj.transaction_type = '%s'
		  AND fj.financial_event_type = '%s'
		  AND fj.status = '%s'
		  AND fj.is_reversed = FALSE
		  AND fa.code = '%s'
		  AND fle.entry_type = 'CREDIT'
	), 0)`,
		finance.SourceTypePayment,
		finance.TransactionTypePayment,
		finance.FinancialEventTicketSaleCaptured,
		finance.PostingStatusPosted,
		accountCode,
	)
}

func (r *reportRepository) buildRevenueDetailQuery(
	ctx context.Context,
	filter domain.ReportFilter,
) *gorm.DB {
	allocationExpr := buildAllocationStatusExpression()
	orgEarningsExpr := buildPaymentLedgerCreditExpr(finance.AccountCodeOrganizerPayable)
	platformFeeExpr := buildPaymentLedgerCreditExpr(finance.AccountCodePlatformFeeRevenue)
	taxExpr := buildPaymentLedgerCreditExpr(finance.AccountCodeTaxPayable)

	selectClause := fmt.Sprintf(`
		p.id AS payment_id,
		p.booking_id AS booking_id,
		COALESCE(b.booking_number, '') AS booking_number,
		b.event_id AS event_id,
		COALESCE(e.title, '') AS event_title,
		e.organizer_id AS organizer_id,
		COALESCE(NULLIF(TRIM(op.business_name), ''), NULLIF(TRIM(ou.full_name), ''), '') AS organizer_name,
		COALESCE(u.full_name, '') AS customer_name,
		COALESCE(u.email, '') AS customer_email,
		p.amount AS amount,
		%s AS platform_fee,
		%s AS tax,
		%s AS organizer_earnings,
		COALESCE((
			SELECT SUM(r.amount)
			FROM refunds r
			WHERE r.payment_id = p.id AND r.status = 'SUCCESS'
		), 0) AS refunded_amount,
		p.status AS status,
		p.payment_method AS payment_method,
		p.provider AS provider,
		p.transaction_id AS transaction_id,
		(%s) AS allocation_status,
		p.paid_at AS paid_at,
		p.created_at AS created_at
	`, platformFeeExpr, taxExpr, orgEarningsExpr, allocationExpr)

	return r.buildRevenueBaseQuery(ctx, filter).
		Select(selectClause).
		Order("COALESCE(p.paid_at, p.created_at) DESC, p.created_at DESC, p.id DESC")
}

func mapRevenueReportRow(row revenueReportRow) domain.RevenueReportItem {
	netAmount := row.Amount.Sub(row.RefundedAmount)
	if netAmount.IsNegative() {
		netAmount = decimal.Zero
	}
	return domain.RevenueReportItem{
		PaymentID:         row.PaymentID,
		BookingID:         row.BookingID,
		BookingNumber:     row.BookingNumber,
		EventID:           row.EventID,
		EventTitle:        row.EventTitle,
		OrganizerID:       row.OrganizerID,
		OrganizerName:     row.OrganizerName,
		CustomerName:      row.CustomerName,
		CustomerEmail:     row.CustomerEmail,
		Amount:            row.Amount,
		PlatformFee:       row.PlatformFee,
		Tax:               row.Tax,
		OrganizerEarnings: row.OrganizerEarnings,
		RefundedAmount:    row.RefundedAmount,
		NetAmount:         netAmount,
		Status:            domain.PaymentStatus(row.Status),
		Method:            domain.PaymentMethod(row.Method),
		Provider:          domain.PaymentProvider(row.Provider),
		TransactionID:     row.TransactionID,
		AllocationStatus:  domain.AllocationStatus(row.AllocationStatus),
		PaidAt:            row.PaidAt,
		CreatedAt:         row.CreatedAt,
	}
}

func ledgerNetAccountExpr(code string) string {
	return fmt.Sprintf(`COALESCE(SUM(CASE
		WHEN fa.code = '%s' AND fle.entry_type = 'CREDIT' AND fj.financial_event_type = '%s' THEN fle.amount
		WHEN fa.code = '%s' AND fle.entry_type = 'DEBIT' AND (
			fj.financial_event_type IN ('%s', '%s')
			OR (fj.transaction_type = '%s' AND orig_fj.financial_event_type = '%s')
		) THEN -fle.amount
		WHEN fa.code = '%s' AND fle.entry_type = 'CREDIT' AND fj.transaction_type = '%s'
			AND orig_fj.financial_event_type IN ('%s', '%s') THEN fle.amount
		ELSE 0
	END), 0)`,
		code, finance.FinancialEventTicketSaleCaptured,
		code, finance.FinancialEventCustomerRefund, finance.FinancialEventEventCancellationRefund, finance.TransactionTypeReversal, finance.FinancialEventTicketSaleCaptured,
		code, finance.TransactionTypeReversal, finance.FinancialEventCustomerRefund, finance.FinancialEventEventCancellationRefund,
	)
}

func (r *reportRepository) queryLedgerRevenueBreakdown(
	ctx context.Context,
	filter domain.ReportFilter,
) (revenueLedgerSummaryRow, error) {
	var zero revenueLedgerSummaryRow
	upperStatus := strings.ToUpper(strings.TrimSpace(filter.PaymentStatus))
	if upperStatus == "FAILED" || upperStatus == "PENDING" || upperStatus == "REFUND_REQUIRED" {
		return zero, nil
	}

	selectClause := fmt.Sprintf(`
		%s AS organizer_earnings,
		%s AS platform_fee_revenue,
		%s AS tax_liability
	`,
		ledgerNetAccountExpr(finance.AccountCodeOrganizerPayable),
		ledgerNetAccountExpr(finance.AccountCodePlatformFeeRevenue),
		ledgerNetAccountExpr(finance.AccountCodeTaxPayable),
	)

	sourceTypeExpr := "CASE WHEN fj.transaction_type = 'REVERSAL' AND orig_fj.id IS NOT NULL THEN orig_fj.source_type ELSE fj.source_type END"
	sourceIDExpr := "CASE WHEN fj.transaction_type = 'REVERSAL' AND orig_fj.id IS NOT NULL THEN orig_fj.source_id ELSE fj.source_id END"

	paymentMatchSubquery := r.db.WithContext(ctx).Table("payments AS p").
		Select("1").
		Joins("LEFT JOIN bookings AS b ON b.id = p.booking_id").
		Joins("LEFT JOIN users AS u ON u.id = b.user_id").
		Joins("LEFT JOIN events AS e_pay ON e_pay.id = b.event_id").
		Where("(b.id IS NULL OR b.deleted_at IS NULL)").
		Where(fmt.Sprintf(`(
			((%s) = '%s' AND p.id::text = (%s))
			OR
			((%s) = '%s' AND EXISTS (
				SELECT 1 FROM refunds r_src
				WHERE r_src.id::text = (%s)
				  AND r_src.payment_id = p.id
			))
		)`,
			sourceTypeExpr, finance.SourceTypePayment, sourceIDExpr,
			sourceTypeExpr, finance.SourceTypeRefund, sourceIDExpr,
		))
	paymentMatchSubquery = applyRevenuePaymentFilters(paymentMatchSubquery, filter, "e_pay")

	query := r.db.WithContext(ctx).Table("finance_ledger_entries AS fle").
		Select(selectClause).
		Joins("JOIN finance_journals fj ON fj.id = fle.journal_id").
		Joins("LEFT JOIN finance_journals orig_fj ON orig_fj.id = fj.reversal_reference_id").
		Joins("JOIN finance_accounts fa ON fa.id = fle.account_id").
		Where("fa.code IN (?, ?, ?)",
			finance.AccountCodeOrganizerPayable,
			finance.AccountCodePlatformFeeRevenue,
			finance.AccountCodeTaxPayable,
		).
		Where("fj.status = ?", string(finance.PostingStatusPosted)).
		Where("EXISTS (?)", paymentMatchSubquery)

	fromUTC, toUTC := normalizeDateRange(filter.StartDate, filter.EndDate)
	if fromUTC != nil {
		query = query.Where("COALESCE(fj.posted_at, fj.created_at) >= ?", *fromUTC)
	}
	if toUTC != nil {
		query = query.Where("COALESCE(fj.posted_at, fj.created_at) <= ?", *toUTC)
	}

	var res revenueLedgerSummaryRow
	if err := query.Scan(&res).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to query ledger revenue report summary", slog.Any("error", err))
		return zero, err
	}
	return res, nil
}

func (r *reportRepository) queryRevenueSummary(
	ctx context.Context,
	filter domain.ReportFilter,
) (domain.AdminRevenueReportSummary, error) {
	allocationExpr := buildAllocationStatusExpression()
	selectClause := fmt.Sprintf(`
		COUNT(p.id) AS total_transactions,
		COUNT(CASE WHEN p.status = 'SUCCESS' THEN 1 END) AS successful_transactions,
		COUNT(CASE WHEN p.status = 'PENDING' THEN 1 END) AS pending_transactions,
		COUNT(CASE WHEN p.status = 'FAILED' THEN 1 END) AS failed_transactions,
		COUNT(CASE WHEN p.status = 'REFUND_REQUIRED' THEN 1 END) AS refund_required_transactions,
		COUNT(CASE WHEN (%s) = 'UNALLOCATED' THEN 1 END) AS unallocated_captured_count,
		COALESCE(SUM(CASE WHEN %s THEN p.amount ELSE 0 END), 0) AS gross_captured_amount,
		COALESCE(SUM(CASE WHEN %s THEN (
			SELECT COALESCE(SUM(r.amount), 0)
			FROM refunds r
			WHERE r.payment_id = p.id AND r.status = 'SUCCESS'
		) ELSE 0 END), 0) AS total_refunded_amount
	`,
		allocationExpr,
		primaryCapturedPaymentCondition,
		primaryCapturedPaymentCondition,
	)

	var sumRow revenueSummaryRow
	if err := r.buildRevenueBaseQuery(ctx, filter).Select(selectClause).Scan(&sumRow).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to query revenue summary", slog.Any("error", err))
		return domain.AdminRevenueReportSummary{}, err
	}

	ledgerRow, err := r.queryLedgerRevenueBreakdown(ctx, filter)
	if err != nil {
		return domain.AdminRevenueReportSummary{}, err
	}

	netCollections := sumRow.GrossCapturedAmount.Sub(sumRow.TotalRefundedAmount)
	if netCollections.IsNegative() {
		netCollections = decimal.Zero
	}

	return domain.AdminRevenueReportSummary{
		GrossCapturedAmount:        sumRow.GrossCapturedAmount,
		TotalRefundedAmount:        sumRow.TotalRefundedAmount,
		NetCollections:             netCollections,
		PlatformFeeRevenue:         ledgerRow.PlatformFeeRevenue,
		TaxLiability:               ledgerRow.TaxLiability,
		OrganizerEarnings:          ledgerRow.OrganizerEarnings,
		TotalTransactions:          sumRow.TotalTransactions,
		SuccessfulTransactions:     sumRow.SuccessfulTransactions,
		PendingTransactions:        sumRow.PendingTransactions,
		FailedTransactions:         sumRow.FailedTransactions,
		RefundRequiredTransactions: sumRow.RefundRequiredTransactions,
		UnallocatedCapturedCount:   sumRow.UnallocatedCapturedCount,
		Currency:                   finance.CurrencyINR,
	}, nil
}

func (r *reportRepository) GetAdminRevenueReport(
	ctx context.Context,
	filter domain.ReportFilter,
) (*domain.AdminRevenueReportResult, error) {
	summary, err := r.queryRevenueSummary(ctx, filter)
	if err != nil {
		return nil, err
	}

	page, limit, offset := clampReportPagination(filter.Page, filter.Limit)
	totalPages := calcTotalPages(summary.TotalTransactions, limit)

	txList := make([]domain.RevenueReportItem, 0)
	if summary.TotalTransactions > 0 && int64(offset) < summary.TotalTransactions {
		var rows []revenueReportRow
		if err := r.buildRevenueDetailQuery(ctx, filter).Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
			r.logger.ErrorContext(ctx, "failed to query admin revenue transactions", slog.Any("error", err))
			return nil, err
		}
		txList = make([]domain.RevenueReportItem, len(rows))
		for i, row := range rows {
			txList[i] = mapRevenueReportRow(row)
		}
	}

	return &domain.AdminRevenueReportResult{
		Summary:      summary,
		Transactions: txList,
		TotalRecords: summary.TotalTransactions,
		Page:         page,
		Limit:        limit,
		TotalPages:   totalPages,
	}, nil
}

func (r *reportRepository) StreamAdminRevenueReport(
	ctx context.Context,
	filter domain.ReportFilter,
	fn func(domain.RevenueReportItem) error,
) error {
	if fn == nil {
		return nil
	}
	rows, err := r.buildRevenueDetailQuery(ctx, filter).Rows()
	if err != nil {
		r.logger.ErrorContext(ctx, "failed to open admin revenue export stream", slog.Any("error", err))
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var row revenueReportRow
		if err := r.db.ScanRows(rows, &row); err != nil {
			return err
		}
		if err := fn(mapRevenueReportRow(row)); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r *reportRepository) GetOrganizerRevenueReport(
	ctx context.Context,
	organizerID uuid.UUID,
	filter domain.ReportFilter,
) (*domain.OrganizerRevenueReportResult, error) {
	if organizerID == uuid.Nil {
		return nil, domain.ErrInvalidOrganizerID
	}
	filter.OrganizerID = &organizerID

	adminRes, err := r.GetAdminRevenueReport(ctx, filter)
	if err != nil {
		return nil, err
	}

	txs := make([]domain.RevenueReportItem, len(adminRes.Transactions))
	for i, item := range adminRes.Transactions {
		item.OrganizerID = nil
		item.OrganizerName = ""
		txs[i] = item
	}

	return &domain.OrganizerRevenueReportResult{
		Summary: domain.OrganizerRevenueReportSummary{
			GrossCapturedAmount:        adminRes.Summary.GrossCapturedAmount,
			OrganizerEarnings:          adminRes.Summary.OrganizerEarnings,
			PlatformFees:               adminRes.Summary.PlatformFeeRevenue,
			TotalRefundedAmount:        adminRes.Summary.TotalRefundedAmount,
			NetCapturedAmount:          adminRes.Summary.NetCollections,
			TotalTransactions:          adminRes.Summary.TotalTransactions,
			SuccessfulTransactions:     adminRes.Summary.SuccessfulTransactions,
			PendingTransactions:        adminRes.Summary.PendingTransactions,
			FailedTransactions:         adminRes.Summary.FailedTransactions,
			RefundRequiredTransactions: adminRes.Summary.RefundRequiredTransactions,
			Currency:                   finance.CurrencyINR,
		},
		Transactions: txs,
		TotalRecords: adminRes.TotalRecords,
		Page:         adminRes.Page,
		Limit:        adminRes.Limit,
		TotalPages:   adminRes.TotalPages,
	}, nil
}

func (r *reportRepository) StreamOrganizerRevenueReport(
	ctx context.Context,
	organizerID uuid.UUID,
	filter domain.ReportFilter,
	fn func(domain.RevenueReportItem) error,
) error {
	if organizerID == uuid.Nil {
		return domain.ErrInvalidOrganizerID
	}
	filter.OrganizerID = &organizerID
	return r.StreamAdminRevenueReport(ctx, filter, func(item domain.RevenueReportItem) error {
		item.OrganizerID = nil
		item.OrganizerName = ""
		return fn(item)
	})
}

// --- Admin Booking Report ---

type bookingReportRow struct {
	BookingID       uuid.UUID       `gorm:"column:booking_id"`
	BookingNumber   string          `gorm:"column:booking_number"`
	BookingStatus   string          `gorm:"column:booking_status"`
	PaymentStatus   string          `gorm:"column:payment_status"`
	BookedTickets   int             `gorm:"column:booked_tickets"`
	ActiveTickets   int             `gorm:"column:active_tickets"`
	OriginalAmount  decimal.Decimal `gorm:"column:original_amount"`
	CapturedAmount  decimal.Decimal `gorm:"column:captured_amount"`
	RefundedAmount  decimal.Decimal `gorm:"column:refunded_amount"`
	CustomerName    string          `gorm:"column:customer_name"`
	CustomerEmail   string          `gorm:"column:customer_email"`
	EventID         uuid.UUID       `gorm:"column:event_id"`
	EventTitle      string          `gorm:"column:event_title"`
	OrganizerID     uuid.UUID       `gorm:"column:organizer_id"`
	OrganizerName   string          `gorm:"column:organizer_name"`
	CreatedAt       time.Time       `gorm:"column:created_at"`
}

type bookingReportSummaryRow struct {
	TotalBookings              int64           `gorm:"column:total_bookings"`
	ConfirmedBookings          int64           `gorm:"column:confirmed_bookings"`
	PartiallyCancelledBookings int64           `gorm:"column:partially_cancelled_bookings"`
	CancelledBookings          int64           `gorm:"column:cancelled_bookings"`
	PendingBookings            int64           `gorm:"column:pending_bookings"`
	ExpiredBookings            int64           `gorm:"column:expired_bookings"`
	FailedBookings             int64           `gorm:"column:failed_bookings"`
	TotalTicketsSold           int64           `gorm:"column:total_tickets_sold"`
	GrossCapturedAmount        decimal.Decimal `gorm:"column:gross_captured_amount"`
	TotalRefundedAmount        decimal.Decimal `gorm:"column:total_refunded_amount"`
}

func toAdminBookingFilter(filter domain.ReportFilter) domain.AdminBookingFilter {
	return domain.AdminBookingFilter{
		Page:          filter.Page,
		Limit:         filter.Limit,
		EventID:       filter.EventID,
		OrganizerID:   filter.OrganizerID,
		BookingStatus: filter.BookingStatus,
		PaymentStatus: filter.PaymentStatus,
		Search:        filter.Search,
		From:          filter.StartDate,
		To:            filter.EndDate,
	}
}

func (r *reportRepository) buildBookingReportQuery(
	ctx context.Context,
	filter domain.ReportFilter,
) *gorm.DB {
	helper := &bookingRepository{db: r.db, logger: r.logger}
	return helper.buildAdminBookingBaseQuery(ctx, toAdminBookingFilter(filter))
}

func (r *reportRepository) buildBookingReportDetailQuery(
	ctx context.Context,
	filter domain.ReportFilter,
) *gorm.DB {
	selectClause := fmt.Sprintf(`
		b.id AS booking_id,
		b.booking_number AS booking_number,
		b.status AS booking_status,
		COALESCE((
			SELECT p.status
			FROM payments p
			WHERE p.booking_id = b.id
			ORDER BY (p.status = 'SUCCESS') DESC, p.created_at DESC, p.id DESC
			LIMIT 1
		), 'PENDING') AS payment_status,
		COALESCE((SELECT SUM(bi.quantity) FROM booking_items bi WHERE bi.booking_id = b.id), 0) AS booked_tickets,
		(%s) AS active_tickets,
		b.total AS original_amount,
		(%s) AS captured_amount,
		(%s) AS refunded_amount,
		COALESCE(u.full_name, '') AS customer_name,
		COALESCE(u.email, '') AS customer_email,
		e.id AS event_id,
		COALESCE(e.title, '') AS event_title,
		e.organizer_id AS organizer_id,
		COALESCE(NULLIF(TRIM(op.business_name), ''), NULLIF(TRIM(ou.full_name), ''), '') AS organizer_name,
		b.created_at AS created_at
	`,
		authoritativeActiveTicketsForBookingExprSQL,
		primaryCapturedPaymentAmountExprSQL,
		eligibleBookingRefundedAmountExprSQL,
	)

	return r.buildBookingReportQuery(ctx, filter).
		Select(selectClause).
		Order("b.created_at DESC, b.id DESC")
}

func mapBookingReportRow(row bookingReportRow) domain.AdminBookingReportItem {
	netPaid := row.CapturedAmount.Sub(row.RefundedAmount)
	if netPaid.IsNegative() {
		netPaid = decimal.Zero
	}
	return domain.AdminBookingReportItem{
		BookingID:      row.BookingID,
		BookingNumber:  row.BookingNumber,
		BookingStatus:  row.BookingStatus,
		PaymentStatus:  row.PaymentStatus,
		BookedTickets:  row.BookedTickets,
		ActiveTickets:  row.ActiveTickets,
		OriginalAmount: row.OriginalAmount,
		CapturedAmount: row.CapturedAmount,
		RefundedAmount: row.RefundedAmount,
		NetPaidAmount:  netPaid,
		CustomerName:   row.CustomerName,
		CustomerEmail:  row.CustomerEmail,
		EventID:        row.EventID,
		EventTitle:     row.EventTitle,
		OrganizerID:    row.OrganizerID,
		OrganizerName:  row.OrganizerName,
		CreatedAt:      row.CreatedAt,
	}
}

func (r *reportRepository) GetAdminBookingReport(
	ctx context.Context,
	filter domain.ReportFilter,
) (*domain.AdminBookingReportResult, error) {
	summarySelect := fmt.Sprintf(`
		COUNT(b.id) AS total_bookings,
		COUNT(CASE WHEN b.status = 'CONFIRMED' THEN 1 END) AS confirmed_bookings,
		COUNT(CASE WHEN b.status = 'PARTIALLY_CANCELLED' THEN 1 END) AS partially_cancelled_bookings,
		COUNT(CASE WHEN b.status = 'CANCELLED' THEN 1 END) AS cancelled_bookings,
		COUNT(CASE WHEN b.status = 'PENDING' THEN 1 END) AS pending_bookings,
		COUNT(CASE WHEN b.status = 'EXPIRED' THEN 1 END) AS expired_bookings,
		COUNT(CASE WHEN b.status = 'FAILED' THEN 1 END) AS failed_bookings,
		COALESCE(SUM(%s), 0) AS total_tickets_sold,
		COALESCE(SUM(%s), 0) AS gross_captured_amount,
		COALESCE(SUM(%s), 0) AS total_refunded_amount
	`,
		authoritativeActiveTicketsForBookingExprSQL,
		primaryCapturedPaymentAmountExprSQL,
		eligibleBookingRefundedAmountExprSQL,
	)

	var sumRow bookingReportSummaryRow
	if err := r.buildBookingReportQuery(ctx, filter).Select(summarySelect).Scan(&sumRow).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to query admin booking report summary", slog.Any("error", err))
		return nil, err
	}

	page, limit, offset := clampReportPagination(filter.Page, filter.Limit)
	totalPages := calcTotalPages(sumRow.TotalBookings, limit)

	bookings := make([]domain.AdminBookingReportItem, 0)
	if sumRow.TotalBookings > 0 && int64(offset) < sumRow.TotalBookings {
		var rows []bookingReportRow
		if err := r.buildBookingReportDetailQuery(ctx, filter).Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
			r.logger.ErrorContext(ctx, "failed to query admin booking report rows", slog.Any("error", err))
			return nil, err
		}
		bookings = make([]domain.AdminBookingReportItem, len(rows))
		for i, row := range rows {
			bookings[i] = mapBookingReportRow(row)
		}
	}

	netCaptured := computeOrganizerNetCaptured(sumRow.GrossCapturedAmount, sumRow.TotalRefundedAmount)

	return &domain.AdminBookingReportResult{
		Summary: domain.AdminBookingReportSummary{
			TotalBookings:              sumRow.TotalBookings,
			ConfirmedBookings:          sumRow.ConfirmedBookings,
			PartiallyCancelledBookings: sumRow.PartiallyCancelledBookings,
			CancelledBookings:          sumRow.CancelledBookings,
			PendingBookings:            sumRow.PendingBookings,
			ExpiredBookings:            sumRow.ExpiredBookings,
			FailedBookings:             sumRow.FailedBookings,
			TotalTicketsSold:           sumRow.TotalTicketsSold,
			GrossCapturedAmount:        sumRow.GrossCapturedAmount,
			TotalRefundedAmount:        sumRow.TotalRefundedAmount,
			NetCapturedAmount:          netCaptured,
			Currency:                   finance.CurrencyINR,
		},
		Bookings:     bookings,
		TotalRecords: sumRow.TotalBookings,
		Page:         page,
		Limit:        limit,
		TotalPages:   totalPages,
	}, nil
}

func (r *reportRepository) StreamAdminBookingReport(
	ctx context.Context,
	filter domain.ReportFilter,
	fn func(domain.AdminBookingReportItem) error,
) error {
	if fn == nil {
		return nil
	}
	rows, err := r.buildBookingReportDetailQuery(ctx, filter).Rows()
	if err != nil {
		r.logger.ErrorContext(ctx, "failed to open admin booking export stream", slog.Any("error", err))
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var row bookingReportRow
		if err := r.db.ScanRows(rows, &row); err != nil {
			return err
		}
		if err := fn(mapBookingReportRow(row)); err != nil {
			return err
		}
	}
	return rows.Err()
}

// --- Admin Refund Report ---

type refundReportRow struct {
	RefundID        uuid.UUID       `gorm:"column:refund_id"`
	BookingID       uuid.UUID       `gorm:"column:booking_id"`
	BookingNumber   string          `gorm:"column:booking_number"`
	PaymentID       uuid.UUID       `gorm:"column:payment_id"`
	TransactionID   *string         `gorm:"column:transaction_id"`
	GatewayRefundID *string         `gorm:"column:gateway_refund_id"`
	EventID         uuid.UUID       `gorm:"column:event_id"`
	EventTitle      string          `gorm:"column:event_title"`
	OrganizerID     uuid.UUID       `gorm:"column:organizer_id"`
	OrganizerName   string          `gorm:"column:organizer_name"`
	CustomerName    string          `gorm:"column:customer_name"`
	CustomerEmail   string          `gorm:"column:customer_email"`
	PaymentAmount   decimal.Decimal `gorm:"column:payment_amount"`
	RefundAmount    decimal.Decimal `gorm:"column:refund_amount"`
	Reason          string          `gorm:"column:reason"`
	Status          string          `gorm:"column:status"`
	CreatedAt       time.Time       `gorm:"column:created_at"`
	ProcessedAt     *time.Time      `gorm:"column:processed_at"`
}

type refundReportSummaryRow struct {
	TotalRefunds           int64           `gorm:"column:total_refunds"`
	CompletedRefundsCount  int64           `gorm:"column:completed_refunds_count"`
	PendingRefundsCount    int64           `gorm:"column:pending_refunds_count"`
	ProcessingRefundsCount int64           `gorm:"column:processing_refunds_count"`
	FailedRefundsCount     int64           `gorm:"column:failed_refunds_count"`
	CompletedRefundAmount  decimal.Decimal `gorm:"column:completed_refund_amount"`
	PendingRefundAmount    decimal.Decimal `gorm:"column:pending_refund_amount"`
	FailedRefundAmount     decimal.Decimal `gorm:"column:failed_refund_amount"`
}

func (r *reportRepository) buildRefundBaseQuery(
	ctx context.Context,
	filter domain.ReportFilter,
) *gorm.DB {
	query := r.db.WithContext(ctx).Table("refunds AS r").
		Joins("JOIN bookings AS b ON b.id = r.booking_id").
		Joins("JOIN payments AS p ON p.id = r.payment_id").
		Joins("JOIN events AS e ON e.id = b.event_id").
		Joins("LEFT JOIN organizers AS o ON o.id = e.organizer_id").
		Joins("LEFT JOIN organizer_profiles AS op ON op.organizer_id = o.id").
		Joins("LEFT JOIN users AS ou ON ou.id = o.user_id").
		Joins("LEFT JOIN users AS u ON u.id = b.user_id").
		Where("b.deleted_at IS NULL")

	if filter.OrganizerID != nil && *filter.OrganizerID != uuid.Nil {
		query = query.Where("e.organizer_id = ?", *filter.OrganizerID)
	}
	if filter.EventID != nil && *filter.EventID != uuid.Nil {
		query = query.Where("b.event_id = ?", *filter.EventID)
	}
	if filter.RefundStatus != "" && !strings.EqualFold(filter.RefundStatus, "ALL") {
		status := strings.ToUpper(strings.TrimSpace(filter.RefundStatus))
		if status == "COMPLETED" {
			status = string(domain.RefundStatusSuccess)
		}
		query = query.Where("r.status = ?", status)
	}

	fromUTC, toUTC := normalizeDateRange(filter.StartDate, filter.EndDate)
	if fromUTC != nil {
		query = query.Where("COALESCE(r.processed_at, r.created_at) >= ?", *fromUTC)
	}
	if toUTC != nil {
		query = query.Where("COALESCE(r.processed_at, r.created_at) <= ?", *toUTC)
	}

	if trimmed := strings.TrimSpace(filter.Search); trimmed != "" {
		pattern := "%" + strings.ToLower(trimmed) + "%"
		query = query.Where(
			`(LOWER(COALESCE(b.booking_number, '')) LIKE ? OR
			  LOWER(COALESCE(r.gateway_refund_id, '')) LIKE ? OR
			  LOWER(COALESCE(p.transaction_id, '')) LIKE ? OR
			  LOWER(COALESCE(r.reason, '')) LIKE ? OR
			  LOWER(COALESCE(u.full_name, '')) LIKE ? OR
			  LOWER(COALESCE(u.email, '')) LIKE ? OR
			  LOWER(COALESCE(e.title, '')) LIKE ?)`,
			pattern, pattern, pattern, pattern, pattern, pattern, pattern,
		)
	}

	return query
}

func (r *reportRepository) buildRefundDetailQuery(
	ctx context.Context,
	filter domain.ReportFilter,
) *gorm.DB {
	selectClause := `
		r.id AS refund_id,
		b.id AS booking_id,
		b.booking_number AS booking_number,
		p.id AS payment_id,
		p.transaction_id AS transaction_id,
		r.gateway_refund_id AS gateway_refund_id,
		e.id AS event_id,
		COALESCE(e.title, '') AS event_title,
		e.organizer_id AS organizer_id,
		COALESCE(NULLIF(TRIM(op.business_name), ''), NULLIF(TRIM(ou.full_name), ''), '') AS organizer_name,
		COALESCE(u.full_name, '') AS customer_name,
		COALESCE(u.email, '') AS customer_email,
		p.amount AS payment_amount,
		r.amount AS refund_amount,
		r.reason AS reason,
		r.status AS status,
		r.created_at AS created_at,
		r.processed_at AS processed_at
	`
	return r.buildRefundBaseQuery(ctx, filter).
		Select(selectClause).
		Order("COALESCE(r.processed_at, r.created_at) DESC, r.created_at DESC, r.id DESC")
}

func mapRefundReportRow(row refundReportRow) domain.AdminRefundReportItem {
	return domain.AdminRefundReportItem{
		RefundID:        row.RefundID,
		BookingID:       row.BookingID,
		BookingNumber:   row.BookingNumber,
		PaymentID:       row.PaymentID,
		TransactionID:   row.TransactionID,
		GatewayRefundID: row.GatewayRefundID,
		EventID:         row.EventID,
		EventTitle:      row.EventTitle,
		OrganizerID:     row.OrganizerID,
		OrganizerName:   row.OrganizerName,
		CustomerName:    row.CustomerName,
		CustomerEmail:   row.CustomerEmail,
		PaymentAmount:   row.PaymentAmount,
		RefundAmount:    row.RefundAmount,
		Reason:          row.Reason,
		Status:          domain.RefundStatus(row.Status),
		CreatedAt:       row.CreatedAt,
		ProcessedAt:     row.ProcessedAt,
	}
}

func (r *reportRepository) GetAdminRefundReport(
	ctx context.Context,
	filter domain.ReportFilter,
) (*domain.AdminRefundReportResult, error) {
	summarySelect := `
		COUNT(r.id) AS total_refunds,
		COUNT(CASE WHEN r.status = 'SUCCESS' THEN 1 END) AS completed_refunds_count,
		COUNT(CASE WHEN r.status = 'PENDING' THEN 1 END) AS pending_refunds_count,
		COUNT(CASE WHEN r.status = 'PROCESSING' THEN 1 END) AS processing_refunds_count,
		COUNT(CASE WHEN r.status = 'FAILED' THEN 1 END) AS failed_refunds_count,
		COALESCE(SUM(CASE WHEN r.status = 'SUCCESS' THEN r.amount ELSE 0 END), 0) AS completed_refund_amount,
		COALESCE(SUM(CASE WHEN r.status IN ('PENDING', 'PROCESSING') THEN r.amount ELSE 0 END), 0) AS pending_refund_amount,
		COALESCE(SUM(CASE WHEN r.status = 'FAILED' THEN r.amount ELSE 0 END), 0) AS failed_refund_amount
	`

	var sumRow refundReportSummaryRow
	if err := r.buildRefundBaseQuery(ctx, filter).Select(summarySelect).Scan(&sumRow).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to query admin refund report summary", slog.Any("error", err))
		return nil, err
	}

	page, limit, offset := clampReportPagination(filter.Page, filter.Limit)
	totalPages := calcTotalPages(sumRow.TotalRefunds, limit)

	refunds := make([]domain.AdminRefundReportItem, 0)
	if sumRow.TotalRefunds > 0 && int64(offset) < sumRow.TotalRefunds {
		var rows []refundReportRow
		if err := r.buildRefundDetailQuery(ctx, filter).Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
			r.logger.ErrorContext(ctx, "failed to query admin refund report rows", slog.Any("error", err))
			return nil, err
		}
		refunds = make([]domain.AdminRefundReportItem, len(rows))
		for i, row := range rows {
			refunds[i] = mapRefundReportRow(row)
		}
	}

	return &domain.AdminRefundReportResult{
		Summary: domain.AdminRefundReportSummary{
			TotalRefunds:           sumRow.TotalRefunds,
			CompletedRefundsCount:  sumRow.CompletedRefundsCount,
			PendingRefundsCount:    sumRow.PendingRefundsCount,
			ProcessingRefundsCount: sumRow.ProcessingRefundsCount,
			FailedRefundsCount:     sumRow.FailedRefundsCount,
			CompletedRefundAmount:  sumRow.CompletedRefundAmount,
			PendingRefundAmount:    sumRow.PendingRefundAmount,
			FailedRefundAmount:     sumRow.FailedRefundAmount,
			Currency:               finance.CurrencyINR,
		},
		Refunds:      refunds,
		TotalRecords: sumRow.TotalRefunds,
		Page:         page,
		Limit:        limit,
		TotalPages:   totalPages,
	}, nil
}

func (r *reportRepository) StreamAdminRefundReport(
	ctx context.Context,
	filter domain.ReportFilter,
	fn func(domain.AdminRefundReportItem) error,
) error {
	if fn == nil {
		return nil
	}
	rows, err := r.buildRefundDetailQuery(ctx, filter).Rows()
	if err != nil {
		r.logger.ErrorContext(ctx, "failed to open admin refund export stream", slog.Any("error", err))
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var row refundReportRow
		if err := r.db.ScanRows(rows, &row); err != nil {
			return err
		}
		if err := fn(mapRefundReportRow(row)); err != nil {
			return err
		}
	}
	return rows.Err()
}

// --- Event Performance Report (Admin + Organizer) ---

type eventPerfRow struct {
	EventID           uuid.UUID       `gorm:"column:event_id"`
	Title             string          `gorm:"column:title"`
	OrganizerID       uuid.UUID       `gorm:"column:organizer_id"`
	OrganizerName     string          `gorm:"column:organizer_name"`
	CategoryName      string          `gorm:"column:category_name"`
	City              string          `gorm:"column:city"`
	EventType         string          `gorm:"column:event_type"`
	PublicationStatus string          `gorm:"column:publication_status"`
	LifecycleStatus   string          `gorm:"column:lifecycle_status"`
	EventDate         *time.Time      `gorm:"column:event_date"`
	TicketsSold       int64           `gorm:"column:tickets_sold"`
	BookingCount      int64           `gorm:"column:booking_count"`
	CheckedInCount    int64           `gorm:"column:checked_in_count"`
	Capacity          int64           `gorm:"column:capacity"`
	GrossRevenue      decimal.Decimal `gorm:"column:gross_revenue"`
	PlatformFees      decimal.Decimal `gorm:"column:platform_fees"`
	OrganizerEarnings decimal.Decimal `gorm:"column:organizer_earnings"`
	TotalRefunds      decimal.Decimal `gorm:"column:total_refunds"`
}

type eventPerfSummaryRow struct {
	TotalEvents       int64           `gorm:"column:total_events"`
	UpcomingEvents    int64           `gorm:"column:upcoming_events"`
	OngoingEvents     int64           `gorm:"column:ongoing_events"`
	CompletedEvents   int64           `gorm:"column:completed_events"`
	CancelledEvents   int64           `gorm:"column:cancelled_events"`
	DraftEvents       int64           `gorm:"column:draft_events"`
	TotalTicketsSold  int64           `gorm:"column:total_tickets_sold"`
	TotalCheckedIn    int64           `gorm:"column:total_checked_in"`
	TotalBookings     int64           `gorm:"column:total_bookings"`
	TotalCapacity     int64           `gorm:"column:total_capacity"`
	GrossRevenue      decimal.Decimal `gorm:"column:gross_revenue"`
	PlatformFees      decimal.Decimal `gorm:"column:platform_fees"`
	OrganizerEarnings decimal.Decimal `gorm:"column:organizer_earnings"`
	TotalRefunds      decimal.Decimal `gorm:"column:total_refunds"`
}

func (r *reportRepository) applyEventPerfFilters(
	query *gorm.DB,
	filter domain.ReportFilter,
	now time.Time,
	loc *time.Location,
) *gorm.DB {
	if filter.OrganizerID != nil && *filter.OrganizerID != uuid.Nil {
		query = query.Where("e.organizer_id = ?", *filter.OrganizerID)
	}
	if filter.EventID != nil && *filter.EventID != uuid.Nil {
		query = query.Where("e.id = ?", *filter.EventID)
	}
	if cat := strings.TrimSpace(filter.Category); cat != "" && !strings.EqualFold(cat, "ALL") {
		if parsedCat, err := uuid.Parse(cat); err == nil && parsedCat != uuid.Nil {
			query = query.Where("e.category_id = ?", parsedCat)
		} else {
			query = query.Where("LOWER(COALESCE(c.name, '')) = LOWER(?)", cat)
		}
	}
	if city := strings.TrimSpace(filter.City); city != "" && !strings.EqualFold(city, "ALL") {
		cityPattern := "%" + strings.ToLower(city) + "%"
		query = query.Where("(LOWER(COALESCE(v.city, '')) = ? OR LOWER(COALESCE(v.city, '')) LIKE ?)", strings.ToLower(city), cityPattern)
	}
	query = applyEventStatusFilter(query, filter.Status, now, loc)

	tzName := ""
	if loc != nil {
		tzName = loc.String()
	}
	if tzName == "" || tzName == "Local" {
		tzName = domain.DefaultAppTimezone
	}
	effectiveEventDateSQL := "COALESCE(es.event_date, (e.created_at AT TIME ZONE ?)::date)"

	if filter.StartDate != nil {
		startDateStr := filter.StartDate.In(loc).Format("2006-01-02")
		query = query.Where(effectiveEventDateSQL+" >= CAST(? AS date)", tzName, startDateStr)
	}
	if filter.EndDate != nil {
		endDateStr := filter.EndDate.In(loc).Format("2006-01-02")
		query = query.Where(effectiveEventDateSQL+" <= CAST(? AS date)", tzName, endDateStr)
	}
	if trimmed := strings.TrimSpace(filter.Search); trimmed != "" {
		pattern := "%" + strings.ToLower(trimmed) + "%"
		query = query.Where(
			`(LOWER(e.title) LIKE ? OR
			  LOWER(COALESCE(c.name, '')) LIKE ? OR
			  LOWER(COALESCE(v.city, '')) LIKE ? OR
			  LOWER(COALESCE(op.business_name, '')) LIKE ?)`,
			pattern, pattern, pattern, pattern,
		)
	}
	return query
}

func (r *reportRepository) buildEventPerfJoinedQuery(
	ctx context.Context,
	filter domain.ReportFilter,
	nowWall string,
	now time.Time,
	loc *time.Location,
) *gorm.DB {
	bookingAggSQL := fmt.Sprintf(`(
		SELECT
			b.event_id,
			COUNT(CASE WHEN b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED') AND %s THEN 1 END) AS booking_count,
			COALESCE(SUM(%s), 0) AS tickets_sold,
			COALESCE(SUM(%s), 0) AS gross_revenue,
			COALESCE(SUM(%s), 0) AS total_refunds
		FROM bookings b
		WHERE b.deleted_at IS NULL
		GROUP BY b.event_id
	)`,
		authoritativeSuccessfulPaymentExistsSQL,
		authoritativeActiveTicketsForBookingExprSQL,
		primaryCapturedPaymentAmountExprSQL,
		eligibleBookingRefundedAmountExprSQL,
	)

	checkedInAggSQL := `(
		SELECT
			t.event_id,
			COUNT(CASE WHEN t.status = 'USED' THEN 1 END) AS checked_in_count
		FROM tickets t
		JOIN bookings b ON b.id = t.booking_id AND b.deleted_at IS NULL
		GROUP BY t.event_id
	)`

	seatedCapSQL := `(
		SELECT
			sl.event_id,
			COUNT(s.id) AS seated_capacity
		FROM seat_layouts sl
		JOIN seat_sections ss ON ss.seat_layout_id = sl.id
		JOIN seat_rows sr ON sr.section_id = ss.id
		JOIN seats s ON s.row_id = sr.id
		WHERE s.status != 'DISABLED'
		GROUP BY sl.event_id
	)`

	gaCapSQL := `(
		SELECT
			tt.event_id,
			COALESCE(SUM(tt.total_quantity), 0) AS ga_capacity
		FROM ticket_types tt
		GROUP BY tt.event_id
	)`

	ledgerAggSQL := fmt.Sprintf(`(
		SELECT
			fle.event_id,
			%s AS organizer_earnings,
			%s AS platform_fees
		FROM finance_ledger_entries fle
		JOIN finance_journals fj ON fj.id = fle.journal_id
		LEFT JOIN finance_journals orig_fj ON orig_fj.id = fj.reversal_reference_id
		JOIN finance_accounts fa ON fa.id = fle.account_id
		WHERE fj.status = '%s'
		  AND fle.event_id IS NOT NULL
		  AND fa.code IN ('%s', '%s')
		GROUP BY fle.event_id
	)`,
		ledgerNetAccountExpr(finance.AccountCodeOrganizerPayable),
		ledgerNetAccountExpr(finance.AccountCodePlatformFeeRevenue),
		finance.PostingStatusPosted,
		finance.AccountCodeOrganizerPayable,
		finance.AccountCodePlatformFeeRevenue,
	)

	query := r.db.WithContext(ctx).Table("events AS e").
		Joins("LEFT JOIN organizers AS o ON o.id = e.organizer_id").
		Joins("LEFT JOIN organizer_profiles AS op ON op.organizer_id = o.id").
		Joins("LEFT JOIN users AS ou ON ou.id = o.user_id").
		Joins("LEFT JOIN categories AS c ON c.id = e.category_id").
		Joins("LEFT JOIN venues AS v ON v.id = e.venue_id").
		Joins("LEFT JOIN event_schedules AS es ON es.event_id = e.id").
		Joins("LEFT JOIN event_settings AS eset ON eset.event_id = e.id").
		Joins("LEFT JOIN " + bookingAggSQL + " AS b_agg ON b_agg.event_id = e.id").
		Joins("LEFT JOIN " + checkedInAggSQL + " AS t_agg ON t_agg.event_id = e.id").
		Joins("LEFT JOIN " + seatedCapSQL + " AS seat_cap ON seat_cap.event_id = e.id").
		Joins("LEFT JOIN " + gaCapSQL + " AS tt_cap ON tt_cap.event_id = e.id").
		Joins("LEFT JOIN " + ledgerAggSQL + " AS fle_agg ON fle_agg.event_id = e.id")

	return r.applyEventPerfFilters(query, filter, now, loc)
}

func eventCapacityExprSQL() string {
	return `CASE
		WHEN UPPER(COALESCE(eset.seat_layout_type, '')) = 'SEATED' THEN COALESCE(seat_cap.seated_capacity, 0)
		ELSE COALESCE(tt_cap.ga_capacity, 0)
	END`
}

func (r *reportRepository) buildEventPerfDetailQuery(
	ctx context.Context,
	filter domain.ReportFilter,
	now time.Time,
	loc *time.Location,
	nowWall string,
) *gorm.DB {
	selectClause := fmt.Sprintf(`
		e.id AS event_id,
		e.title AS title,
		e.organizer_id AS organizer_id,
		COALESCE(NULLIF(TRIM(op.business_name), ''), NULLIF(TRIM(ou.full_name), ''), '') AS organizer_name,
		COALESCE(c.name, '') AS category_name,
		COALESCE(v.city, '') AS city,
		COALESCE(e.event_type, '') AS event_type,
		e.status AS publication_status,
		%s AS lifecycle_status,
		es.event_date AS event_date,
		COALESCE(b_agg.tickets_sold, 0) AS tickets_sold,
		COALESCE(b_agg.booking_count, 0) AS booking_count,
		COALESCE(t_agg.checked_in_count, 0) AS checked_in_count,
		%s AS capacity,
		COALESCE(b_agg.gross_revenue, 0) AS gross_revenue,
		COALESCE(fle_agg.platform_fees, 0) AS platform_fees,
		COALESCE(fle_agg.organizer_earnings, 0) AS organizer_earnings,
		COALESCE(b_agg.total_refunds, 0) AS total_refunds
	`, eventLifecycleCaseSQL, eventCapacityExprSQL())

	return r.buildEventPerfJoinedQuery(ctx, filter, nowWall, now, loc).
		Select(selectClause, nowWall, nowWall).
		Order("COALESCE(b_agg.gross_revenue, 0) DESC, e.created_at DESC, e.id DESC")
}

func mapEventPerfRow(row eventPerfRow) domain.EventPerformanceReportItem {
	netRev := computeOrganizerNetCaptured(row.GrossRevenue, row.TotalRefunds)
	return domain.EventPerformanceReportItem{
		EventID:           row.EventID,
		Title:             row.Title,
		OrganizerID:       row.OrganizerID,
		OrganizerName:     row.OrganizerName,
		CategoryName:      row.CategoryName,
		City:              row.City,
		EventType:         row.EventType,
		PublicationStatus: row.PublicationStatus,
		LifecycleStatus:   row.LifecycleStatus,
		EventDate:         row.EventDate,
		TicketsSold:       row.TicketsSold,
		BookingCount:      row.BookingCount,
		CheckedInCount:    row.CheckedInCount,
		Capacity:          row.Capacity,
		OccupancyRate:     nullableOccupancyRate(row.TicketsSold, row.Capacity),
		GrossRevenue:      row.GrossRevenue,
		PlatformFees:      row.PlatformFees,
		OrganizerEarnings: row.OrganizerEarnings,
		TotalRefunds:      row.TotalRefunds,
		NetRevenue:        netRev,
	}
}

func (r *reportRepository) GetEventPerformanceReport(
	ctx context.Context,
	filter domain.ReportFilter,
) (*domain.EventPerformanceReportResult, error) {
	now := time.Now()
	loc := r.appLoc()
	nowWall := formatWallClockTimestamp(now, loc)

	summarySelect := fmt.Sprintf(`
		COUNT(e.id) AS total_events,
		COUNT(CASE WHEN (%s) = 'UPCOMING' THEN 1 END) AS upcoming_events,
		COUNT(CASE WHEN (%s) = 'ONGOING' THEN 1 END) AS ongoing_events,
		COUNT(CASE WHEN (%s) = 'COMPLETED' THEN 1 END) AS completed_events,
		COUNT(CASE WHEN e.status = 'CANCELLED' THEN 1 END) AS cancelled_events,
		COUNT(CASE WHEN e.status = 'DRAFT' THEN 1 END) AS draft_events,
		COALESCE(SUM(COALESCE(b_agg.tickets_sold, 0)), 0) AS total_tickets_sold,
		COALESCE(SUM(COALESCE(t_agg.checked_in_count, 0)), 0) AS total_checked_in,
		COALESCE(SUM(COALESCE(b_agg.booking_count, 0)), 0) AS total_bookings,
		COALESCE(SUM(%s), 0) AS total_capacity,
		COALESCE(SUM(COALESCE(b_agg.gross_revenue, 0)), 0) AS gross_revenue,
		COALESCE(SUM(COALESCE(fle_agg.platform_fees, 0)), 0) AS platform_fees,
		COALESCE(SUM(COALESCE(fle_agg.organizer_earnings, 0)), 0) AS organizer_earnings,
		COALESCE(SUM(COALESCE(b_agg.total_refunds, 0)), 0) AS total_refunds
	`,
		eventLifecycleCaseSQL,
		eventLifecycleCaseSQL,
		eventLifecycleCaseSQL,
		eventCapacityExprSQL(),
	)

	var sumRow eventPerfSummaryRow
	if err := r.buildEventPerfJoinedQuery(ctx, filter, nowWall, now, loc).
		Select(summarySelect, nowWall, nowWall, nowWall, nowWall, nowWall, nowWall).
		Scan(&sumRow).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to query event performance report summary", slog.Any("error", err))
		return nil, err
	}

	page, limit, offset := clampReportPagination(filter.Page, filter.Limit)
	totalPages := calcTotalPages(sumRow.TotalEvents, limit)

	events := make([]domain.EventPerformanceReportItem, 0)
	if sumRow.TotalEvents > 0 && int64(offset) < sumRow.TotalEvents {
		var rows []eventPerfRow
		if err := r.buildEventPerfDetailQuery(ctx, filter, now, loc, nowWall).
			Limit(limit).Offset(offset).Scan(&rows).Error; err != nil {
			r.logger.ErrorContext(ctx, "failed to query event performance report rows", slog.Any("error", err))
			return nil, err
		}
		events = make([]domain.EventPerformanceReportItem, len(rows))
		for i, row := range rows {
			events[i] = mapEventPerfRow(row)
		}
	}

	netRevenue := computeOrganizerNetCaptured(sumRow.GrossRevenue, sumRow.TotalRefunds)

	return &domain.EventPerformanceReportResult{
		Summary: domain.EventPerformanceReportSummary{
			TotalEvents:          sumRow.TotalEvents,
			UpcomingEvents:       sumRow.UpcomingEvents,
			OngoingEvents:        sumRow.OngoingEvents,
			CompletedEvents:      sumRow.CompletedEvents,
			CancelledEvents:      sumRow.CancelledEvents,
			DraftEvents:          sumRow.DraftEvents,
			TotalTicketsSold:     sumRow.TotalTicketsSold,
			TotalCheckedIn:       sumRow.TotalCheckedIn,
			TotalBookings:        sumRow.TotalBookings,
			TotalCapacity:        sumRow.TotalCapacity,
			AverageOccupancyRate: nullableOccupancyRate(sumRow.TotalTicketsSold, sumRow.TotalCapacity),
			GrossRevenue:         sumRow.GrossRevenue,
			PlatformFees:         sumRow.PlatformFees,
			OrganizerEarnings:    sumRow.OrganizerEarnings,
			TotalRefunds:         sumRow.TotalRefunds,
			NetRevenue:           netRevenue,
			Currency:             finance.CurrencyINR,
		},
		Events:       events,
		TotalRecords: sumRow.TotalEvents,
		Page:         page,
		Limit:        limit,
		TotalPages:   totalPages,
	}, nil
}

func (r *reportRepository) StreamEventPerformanceReport(
	ctx context.Context,
	filter domain.ReportFilter,
	fn func(domain.EventPerformanceReportItem) error,
) error {
	if fn == nil {
		return nil
	}
	now := time.Now()
	loc := r.appLoc()
	nowWall := formatWallClockTimestamp(now, loc)

	rows, err := r.buildEventPerfDetailQuery(ctx, filter, now, loc, nowWall).Rows()
	if err != nil {
		r.logger.ErrorContext(ctx, "failed to open event performance export stream", slog.Any("error", err))
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var row eventPerfRow
		if err := r.db.ScanRows(rows, &row); err != nil {
			return err
		}
		if err := fn(mapEventPerfRow(row)); err != nil {
			return err
		}
	}
	return rows.Err()
}

// --- Organizer Attendee Event Breakdown ---

type attendeeEventStatsSQLRow struct {
	EventID        uuid.UUID `gorm:"column:event_id"`
	EventTitle     string    `gorm:"column:event_title"`
	TotalAttendees int64     `gorm:"column:total_attendees"`
	CheckedInCount int64     `gorm:"column:checked_in_count"`
	NotCheckedIn   int64     `gorm:"column:not_checked_in_count"`
	CancelledCount int64     `gorm:"column:cancelled_count"`
}

func (r *reportRepository) GetOrganizerAttendeeEventBreakdown(
	ctx context.Context,
	organizerID uuid.UUID,
	filter domain.OrganizerAttendeeFilter,
) ([]domain.OrganizerAttendeeEventStats, error) {
	if organizerID == uuid.Nil {
		return nil, domain.ErrInvalidOrganizerID
	}
	filter.OrganizerID = organizerID

	query := r.db.WithContext(ctx).Table("tickets AS t").
		Joins("JOIN events AS e ON e.id = t.event_id").
		Joins("JOIN bookings AS b ON b.id = t.booking_id").
		Where("e.organizer_id = ?", organizerID).
		Where("b.deleted_at IS NULL")

	if filter.EventID != nil && *filter.EventID != uuid.Nil {
		query = query.Where("t.event_id = ?", *filter.EventID)
	}
	if strings.TrimSpace(filter.Search) != "" {
		pattern := "%" + strings.ToLower(strings.TrimSpace(filter.Search)) + "%"
		query = query.Joins("LEFT JOIN users AS u ON u.id = b.user_id").
			Where(
				"(LOWER(t.ticket_code) LIKE ? OR LOWER(b.booking_number) LIKE ? OR LOWER(u.full_name) LIKE ? OR LOWER(u.email) LIKE ?)",
				pattern, pattern, pattern, pattern,
			)
	}

	var rows []attendeeEventStatsSQLRow
	err := query.Select(`
		e.id AS event_id,
		COALESCE(e.title, '') AS event_title,
		COUNT(t.id) AS total_attendees,
		COUNT(CASE WHEN t.status = 'USED' THEN 1 END) AS checked_in_count,
		COUNT(CASE WHEN t.status = 'VALID' THEN 1 END) AS not_checked_in_count,
		COUNT(CASE WHEN t.status IN ('CANCELLED', 'REFUNDED') THEN 1 END) AS cancelled_count
	`).
		Group("e.id, e.title").
		Order("total_attendees DESC, e.title ASC").
		Scan(&rows).Error
	if err != nil {
		r.logger.ErrorContext(ctx, "failed to query organizer attendee event breakdown", slog.Any("error", err))
		return nil, err
	}

	out := make([]domain.OrganizerAttendeeEventStats, len(rows))
	for i, row := range rows {
		eligible := row.CheckedInCount + row.NotCheckedIn
		out[i] = domain.OrganizerAttendeeEventStats{
			EventID:        row.EventID,
			EventTitle:     row.EventTitle,
			TotalAttendees: row.TotalAttendees,
			CheckedInCount: row.CheckedInCount,
			NotCheckedIn:   row.NotCheckedIn,
			CancelledCount: row.CancelledCount,
			CheckInRate:    percentDecimal(row.CheckedInCount, eligible),
		}
	}
	return out, nil
}
