package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	ErrInvalidReportDateRange    = errors.New("endDate must not be before startDate")
	ErrInvalidReportFilter       = errors.New("invalid report filter parameter")
	ErrUnauthorizedReportAccess  = errors.New("organizer access required or resource does not belong to organizer")
)

// ReportFilter defines query and pagination criteria shared across Admin and Organizer report endpoints.
type ReportFilter struct {
	StartDate     *time.Time
	EndDate       *time.Time
	OrganizerID   *uuid.UUID
	EventID       *uuid.UUID
	PaymentStatus string
	BookingStatus string
	RefundStatus  string
	CheckInStatus string
	Category      string
	City          string
	Status        string
	Search        string
	Page          int
	Limit         int
}

// --- Admin & Shared Report DTOs ---

type AdminRevenueReportSummary struct {
	GrossCapturedAmount         decimal.Decimal `json:"gross_captured_amount"`
	TotalRefundedAmount         decimal.Decimal `json:"total_refunded_amount"`
	NetCollections              decimal.Decimal `json:"net_collections"`
	PlatformFeeRevenue          decimal.Decimal `json:"platform_fee_revenue"`
	TaxLiability                decimal.Decimal `json:"tax_liability"`
	OrganizerEarnings           decimal.Decimal `json:"organizer_earnings"`
	TotalTransactions           int64           `json:"total_transactions"`
	SuccessfulTransactions      int64           `json:"successful_transactions"`
	PendingTransactions         int64           `json:"pending_transactions"`
	FailedTransactions          int64           `json:"failed_transactions"`
	RefundRequiredTransactions  int64           `json:"refund_required_transactions"`
	UnallocatedCapturedCount    int64           `json:"unallocated_captured_count"`
	Currency                    string          `json:"currency"`
}

type RevenueReportItem struct {
	PaymentID         string           `json:"payment_id"`
	BookingID         string           `json:"booking_id"`
	BookingNumber     string           `json:"booking_number"`
	EventID           *uuid.UUID       `json:"event_id,omitempty"`
	EventTitle        string           `json:"event_title"`
	OrganizerID       *uuid.UUID       `json:"organizer_id,omitempty"`
	OrganizerName     string           `json:"organizer_name,omitempty"`
	CustomerName      string           `json:"customer_name"`
	CustomerEmail     string           `json:"customer_email"`
	Amount            decimal.Decimal  `json:"amount"`
	PlatformFee       decimal.Decimal  `json:"platform_fee"`
	Tax               decimal.Decimal  `json:"tax"`
	OrganizerEarnings decimal.Decimal  `json:"organizer_earnings"`
	RefundedAmount    decimal.Decimal  `json:"refunded_amount"`
	NetAmount         decimal.Decimal  `json:"net_amount"`
	Status            PaymentStatus    `json:"status"`
	Method            PaymentMethod    `json:"method"`
	Provider          PaymentProvider  `json:"provider"`
	TransactionID     *string          `json:"transaction_id,omitempty"`
	AllocationStatus  AllocationStatus `json:"allocation_status"`
	PaidAt            *time.Time       `json:"paid_at,omitempty"`
	CreatedAt         time.Time        `json:"created_at"`
}

type AdminRevenueReportResult struct {
	Summary      AdminRevenueReportSummary `json:"summary"`
	Transactions []RevenueReportItem       `json:"transactions"`
	TotalRecords int64                     `json:"total_records"`
	Page         int                       `json:"page"`
	Limit        int                       `json:"limit"`
	TotalPages   int                       `json:"total_pages"`
}

type AdminBookingReportSummary struct {
	TotalBookings              int64           `json:"total_bookings"`
	ConfirmedBookings          int64           `json:"confirmed_bookings"`
	PartiallyCancelledBookings int64           `json:"partially_cancelled_bookings"`
	CancelledBookings          int64           `json:"cancelled_bookings"`
	PendingBookings            int64           `json:"pending_bookings"`
	ExpiredBookings            int64           `json:"expired_bookings"`
	FailedBookings             int64           `json:"failed_bookings"`
	TotalTicketsSold           int64           `json:"total_tickets_sold"`
	GrossCapturedAmount        decimal.Decimal `json:"gross_captured_amount"`
	TotalRefundedAmount        decimal.Decimal `json:"total_refunded_amount"`
	NetCapturedAmount          decimal.Decimal `json:"net_captured_amount"`
	Currency                   string          `json:"currency"`
}

