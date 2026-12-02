package report

import (
	"fmt"
	"strings"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
)

const (
	defaultReportPage  = 1
	maxSafeReportPage  = 100_000
	defaultReportLimit = 10
	maxReportLimit     = 100
)

func normalizeReportPagination(filter *domain.ReportFilter) error {
	if filter.Page < 0 || filter.Page > maxSafeReportPage {
		return fmt.Errorf("%w: page must be between 1 and %d", domain.ErrInvalidReportFilter, maxSafeReportPage)
	}
	if filter.Limit < 0 || filter.Limit > maxReportLimit {
		return fmt.Errorf("%w: limit must be between 1 and %d", domain.ErrInvalidReportFilter, maxReportLimit)
	}
	if filter.Page == 0 {
		filter.Page = defaultReportPage
	}
	if filter.Limit == 0 {
		filter.Limit = defaultReportLimit
	}
	return nil
}

func normalizeDateWindow(filter *domain.ReportFilter) error {
	if filter.StartDate != nil {
		startUTC := filter.StartDate.UTC()
		filter.StartDate = &startUTC
	}
	if filter.EndDate != nil {
		endUTC := filter.EndDate.UTC()
		filter.EndDate = &endUTC
	}
	if filter.StartDate != nil && filter.EndDate != nil && filter.StartDate.After(*filter.EndDate) {
		return domain.ErrInvalidReportDateRange
	}
	return nil
}

func validateOptionalUUID(id *uuid.UUID, field string) error {
	if id != nil && *id == uuid.Nil {
		return fmt.Errorf("%w: %s cannot be empty", domain.ErrInvalidReportFilter, field)
	}
	return nil
}

func validatePaymentStatus(status string, allowBookingRefundAliases bool) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(status))
	if normalized == "" || normalized == "ALL" {
		return normalized, nil
	}
	switch normalized {
	case string(domain.PaymentStatusPending),
		string(domain.PaymentStatusSuccess),
		string(domain.PaymentStatusFailed),
		string(domain.PaymentStatusRefundRequired),
		"REFUNDED":
		return normalized, nil
	case "FULL", "PARTIAL", "PENDING_REFUND":
		if allowBookingRefundAliases {
			return normalized, nil
		}
	}
	return "", fmt.Errorf("%w: invalid paymentStatus %q", domain.ErrInvalidReportFilter, status)
}

func validateBookingStatus(status string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(status))
	if normalized == "" || normalized == "ALL" {
		return normalized, nil
	}
	switch normalized {
	case domain.BookingStatusPending,
		domain.BookingStatusConfirmed,
		domain.BookingStatusPartiallyCancelled,
		domain.BookingStatusCancelled,
		"EXPIRED",
		"FAILED":
		return normalized, nil
	default:
		return "", fmt.Errorf("%w: invalid bookingStatus %q", domain.ErrInvalidReportFilter, status)
	}
}

func validateRefundStatus(status string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(status))
	if normalized == "" || normalized == "ALL" {
		return normalized, nil
	}
	switch normalized {
	case string(domain.RefundStatusPending),
		string(domain.RefundStatusProcessing),
		string(domain.RefundStatusSuccess),
		"COMPLETED",
		string(domain.RefundStatusFailed):
		return normalized, nil
	default:
		return "", fmt.Errorf("%w: invalid refundStatus %q", domain.ErrInvalidReportFilter, status)
	}
}

func validateEventStatus(status string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(status))
	if normalized == "" || normalized == "ALL" {
		return normalized, nil
	}
	switch normalized {
	case "UPCOMING", "ONGOING", "COMPLETED", "CANCELLED", "DRAFT", "PUBLISHED":
		return normalized, nil
	default:
		return "", fmt.Errorf("%w: invalid status %q", domain.ErrInvalidReportFilter, status)
	}
}

func validateCheckInStatus(status string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(status))
	if normalized == "" || normalized == "ALL" {
		return normalized, nil
	}
	switch normalized {
	case "USED", "CHECKED_IN", "VALID", "PENDING", "CANCELLED", "REFUNDED", "CANCELLED_REFUNDED":
		return normalized, nil
	default:
		return "", fmt.Errorf("%w: invalid checkInStatus %q", domain.ErrInvalidReportFilter, status)
	}
}

func sanitizeCommonReportFilter(filter *domain.ReportFilter) error {
	if err := normalizeReportPagination(filter); err != nil {
		return err
	}
	if err := normalizeDateWindow(filter); err != nil {
		return err
	}
	if err := validateOptionalUUID(filter.OrganizerID, "organizerId"); err != nil {
		return err
	}
	if err := validateOptionalUUID(filter.EventID, "eventId"); err != nil {
		return err
	}
	filter.Search = strings.TrimSpace(filter.Search)
	filter.Category = strings.TrimSpace(filter.Category)
	filter.City = strings.TrimSpace(filter.City)
	return nil
}
