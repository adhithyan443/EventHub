package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
	appLogger "github.com/adhithyan443/EventHub/backend/internal/logger"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ReportHandler serves Admin and Organizer reporting & CSV export endpoints.
type ReportHandler struct {
	adminUC     domain.AdminReportUsecase
	organizerUC domain.OrganizerReportUsecase
	logger      *slog.Logger
	appLocation *time.Location
}

// NewReportHandler constructs a ReportHandler with Admin and Organizer report usecases.
func NewReportHandler(
	adminUC domain.AdminReportUsecase,
	organizerUC domain.OrganizerReportUsecase,
	logger *slog.Logger,
) *ReportHandler {
	if logger == nil {
		logger = slog.Default()
	}
	defaultLoc, _ := domain.LoadEventLocation("")
	return &ReportHandler{
		adminUC:     adminUC,
		organizerUC: organizerUC,
		logger:      appLogger.WithContextRequestID(logger),
		appLocation: defaultLoc,
	}
}

// SetAppLocation configures the business timezone used to interpret YYYY-MM-DD calendar filters.
func (h *ReportHandler) SetAppLocation(loc *time.Location) {
	if loc != nil {
		h.appLocation = loc
	}
}

func (h *ReportHandler) appLoc() *time.Location {
	if h != nil && h.appLocation != nil {
		return h.appLocation
	}
	loc, _ := domain.LoadEventLocation("")
	if loc == nil {
		return time.UTC
	}
	return loc
}

func parseReportDateParam(val string, endOfDay bool, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	if t, err := time.Parse(time.RFC3339, val); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.ParseInLocation("2006-01-02", val, loc); err == nil {
		if endOfDay {
			return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999_999_999, loc).UTC(), nil
		}
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).UTC(), nil
	}
	return time.Time{}, errors.New("unsupported date format")
}

func firstNonEmptyQuery(ctx *gin.Context, keys ...string) string {
	for _, k := range keys {
		if val := strings.TrimSpace(ctx.Query(k)); val != "" {
			return val
		}
	}
	return ""
}

func (h *ReportHandler) parseReportFilter(ctx *gin.Context, allowOrganizerParam bool) (domain.ReportFilter, error) {
	page := 1
	limit := 10

	if value := strings.TrimSpace(ctx.Query("page")); value != "" {
		parsedPage, err := strconv.Atoi(value)
		if err != nil || parsedPage < 1 || parsedPage > 100000 {
			return domain.ReportFilter{}, appErrors.NewValidationError("invalid page parameter, must be between 1 and 100000")
		}
		page = parsedPage
	}

	if value := strings.TrimSpace(ctx.Query("limit")); value != "" {
		parsedLimit, err := strconv.Atoi(value)
		if err != nil || parsedLimit < 1 || parsedLimit > 100 {
			return domain.ReportFilter{}, appErrors.NewValidationError("invalid limit parameter, must be between 1 and 100")
		}
		limit = parsedLimit
	}

	var organizerID *uuid.UUID
	if allowOrganizerParam {
		if orgParam := firstNonEmptyQuery(ctx, "organizerId", "organizer_id"); orgParam != "" {
			parsedOrgID, err := uuid.Parse(orgParam)
			if err != nil || parsedOrgID == uuid.Nil {
				return domain.ReportFilter{}, appErrors.NewValidationError("invalid organizerId parameter, must be a valid UUID")
			}
			organizerID = &parsedOrgID
		}
	}

	var eventID *uuid.UUID
	if eventParam := firstNonEmptyQuery(ctx, "eventId", "event_id"); eventParam != "" {
		parsedEventID, err := uuid.Parse(eventParam)
		if err != nil || parsedEventID == uuid.Nil {
			return domain.ReportFilter{}, appErrors.NewValidationError("invalid eventId parameter, must be a valid UUID")
		}
		eventID = &parsedEventID
	}

	filter := domain.ReportFilter{
		Page:          page,
		Limit:         limit,
		OrganizerID:   organizerID,
		EventID:       eventID,
		PaymentStatus: firstNonEmptyQuery(ctx, "paymentStatus", "payment_status"),
		BookingStatus: firstNonEmptyQuery(ctx, "bookingStatus", "booking_status"),
		RefundStatus:  firstNonEmptyQuery(ctx, "refundStatus", "refund_status"),
		CheckInStatus: firstNonEmptyQuery(ctx, "checkInStatus", "check_in_status"),
		Category:      strings.TrimSpace(ctx.Query("category")),
		City:          strings.TrimSpace(ctx.Query("city")),
		Status:        strings.TrimSpace(ctx.Query("status")),
		Search:        strings.TrimSpace(ctx.Query("search")),
	}

	loc := h.appLoc()
	if startParam := firstNonEmptyQuery(ctx, "startDate", "start_date", "from"); startParam != "" {
		parsedStart, err := parseReportDateParam(startParam, false, loc)
		if err != nil {
			return domain.ReportFilter{}, appErrors.NewValidationError("invalid startDate parameter, expected RFC3339 or YYYY-MM-DD")
		}
		filter.StartDate = &parsedStart
	}

	if endParam := firstNonEmptyQuery(ctx, "endDate", "end_date", "to"); endParam != "" {
		parsedEnd, err := parseReportDateParam(endParam, true, loc)
		if err != nil {
			return domain.ReportFilter{}, appErrors.NewValidationError("invalid endDate parameter, expected RFC3339 or YYYY-MM-DD")
		}
		filter.EndDate = &parsedEnd
	}

	return filter, nil
}