type AdminBookingReportItem struct {
	BookingID           uuid.UUID       `json:"booking_id"`
	BookingNumber       string          `json:"booking_number"`
	BookingStatus       string          `json:"booking_status"`
	PaymentStatus       string          `json:"payment_status"`
	BookedTickets       int             `json:"booked_tickets"`
	ActiveTickets       int             `json:"active_tickets"`
	OriginalAmount      decimal.Decimal `json:"original_amount"`
	CapturedAmount      decimal.Decimal `json:"captured_amount"`
	RefundedAmount      decimal.Decimal `json:"refunded_amount"`
	NetPaidAmount       decimal.Decimal `json:"net_paid_amount"`
	CustomerName        string          `json:"customer_name"`
	CustomerEmail       string          `json:"customer_email"`
	EventID             uuid.UUID       `json:"event_id"`
	EventTitle          string          `json:"event_title"`
	OrganizerID         uuid.UUID       `json:"organizer_id"`
	OrganizerName       string          `json:"organizer_name"`
	CreatedAt           time.Time       `json:"created_at"`
}

type AdminBookingReportResult struct {
	Summary      AdminBookingReportSummary `json:"summary"`
	Bookings     []AdminBookingReportItem  `json:"bookings"`
	TotalRecords int64                     `json:"total_records"`
	Page         int                       `json:"page"`
	Limit        int                       `json:"limit"`
	TotalPages   int                       `json:"total_pages"`
}

type AdminRefundReportSummary struct {
	TotalRefunds          int64           `json:"total_refunds"`
	CompletedRefundsCount int64           `json:"completed_refunds_count"`
	PendingRefundsCount   int64           `json:"pending_refunds_count"`
	ProcessingRefundsCount int64          `json:"processing_refunds_count"`
	FailedRefundsCount    int64           `json:"failed_refunds_count"`
	CompletedRefundAmount decimal.Decimal `json:"completed_refund_amount"`
	PendingRefundAmount   decimal.Decimal `json:"pending_refund_amount"`
	FailedRefundAmount    decimal.Decimal `json:"failed_refund_amount"`
	Currency              string          `json:"currency"`
}

type AdminRefundReportItem struct {
	RefundID        uuid.UUID       `json:"refund_id"`
	BookingID       uuid.UUID       `json:"booking_id"`
	BookingNumber   string          `json:"booking_number"`
	PaymentID       uuid.UUID       `json:"payment_id"`
	TransactionID   *string         `json:"transaction_id,omitempty"`
	GatewayRefundID *string         `json:"gateway_refund_id,omitempty"`
	EventID         uuid.UUID       `json:"event_id"`
	EventTitle      string          `json:"event_title"`
	OrganizerID     uuid.UUID       `json:"organizer_id"`
	OrganizerName   string          `json:"organizer_name"`
	CustomerName    string          `json:"customer_name"`
	CustomerEmail   string          `json:"customer_email"`
	PaymentAmount   decimal.Decimal `json:"payment_amount"`
	RefundAmount    decimal.Decimal `json:"refund_amount"`
	Reason          string          `json:"reason"`
	Status          RefundStatus    `json:"status"`
	CreatedAt       time.Time       `json:"created_at"`
	ProcessedAt     *time.Time      `json:"processed_at,omitempty"`
}

type AdminRefundReportResult struct {
	Summary      AdminRefundReportSummary `json:"summary"`
	Refunds      []AdminRefundReportItem  `json:"refunds"`
	TotalRecords int64                    `json:"total_records"`
	Page         int                      `json:"page"`
	Limit        int                      `json:"limit"`
	TotalPages   int                      `json:"total_pages"`
}

type EventPerformanceReportSummary struct {
	TotalEvents          int64            `json:"total_events"`
	UpcomingEvents       int64            `json:"upcoming_events"`
	OngoingEvents        int64            `json:"ongoing_events"`
	CompletedEvents      int64            `json:"completed_events"`
	CancelledEvents      int64            `json:"cancelled_events"`
	DraftEvents          int64            `json:"draft_events"`
	TotalTicketsSold     int64            `json:"total_tickets_sold"`
	TotalCheckedIn       int64            `json:"total_checked_in"`
	TotalBookings        int64            `json:"total_bookings"`
	TotalCapacity        int64            `json:"total_capacity"`
	AverageOccupancyRate *decimal.Decimal `json:"average_occupancy_rate"`
	GrossRevenue         decimal.Decimal  `json:"gross_revenue"`
	PlatformFees         decimal.Decimal  `json:"platform_fees"`
	OrganizerEarnings    decimal.Decimal  `json:"organizer_earnings"`
	TotalRefunds         decimal.Decimal  `json:"total_refunds"`
	NetRevenue           decimal.Decimal  `json:"net_revenue"`
	Currency             string           `json:"currency"`
}

