package report

import (
	"context"
	"errors"
	"log/slog"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appLogger "github.com/adhithyan443/EventHub/backend/internal/logger"
)

var (
	ErrNilReportRepository = errors.New("report repository cannot be nil")
)

type adminReportUsecase struct {
	reportRepo domain.ReportRepository
	logger     *slog.Logger
}

// NewAdminReportUsecase constructs an AdminReportUsecase backed by ReportRepository.
func NewAdminReportUsecase(
	reportRepo domain.ReportRepository,
	logger *slog.Logger,
) (domain.AdminReportUsecase, error) {
	if reportRepo == nil {
		return nil, ErrNilReportRepository
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &adminReportUsecase{
		reportRepo: reportRepo,
		logger:     appLogger.WithContextRequestID(logger),
	}, nil
}

func (u *adminReportUsecase) validateRevenueFilter(filter *domain.ReportFilter) error {
	if err := sanitizeCommonReportFilter(filter); err != nil {
		return err
	}
	status, err := validatePaymentStatus(filter.PaymentStatus, false)
	if err != nil {
		return err
	}
	filter.PaymentStatus = status
	return nil
}

func (u *adminReportUsecase) validateBookingFilter(filter *domain.ReportFilter) error {
	if err := sanitizeCommonReportFilter(filter); err != nil {
		return err
	}
	bookingStatus, err := validateBookingStatus(filter.BookingStatus)
	if err != nil {
		return err
	}
	filter.BookingStatus = bookingStatus

	paymentStatus, err := validatePaymentStatus(filter.PaymentStatus, true)
	if err != nil {
		return err
	}
	filter.PaymentStatus = paymentStatus
	return nil
}

func (u *adminReportUsecase) validateRefundFilter(filter *domain.ReportFilter) error {
	if err := sanitizeCommonReportFilter(filter); err != nil {
		return err
	}
	refundStatus, err := validateRefundStatus(filter.RefundStatus)
	if err != nil {
		return err
	}
	filter.RefundStatus = refundStatus
	return nil
}

func (u *adminReportUsecase) validateEventFilter(filter *domain.ReportFilter) error {
	if err := sanitizeCommonReportFilter(filter); err != nil {
		return err
	}
	status, err := validateEventStatus(filter.Status)
	if err != nil {
		return err
	}
	filter.Status = status
	return nil
}

func (u *adminReportUsecase) GetRevenueReport(
	ctx context.Context,
	filter domain.ReportFilter,
) (*domain.AdminRevenueReportResult, error) {
	if err := u.validateRevenueFilter(&filter); err != nil {
		return nil, err
	}
	u.logger.InfoContext(ctx, "admin_revenue_report_requested",
		slog.Int("page", filter.Page),
		slog.Int("limit", filter.Limit),
		slog.String("payment_status", filter.PaymentStatus),
		slog.Bool("has_organizer_filter", filter.OrganizerID != nil),
		slog.Bool("has_event_filter", filter.EventID != nil),
	)
	return u.reportRepo.GetAdminRevenueReport(ctx, filter)
}

func (u *adminReportUsecase) StreamRevenueReport(
	ctx context.Context,
	filter domain.ReportFilter,
	fn func(domain.RevenueReportItem) error,
) error {
	if err := u.validateRevenueFilter(&filter); err != nil {
		return err
	}
	u.logger.InfoContext(ctx, "admin_revenue_report_export_requested",
		slog.String("payment_status", filter.PaymentStatus),
		slog.Bool("has_organizer_filter", filter.OrganizerID != nil),
		slog.Bool("has_event_filter", filter.EventID != nil),
	)
	return u.reportRepo.StreamAdminRevenueReport(ctx, filter, fn)
}

func (u *adminReportUsecase) GetBookingReport(
	ctx context.Context,
	filter domain.ReportFilter,
) (*domain.AdminBookingReportResult, error) {
	if err := u.validateBookingFilter(&filter); err != nil {
		return nil, err
	}
	u.logger.InfoContext(ctx, "admin_booking_report_requested",
		slog.Int("page", filter.Page),
		slog.Int("limit", filter.Limit),
		slog.String("booking_status", filter.BookingStatus),
		slog.String("payment_status", filter.PaymentStatus),
	)
	return u.reportRepo.GetAdminBookingReport(ctx, filter)
}

func (u *adminReportUsecase) StreamBookingReport(
	ctx context.Context,
	filter domain.ReportFilter,
	fn func(domain.AdminBookingReportItem) error,
) error {
	if err := u.validateBookingFilter(&filter); err != nil {
		return err
	}
	u.logger.InfoContext(ctx, "admin_booking_report_export_requested",
		slog.String("booking_status", filter.BookingStatus),
		slog.String("payment_status", filter.PaymentStatus),
	)
	return u.reportRepo.StreamAdminBookingReport(ctx, filter, fn)
}

func (u *adminReportUsecase) GetRefundReport(
	ctx context.Context,
	filter domain.ReportFilter,
) (*domain.AdminRefundReportResult, error) {
	if err := u.validateRefundFilter(&filter); err != nil {
		return nil, err
	}
	u.logger.InfoContext(ctx, "admin_refund_report_requested",
		slog.Int("page", filter.Page),
		slog.Int("limit", filter.Limit),
		slog.String("refund_status", filter.RefundStatus),
	)
	return u.reportRepo.GetAdminRefundReport(ctx, filter)
}

func (u *adminReportUsecase) StreamRefundReport(
	ctx context.Context,
	filter domain.ReportFilter,
	fn func(domain.AdminRefundReportItem) error,
) error {
	if err := u.validateRefundFilter(&filter); err != nil {
		return err
	}
	u.logger.InfoContext(ctx, "admin_refund_report_export_requested",
		slog.String("refund_status", filter.RefundStatus),
	)
	return u.reportRepo.StreamAdminRefundReport(ctx, filter, fn)
}

func (u *adminReportUsecase) GetEventPerformanceReport(
	ctx context.Context,
	filter domain.ReportFilter,
) (*domain.EventPerformanceReportResult, error) {
	if err := u.validateEventFilter(&filter); err != nil {
		return nil, err
	}
	u.logger.InfoContext(ctx, "admin_event_performance_report_requested",
		slog.Int("page", filter.Page),
		slog.Int("limit", filter.Limit),
		slog.String("status", filter.Status),
		slog.String("category", filter.Category),
		slog.String("city", filter.City),
	)
	return u.reportRepo.GetEventPerformanceReport(ctx, filter)
}

func (u *adminReportUsecase) StreamEventPerformanceReport(
	ctx context.Context,
	filter domain.ReportFilter,
	fn func(domain.EventPerformanceReportItem) error,
) error {
	if err := u.validateEventFilter(&filter); err != nil {
		return err
	}
	u.logger.InfoContext(ctx, "admin_event_performance_report_export_requested",
		slog.String("status", filter.Status),
		slog.String("category", filter.Category),
		slog.String("city", filter.City),
	)
	return u.reportRepo.StreamEventPerformanceReport(ctx, filter, fn)
}