func (h *ReportHandler) mapReportError(ctx *gin.Context, op string, err error) {
	reqCtx := contextWithRequestID(ctx)
	reqID := getRequestID(ctx)
	switch {
	case errors.Is(err, domain.ErrUnauthorizedReportAccess):
		h.logger.WarnContext(reqCtx, op+"_forbidden",
			slog.String("request_id", reqID),
			slog.String("path", ctx.Request.URL.Path),
			slog.Any("error", err),
		)
		ctx.Error(appErrors.NewForbiddenError(err.Error()))
	case errors.Is(err, domain.ErrEventNotFound),
		errors.Is(err, domain.ErrOrganizerNotFound):
		h.logger.WarnContext(reqCtx, op+"_not_found",
			slog.String("request_id", reqID),
			slog.String("path", ctx.Request.URL.Path),
			slog.Any("error", err),
		)
		ctx.Error(appErrors.NewNotFoundError(err.Error()))
	case errors.Is(err, domain.ErrInvalidReportDateRange),
		errors.Is(err, domain.ErrInvalidReportFilter):
		h.logger.WarnContext(reqCtx, op+"_validation_error",
			slog.String("request_id", reqID),
			slog.String("path", ctx.Request.URL.Path),
			slog.Any("error", err),
		)
		ctx.Error(appErrors.NewValidationError(err.Error()))
	default:
		h.logger.ErrorContext(reqCtx, op+"_internal_error",
			slog.String("request_id", reqID),
			slog.String("path", ctx.Request.URL.Path),
			slog.Any("error", err),
		)
		ctx.Error(appErrors.NewInternalError("internal server error"))
	}
}

// --- Admin Report Handlers ---