type EventPerformanceReportItem struct {
	EventID           uuid.UUID        `json:"event_id"`
	Title             string           `json:"title"`
	OrganizerID       uuid.UUID        `json:"organizer_id"`
	OrganizerName     string           `json:"organizer_name,omitempty"`
	CategoryName      string           `json:"category_name"`
	City              string           `json:"city"`
	EventType         string           `json:"event_type"`
	PublicationStatus string           `json:"publication_status"`
	LifecycleStatus   string           `json:"lifecycle_status"`
	EventDate         *time.Time       `json:"event_date,omitempty"`
	TicketsSold       int64            `json:"tickets_sold"`
	BookingCount      int64            `json:"booking_count"`
	CheckedInCount    int64            `json:"checked_in_count"`
	Capacity          int64            `json:"capacity"`
	OccupancyRate     *decimal.Decimal `json:"occupancy_rate"`
	GrossRevenue      decimal.Decimal  `json:"gross_revenue"`
	PlatformFees      decimal.Decimal  `json:"platform_fees"`
	OrganizerEarnings decimal.Decimal  `json:"organizer_earnings"`
	TotalRefunds      decimal.Decimal  `json:"total_refunds"`
	NetRevenue        decimal.Decimal  `json:"net_revenue"`
}

type EventPerformanceReportResult struct {
	Summary      EventPerformanceReportSummary `json:"summary"`
	Events       []EventPerformanceReportItem  `json:"events"`
	TotalRecords int64                         `json:"total_records"`
	Page         int                           `json:"page"`
	Limit        int                           `json:"limit"`
	TotalPages   int                           `json:"total_pages"`
}

// --- Organizer Report DTOs ---

type OrganizerRevenueReportSummary struct {
	GrossCapturedAmount         decimal.Decimal  `json:"gross_captured_amount"`
	OrganizerEarnings           decimal.Decimal  `json:"organizer_earnings"`
	PlatformFees                decimal.Decimal  `json:"platform_fees"`
	TotalRefundedAmount         decimal.Decimal  `json:"total_refunded_amount"`
	NetCapturedAmount           decimal.Decimal  `json:"net_captured_amount"`
	SettledAmount               *decimal.Decimal `json:"settled_amount,omitempty"`
	PendingSettlementAmount     *decimal.Decimal `json:"pending_settlement_amount,omitempty"`
	AvailableSettlementBalance  *decimal.Decimal `json:"available_settlement_balance,omitempty"`
	TotalTransactions           int64            `json:"total_transactions"`
	SuccessfulTransactions      int64            `json:"successful_transactions"`
	PendingTransactions         int64            `json:"pending_transactions"`
	FailedTransactions          int64            `json:"failed_transactions"`
	RefundRequiredTransactions  int64            `json:"refund_required_transactions"`
	Currency                    string           `json:"currency"`
}

type OrganizerRevenueReportResult struct {
	Summary      OrganizerRevenueReportSummary `json:"summary"`
	Transactions []RevenueReportItem           `json:"transactions"`
	TotalRecords int64                         `json:"total_records"`
	Page         int                           `json:"page"`
	Limit        int                           `json:"limit"`
	TotalPages   int                           `json:"total_pages"`
}

type OrganizerBookingReportResult struct {
	Summary      OrganizerBookingStats      `json:"summary"`
	Bookings     []OrganizerBookingListItem `json:"bookings"`
	TotalRecords int64                      `json:"total_records"`
	Page         int                        `json:"page"`
	Limit        int                        `json:"limit"`
	TotalPages   int                        `json:"total_pages"`
}

type OrganizerAttendeeEventStats struct {
	EventID         uuid.UUID        `json:"event_id"`
	EventTitle      string           `json:"event_title"`
	TotalAttendees  int64            `json:"total_attendees"`
	CheckedInCount  int64            `json:"checked_in_count"`
	NotCheckedIn    int64            `json:"not_checked_in_count"`
	CancelledCount  int64            `json:"cancelled_count"`
	CheckInRate     decimal.Decimal  `json:"check_in_rate"`
}

type OrganizerAttendeeReportResult struct {
	Summary        OrganizerAttendeeStats        `json:"summary"`
	EventBreakdown []OrganizerAttendeeEventStats `json:"event_breakdown"`
	Attendees      []OrganizerAttendeeListItem   `json:"attendees"`
	TotalRecords   int64                         `json:"total_records"`
	Page           int                           `json:"page"`
	Limit          int                           `json:"limit"`
	TotalPages     int                           `json:"total_pages"`
}

// --- Repository & Usecase Interfaces ---

type ReportRepository interface {
	GetAdminRevenueReport(ctx context.Context, filter ReportFilter) (*AdminRevenueReportResult, error)
	StreamAdminRevenueReport(ctx context.Context, filter ReportFilter, fn func(RevenueReportItem) error) error

	GetAdminBookingReport(ctx context.Context, filter ReportFilter) (*AdminBookingReportResult, error)
	StreamAdminBookingReport(ctx context.Context, filter ReportFilter, fn func(AdminBookingReportItem) error) error

	GetAdminRefundReport(ctx context.Context, filter ReportFilter) (*AdminRefundReportResult, error)
	StreamAdminRefundReport(ctx context.Context, filter ReportFilter, fn func(AdminRefundReportItem) error) error

	GetEventPerformanceReport(ctx context.Context, filter ReportFilter) (*EventPerformanceReportResult, error)
	StreamEventPerformanceReport(ctx context.Context, filter ReportFilter, fn func(EventPerformanceReportItem) error) error

	GetOrganizerRevenueReport(ctx context.Context, organizerID uuid.UUID, filter ReportFilter) (*OrganizerRevenueReportResult, error)
	StreamOrganizerRevenueReport(ctx context.Context, organizerID uuid.UUID, filter ReportFilter, fn func(RevenueReportItem) error) error

	GetOrganizerAttendeeEventBreakdown(ctx context.Context, organizerID uuid.UUID, filter OrganizerAttendeeFilter) ([]OrganizerAttendeeEventStats, error)
}

type AdminReportUsecase interface {
	GetRevenueReport(ctx context.Context, filter ReportFilter) (*AdminRevenueReportResult, error)
	StreamRevenueReport(ctx context.Context, filter ReportFilter, fn func(RevenueReportItem) error) error

	GetBookingReport(ctx context.Context, filter ReportFilter) (*AdminBookingReportResult, error)
	StreamBookingReport(ctx context.Context, filter ReportFilter, fn func(AdminBookingReportItem) error) error

	GetRefundReport(ctx context.Context, filter ReportFilter) (*AdminRefundReportResult, error)
	StreamRefundReport(ctx context.Context, filter ReportFilter, fn func(AdminRefundReportItem) error) error

	GetEventPerformanceReport(ctx context.Context, filter ReportFilter) (*EventPerformanceReportResult, error)
	StreamEventPerformanceReport(ctx context.Context, filter ReportFilter, fn func(EventPerformanceReportItem) error) error
}

type OrganizerReportUsecase interface {
	GetRevenueReport(ctx context.Context, userID uuid.UUID, filter ReportFilter) (*OrganizerRevenueReportResult, error)
	StreamRevenueReport(ctx context.Context, userID uuid.UUID, filter ReportFilter, fn func(RevenueReportItem) error) error

	GetEventPerformanceReport(ctx context.Context, userID uuid.UUID, filter ReportFilter) (*EventPerformanceReportResult, error)
	StreamEventPerformanceReport(ctx context.Context, userID uuid.UUID, filter ReportFilter, fn func(EventPerformanceReportItem) error) error

	GetBookingReport(ctx context.Context, userID uuid.UUID, filter ReportFilter) (*OrganizerBookingReportResult, error)
	StreamBookingReport(ctx context.Context, userID uuid.UUID, filter ReportFilter, fn func(OrganizerBookingListItem) error) error

	GetAttendeeReport(ctx context.Context, userID uuid.UUID, filter ReportFilter) (*OrganizerAttendeeReportResult, error)
	StreamAttendeeReport(ctx context.Context, userID uuid.UUID, filter ReportFilter, fn func(OrganizerAttendeeListItem) error) error
}