func (h *ReportHandler) GetAdminRevenueReport(ctx *gin.Context) {
	filter, err := h.parseReportFilter(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := h.adminUC.GetRevenueReport(contextWithRequestID(ctx), filter)
	if err != nil {
		h.mapReportError(ctx, "admin_revenue_report", err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *ReportHandler) ExportAdminRevenueReport(ctx *gin.Context) {
	filter, err := h.parseReportFilter(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	headers := []string{
		"Payment ID", "Booking Ref", "Event Title", "Organizer Name",
		"Customer Name", "Customer Email", "Gross Amount (INR)",
		"Platform Fee (INR)", "Tax (INR)", "Organizer Earnings (INR)",
		"Refunded Amount (INR)", "Net Collections (INR)", "Payment Status",
		"Method", "Provider", "Transaction ID", "Allocation Status", "Paid At", "Created At",
	}
	streamCSVResponse(
		ctx,
		h.logger,
		"export_admin_revenue_report",
		buildReportCSVFilename("admin-revenue-report", filter.EventID),
		headers,
		func(writeRow func([]string) error) error {
			return h.adminUC.StreamRevenueReport(contextWithRequestID(ctx), filter, func(item domain.RevenueReportItem) error {
				txID := ""
				if item.TransactionID != nil {
					txID = *item.TransactionID
				}
				paidAt := ""
				if item.PaidAt != nil && !item.PaidAt.IsZero() {
					paidAt = item.PaidAt.UTC().Format("2006-01-02 15:04:05 UTC")
				}
				return writeRow([]string{
					sanitizeCSVCell(item.PaymentID),
					sanitizeCSVCell(item.BookingNumber),
					sanitizeCSVCell(item.EventTitle),
					sanitizeCSVCell(item.OrganizerName),
					sanitizeCSVCell(item.CustomerName),
					sanitizeCSVCell(item.CustomerEmail),
					item.Amount.StringFixed(2),
					item.PlatformFee.StringFixed(2),
					item.Tax.StringFixed(2),
					item.OrganizerEarnings.StringFixed(2),
					item.RefundedAmount.StringFixed(2),
					item.NetAmount.StringFixed(2),
					sanitizeCSVCell(string(item.Status)),
					sanitizeCSVCell(string(item.Method)),
					sanitizeCSVCell(string(item.Provider)),
					sanitizeCSVCell(txID),
					sanitizeCSVCell(string(item.AllocationStatus)),
					sanitizeCSVCell(paidAt),
					sanitizeCSVCell(item.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC")),
				})
			})
		},
		func(err error) { h.mapReportError(ctx, "export_admin_revenue_report", err) },
	)
}

func (h *ReportHandler) GetAdminBookingReport(ctx *gin.Context) {
	filter, err := h.parseReportFilter(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := h.adminUC.GetBookingReport(contextWithRequestID(ctx), filter)
	if err != nil {
		h.mapReportError(ctx, "admin_booking_report", err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *ReportHandler) ExportAdminBookingReport(ctx *gin.Context) {
	filter, err := h.parseReportFilter(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	headers := []string{
		"Booking Ref", "Booking Status", "Payment Status", "Booked Tickets",
		"Active Tickets", "Original Total (INR)", "Captured Amount (INR)",
		"Refunded Amount (INR)", "Net Paid (INR)", "Customer Name", "Customer Email",
		"Event Title", "Organizer Name", "Created At",
	}
	streamCSVResponse(
		ctx,
		h.logger,
		"export_admin_booking_report",
		buildReportCSVFilename("admin-booking-report", filter.EventID),
		headers,
		func(writeRow func([]string) error) error {
			return h.adminUC.StreamBookingReport(contextWithRequestID(ctx), filter, func(item domain.AdminBookingReportItem) error {
				return writeRow([]string{
					sanitizeCSVCell(item.BookingNumber),
					sanitizeCSVCell(item.BookingStatus),
					sanitizeCSVCell(item.PaymentStatus),
					strconv.Itoa(item.BookedTickets),
					strconv.Itoa(item.ActiveTickets),
					item.OriginalAmount.StringFixed(2),
					item.CapturedAmount.StringFixed(2),
					item.RefundedAmount.StringFixed(2),
					item.NetPaidAmount.StringFixed(2),
					sanitizeCSVCell(item.CustomerName),
					sanitizeCSVCell(item.CustomerEmail),
					sanitizeCSVCell(item.EventTitle),
					sanitizeCSVCell(item.OrganizerName),
					sanitizeCSVCell(item.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC")),
				})
			})
		},
		func(err error) { h.mapReportError(ctx, "export_admin_booking_report", err) },
	)
}

func (h *ReportHandler) GetAdminRefundReport(ctx *gin.Context) {
	filter, err := h.parseReportFilter(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := h.adminUC.GetRefundReport(contextWithRequestID(ctx), filter)
	if err != nil {
		h.mapReportError(ctx, "admin_refund_report", err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *ReportHandler) ExportAdminRefundReport(ctx *gin.Context) {
	filter, err := h.parseReportFilter(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	headers := []string{
		"Refund ID", "Booking Ref", "Payment ID", "Transaction ID",
		"Gateway Refund ID", "Event Title", "Organizer Name",
		"Customer Name", "Customer Email", "Payment Amount (INR)",
		"Refund Amount (INR)", "Refund Status", "Reason", "Requested At", "Processed At",
	}
	streamCSVResponse(
		ctx,
		h.logger,
		"export_admin_refund_report",
		buildReportCSVFilename("admin-refund-report", filter.EventID),
		headers,
		func(writeRow func([]string) error) error {
			return h.adminUC.StreamRefundReport(contextWithRequestID(ctx), filter, func(item domain.AdminRefundReportItem) error {
				txID := ""
				if item.TransactionID != nil {
					txID = *item.TransactionID
				}
				gatewayRefundID := ""
				if item.GatewayRefundID != nil {
					gatewayRefundID = *item.GatewayRefundID
				}
				processedAt := ""
				if item.ProcessedAt != nil && !item.ProcessedAt.IsZero() {
					processedAt = item.ProcessedAt.UTC().Format("2006-01-02 15:04:05 UTC")
				}
				return writeRow([]string{
					sanitizeCSVCell(item.RefundID.String()),
					sanitizeCSVCell(item.BookingNumber),
					sanitizeCSVCell(item.PaymentID.String()),
					sanitizeCSVCell(txID),
					sanitizeCSVCell(gatewayRefundID),
					sanitizeCSVCell(item.EventTitle),
					sanitizeCSVCell(item.OrganizerName),
					sanitizeCSVCell(item.CustomerName),
					sanitizeCSVCell(item.CustomerEmail),
					item.PaymentAmount.StringFixed(2),
					item.RefundAmount.StringFixed(2),
					sanitizeCSVCell(string(item.Status)),
					sanitizeCSVCell(item.Reason),
					sanitizeCSVCell(item.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC")),
					sanitizeCSVCell(processedAt),
				})
			})
		},
		func(err error) { h.mapReportError(ctx, "export_admin_refund_report", err) },
	)
}

func (h *ReportHandler) GetAdminEventPerformanceReport(ctx *gin.Context) {
	filter, err := h.parseReportFilter(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := h.adminUC.GetEventPerformanceReport(contextWithRequestID(ctx), filter)
	if err != nil {
		h.mapReportError(ctx, "admin_event_performance_report", err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *ReportHandler) ExportAdminEventPerformanceReport(ctx *gin.Context) {
	filter, err := h.parseReportFilter(ctx, true)
	if err != nil {
		ctx.Error(err)
		return
	}
	streamEventPerformanceCSV(ctx, h.logger, "export_admin_event_performance_report", "admin-event-performance-report", filter.EventID,
		func(fn func(domain.EventPerformanceReportItem) error) error {
			return h.adminUC.StreamEventPerformanceReport(contextWithRequestID(ctx), filter, fn)
		},
		func(err error) { h.mapReportError(ctx, "export_admin_event_performance_report", err) },
		true,
	)
}

// --- Organizer Report Handlers ---

func (h *ReportHandler) GetOrganizerRevenueReport(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	filter, err := h.parseReportFilter(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := h.organizerUC.GetRevenueReport(contextWithRequestID(ctx), userID, filter)
	if err != nil {
		h.mapReportError(ctx, "organizer_revenue_report", err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *ReportHandler) ExportOrganizerRevenueReport(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	filter, err := h.parseReportFilter(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	headers := []string{
		"Payment ID", "Booking Ref", "Event Title", "Customer Name", "Customer Email",
		"Gross Amount (INR)", "Platform Fee (INR)", "Tax (INR)", "Organizer Earnings (INR)",
		"Refunded Amount (INR)", "Net Amount (INR)", "Payment Status", "Method",
		"Transaction ID", "Allocation Status", "Paid At", "Created At",
	}
	streamCSVResponse(
		ctx,
		h.logger,
		"export_organizer_revenue_report",
		buildReportCSVFilename("organizer-revenue-report", filter.EventID),
		headers,
		func(writeRow func([]string) error) error {
			return h.organizerUC.StreamRevenueReport(contextWithRequestID(ctx), userID, filter, func(item domain.RevenueReportItem) error {
				txID := ""
				if item.TransactionID != nil {
					txID = *item.TransactionID
				}
				paidAt := ""
				if item.PaidAt != nil && !item.PaidAt.IsZero() {
					paidAt = item.PaidAt.UTC().Format("2006-01-02 15:04:05 UTC")
				}
				return writeRow([]string{
					sanitizeCSVCell(item.PaymentID),
					sanitizeCSVCell(item.BookingNumber),
					sanitizeCSVCell(item.EventTitle),
					sanitizeCSVCell(item.CustomerName),
					sanitizeCSVCell(item.CustomerEmail),
					item.Amount.StringFixed(2),
					item.PlatformFee.StringFixed(2),
					item.Tax.StringFixed(2),
					item.OrganizerEarnings.StringFixed(2),
					item.RefundedAmount.StringFixed(2),
					item.NetAmount.StringFixed(2),
					sanitizeCSVCell(string(item.Status)),
					sanitizeCSVCell(string(item.Method)),
					sanitizeCSVCell(txID),
					sanitizeCSVCell(string(item.AllocationStatus)),
					sanitizeCSVCell(paidAt),
					sanitizeCSVCell(item.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC")),
				})
			})
		},
		func(err error) { h.mapReportError(ctx, "export_organizer_revenue_report", err) },
	)
}

func (h *ReportHandler) GetOrganizerEventPerformanceReport(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	filter, err := h.parseReportFilter(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := h.organizerUC.GetEventPerformanceReport(contextWithRequestID(ctx), userID, filter)
	if err != nil {
		h.mapReportError(ctx, "organizer_event_performance_report", err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *ReportHandler) ExportOrganizerEventPerformanceReport(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	filter, err := h.parseReportFilter(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	streamEventPerformanceCSV(ctx, h.logger, "export_organizer_event_performance_report", "organizer-event-performance-report", filter.EventID,
		func(fn func(domain.EventPerformanceReportItem) error) error {
			return h.organizerUC.StreamEventPerformanceReport(contextWithRequestID(ctx), userID, filter, fn)
		},
		func(err error) { h.mapReportError(ctx, "export_organizer_event_performance_report", err) },
		false,
	)
}

func (h *ReportHandler) GetOrganizerBookingReport(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	filter, err := h.parseReportFilter(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := h.organizerUC.GetBookingReport(contextWithRequestID(ctx), userID, filter)
	if err != nil {
		h.mapReportError(ctx, "organizer_booking_report", err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *ReportHandler) ExportOrganizerBookingReport(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	filter, err := h.parseReportFilter(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	headers := []string{
		"Booking Ref", "Created At", "Customer Name", "Customer Email",
		"Event Title", "Event Format", "Tickets", "Original Total (INR)",
		"Booking Status", "Payment Status", "Payment Method", "Refund Status",
	}
	streamCSVResponse(
		ctx,
		h.logger,
		"export_organizer_booking_report",
		buildReportCSVFilename("organizer-booking-report", filter.EventID),
		headers,
		func(writeRow func([]string) error) error {
			return h.organizerUC.StreamBookingReport(contextWithRequestID(ctx), userID, filter, func(item domain.OrganizerBookingListItem) error {
				return writeRow([]string{
					sanitizeCSVCell(item.BookingNumber),
					sanitizeCSVCell(item.CreatedAt.UTC().Format("2006-01-02 15:04:05 UTC")),
					sanitizeCSVCell(item.Customer.FullName),
					sanitizeCSVCell(item.Customer.Email),
					sanitizeCSVCell(item.Event.Title),
					sanitizeCSVCell(item.Event.EventType),
					strconv.Itoa(item.TicketCount),
					item.OriginalBookingTotal.StringFixed(2),
					sanitizeCSVCell(item.BookingStatus),
					sanitizeCSVCell(item.PaymentStatus),
					sanitizeCSVCell(item.PaymentMethod),
					sanitizeCSVCell(item.RefundStatus),
				})
			})
		},
		func(err error) { h.mapReportError(ctx, "export_organizer_booking_report", err) },
	)
}

func (h *ReportHandler) GetOrganizerAttendeeReport(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	filter, err := h.parseReportFilter(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	res, err := h.organizerUC.GetAttendeeReport(contextWithRequestID(ctx), userID, filter)
	if err != nil {
		h.mapReportError(ctx, "organizer_attendee_report", err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func (h *ReportHandler) ExportOrganizerAttendeeReport(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	filter, err := h.parseReportFilter(ctx, false)
	if err != nil {
		ctx.Error(err)
		return
	}
	streamCSVResponse(
		ctx,
		h.logger,
		"export_organizer_attendee_report",
		buildReportCSVFilename("organizer-attendee-report", filter.EventID),
		attendeeCSVHeaders,
		func(writeRow func([]string) error) error {
			return h.organizerUC.StreamAttendeeReport(contextWithRequestID(ctx), userID, filter, func(item domain.OrganizerAttendeeListItem) error {
				seatOrAdmission := item.SeatLabel
				if strings.TrimSpace(seatOrAdmission) == "" {
					if item.AdmissionNumber > 0 {
						seatOrAdmission = fmt.Sprintf("Admission #%d", item.AdmissionNumber)
					} else {
						seatOrAdmission = "-"
					}
				}
				checkedInAt := ""
				if item.UsedAt != nil && !item.UsedAt.IsZero() {
					checkedInAt = item.UsedAt.UTC().Format("2006-01-02 15:04:05 UTC")
				}
				issuedAt := ""
				if !item.IssuedAt.IsZero() {
					issuedAt = item.IssuedAt.UTC().Format("2006-01-02 15:04:05 UTC")
				}
				return writeRow([]string{
					sanitizeCSVCell(item.TicketCode),
					sanitizeCSVCell(item.BookingNumber),
					sanitizeCSVCell(item.Customer.FullName),
					sanitizeCSVCell(item.Customer.Email),
					sanitizeCSVCell(item.Event.Title),
					sanitizeCSVCell(item.Event.EventType),
					sanitizeCSVCell(item.TicketTypeName),
					sanitizeCSVCell(seatOrAdmission),
					sanitizeCSVCell(formatAttendeeCSVStatus(item.Status)),
					sanitizeCSVCell(checkedInAt),
					sanitizeCSVCell(issuedAt),
					item.Price.StringFixed(2),
				})
			})
		},
		func(err error) { h.mapReportError(ctx, "export_organizer_attendee_report", err) },
	)
}

func streamEventPerformanceCSV(
	ctx *gin.Context,
	logger *slog.Logger,
	op string,
	filenamePrefix string,
	eventID *uuid.UUID,
	stream func(func(domain.EventPerformanceReportItem) error) error,
	onErr func(error),
	includeOrganizer bool,
) {
	headers := []string{"Event ID", "Event Title"}
	if includeOrganizer {
		headers = append(headers, "Organizer Name")
	}
	headers = append(headers,
		"Category", "City", "Format", "Publication Status", "Lifecycle Status",
		"Event Date", "Tickets Sold", "Bookings", "Checked-In", "Capacity",
		"Occupancy Rate (%)", "Gross Revenue (INR)", "Platform Fees (INR)",
		"Organizer Earnings (INR)", "Refunds (INR)", "Net Revenue (INR)",
	)

	streamCSVResponse(
		ctx,
		logger,
		op,
		buildReportCSVFilename(filenamePrefix, eventID),
		headers,
		func(writeRow func([]string) error) error {
			return stream(func(item domain.EventPerformanceReportItem) error {
				eventDate := ""
				if item.EventDate != nil && !item.EventDate.IsZero() {
					eventDate = item.EventDate.UTC().Format("2006-01-02 15:04:05 UTC")
				}
				occupancy := ""
				if item.OccupancyRate != nil {
					occupancy = item.OccupancyRate.StringFixed(2)
				}
				row := []string{
					sanitizeCSVCell(item.EventID.String()),
					sanitizeCSVCell(item.Title),
				}
				if includeOrganizer {
					row = append(row, sanitizeCSVCell(item.OrganizerName))
				}
				row = append(row,
					sanitizeCSVCell(item.CategoryName),
					sanitizeCSVCell(item.City),
					sanitizeCSVCell(item.EventType),
					sanitizeCSVCell(item.PublicationStatus),
					sanitizeCSVCell(item.LifecycleStatus),
					sanitizeCSVCell(eventDate),
					strconv.FormatInt(item.TicketsSold, 10),
					strconv.FormatInt(item.BookingCount, 10),
					strconv.FormatInt(item.CheckedInCount, 10),
					strconv.FormatInt(item.Capacity, 10),
					occupancy,
					item.GrossRevenue.StringFixed(2),
					item.PlatformFees.StringFixed(2),
					item.OrganizerEarnings.StringFixed(2),
					item.TotalRefunds.StringFixed(2),
					item.NetRevenue.StringFixed(2),
				)
				return writeRow(row)
			})
		},
		onErr,
	)
}
