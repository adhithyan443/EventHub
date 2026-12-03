package handler

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/booking"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/ticket"
)

type BookingHandler struct {
	bookingUsecase *booking.BookingUsecase
	qrService      *ticket.QRService
	logger         *slog.Logger
}

func NewBookingHandler(
	bookingUsecase *booking.BookingUsecase,
	qrService *ticket.QRService,
	logger *slog.Logger,
) *BookingHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &BookingHandler{
		bookingUsecase: bookingUsecase,
		qrService:      qrService,
		logger:         logger,
	}
}

// GetMyBookings handles GET /api/v1/bookings.
func (h *BookingHandler) GetMyBookings(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	page := 1
	limit := 5

	if val := c.Query("page"); val != "" {
		p, err := strconv.Atoi(val)
		if err != nil || p < 1 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "invalid page parameter",
			})
			return
		}
		page = p
	}

	if val := c.Query("limit"); val != "" {
		l, err := strconv.Atoi(val)
		if err != nil || l < 1 || l > 100 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "invalid limit parameter, must be between 1 and 100",
			})
			return
		}
		limit = l
	}

	filter := domain.CustomerBookingFilter{
		Page:   page,
		Limit:  limit,
		Status: strings.TrimSpace(c.Query("status")),
		Search: strings.TrimSpace(c.Query("search")),
		SortBy: strings.TrimSpace(c.Query("sort_by")),
	}

	result, err := h.bookingUsecase.GetMyBookingsPaginated(c.Request.Context(), userID, filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to retrieve bookings",
		})
		return
	}

	bookings := result.Bookings
	if bookings == nil {
		bookings = []domain.Booking{}
	}

	meta := gin.H{
		"page":        result.Page,
		"limit":       result.Limit,
		"total":       result.Total,
		"total_pages": result.TotalPages,
	}

	c.JSON(http.StatusOK, gin.H{
		"data":       bookings,
		"meta":       meta,
		"pagination": meta,
	})
}

// GetBookingByID handles GET /api/v1/bookings/:id.
func (h *BookingHandler) GetBookingByID(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	result, err := h.bookingUsecase.GetBookingByID(
		c.Request.Context(),
		userID,
		bookingID,
	)
	if err != nil {
		if errors.Is(err, domain.ErrBookingNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "booking not found",
			})
			return
		}

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to retrieve booking",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": result,
	})
}

// GetBookingMeetingAccess handles GET /api/v1/bookings/:id/meeting-link.
func (h *BookingHandler) GetBookingMeetingAccess(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	access, err := h.bookingUsecase.GetBookingMeetingAccess(c.Request.Context(), userID, bookingID)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrBookingNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"error": "booking not found",
			})
		case errors.Is(err, domain.ErrMeetingAccessDenied):
			c.JSON(http.StatusForbidden, gin.H{
				"error": err.Error(),
			})
		case errors.Is(err, domain.ErrMeetingAccessUnavailable), errors.Is(err, domain.ErrEventNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"error": "online meeting link is not available for this event",
			})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "failed to retrieve online meeting link",
			})
		}
		return
	}

	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{
		"data": access,
	})
}

// GetBookingQR handles GET /api/v1/bookings/:id/qr.
func (h *BookingHandler) GetBookingQR(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	// Verify booking ownership
	_, err = h.bookingUsecase.GetBookingByID(c.Request.Context(), userID, bookingID)
	if err != nil {
		if errors.Is(err, domain.ErrBookingNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "booking not found",
			})
			return
		}

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to retrieve booking",
		})
		return
	}

	if h.qrService == nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "QR service not configured",
		})
		return
	}

	png, err := h.qrService.GenerateBookingQRImage(bookingID)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "failed to generate booking QR code",
			slog.String("booking_id", bookingID.String()),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to generate booking QR code",
		})
		return
	}

	c.Header("Cache-Control", "private, no-store")
	c.Data(http.StatusOK, "image/png", png)
}

// DownloadBookingPDF handles GET /api/v1/bookings/:id/download.
func (h *BookingHandler) DownloadBookingPDF(c *gin.Context) {
	ctx := c.Request.Context()

	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	pdfData, err := h.bookingUsecase.GetBookingPDFData(ctx, userID, bookingID)
	if err != nil {
		if errors.Is(err, domain.ErrBookingNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "booking not found",
			})
			return
		}

		h.logger.ErrorContext(ctx, "failed to retrieve booking PDF data",
			slog.String("booking_id", bookingID.String()),
			slog.String("user_id", userID.String()),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to retrieve booking details",
		})
		return
	}

	if h.qrService == nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "QR service not configured",
		})
		return
	}

	pdfBytes, err := h.qrService.GenerateBookingPDF(*pdfData)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to generate booking PDF",
			slog.String("booking_id", bookingID.String()),
			slog.String("user_id", userID.String()),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to generate booking PDF",
		})
		return
	}

	filename := sanitizeBookingFilename(pdfData.EventName, bookingID)

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Header("Content-Length", strconv.Itoa(len(pdfBytes)))
	c.Header("Cache-Control", "private, no-store")

	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}

func sanitizeBookingFilename(eventName string, bookingID uuid.UUID) string {
	var clean strings.Builder
	clean.WriteString("booking-pass-")
	hasValidChar := false
	for _, r := range eventName {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			clean.WriteRune(unicode.ToLower(r))
			hasValidChar = true
		} else if r == '-' || r == '_' || r == ' ' {
			if hasValidChar && clean.Len() < 50 {
				clean.WriteByte('-')
			}
		}
	}
	cleanedStr := strings.Trim(clean.String(), "-")
	if cleanedStr == "booking-pass" || cleanedStr == "" {
		return fmt.Sprintf("booking-pass-%s.pdf", bookingID.String())
	}
	return fmt.Sprintf("%s-%s.pdf", cleanedStr, bookingID.String())
}

type CancelBookingRequest struct {
	TicketIDs []uuid.UUID `json:"ticket_ids"`
}

// CancelBooking handles POST /api/v1/bookings/:id/cancel.
func (h *BookingHandler) CancelBooking(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	var req CancelBookingRequest
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "invalid request body",
			})
			return
		}
	}

	result, err := h.bookingUsecase.CancelBooking(
		booking.WithRequestID(c.Request.Context(), getRequestID(c)),
		userID,
		bookingID,
		req.TicketIDs...,
	)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrBookingNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"error": "booking not found",
			})
		case errors.Is(err, domain.ErrTicketNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"error": "ticket not found",
			})
		case errors.Is(err, domain.ErrBookingAlreadyCancelled):
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "booking has already been cancelled",
			})
		case errors.Is(err, domain.ErrTicketAlreadyCancelled):
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "one or more tickets have already been cancelled",
			})
		case errors.Is(err, domain.ErrNoValidTicketsToCancel):
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "no valid tickets to cancel",
			})
		case errors.Is(err, domain.ErrBookingCannotBeCancelled):
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "booking cannot be cancelled in its current state",
			})
		case errors.Is(err, domain.ErrCancellationNotAllowed):
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "cancellation is not allowed for this booking",
			})
		case errors.Is(err, domain.ErrCancellationDeadlinePassed):
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "cancellation deadline has passed",
			})
		case errors.Is(err, domain.ErrTicketAlreadyUsed):
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "cannot cancel booking because one or more tickets have already been used",
			})
		case errors.Is(err, domain.ErrRefundInProgress), errors.Is(err, domain.ErrRefundAlreadyProcessed), errors.Is(err, domain.ErrRefundExceedsPayment):
			c.JSON(http.StatusConflict, gin.H{
				"error": err.Error(),
			})
		case errors.Is(err, domain.ErrGatewayRefundFailed):
			c.JSON(http.StatusBadGateway, gin.H{
				"error": "payment gateway failed to process refund, please retry refund",
			})
		default:
			h.logger.ErrorContext(c.Request.Context(), "booking cancellation failed",
				slog.String("request_id", getRequestID(c)),
				slog.String("booking_id", bookingID.String()),
				slog.String("user_id", userID.String()),
				slog.Any("error", err),
			)
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "failed to cancel booking",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "booking successfully cancelled",
		"data":    result,
	})
}

// GetBookingRefunds handles GET /api/v1/bookings/:id/refunds.
func (h *BookingHandler) GetBookingRefunds(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	refunds, err := h.bookingUsecase.GetBookingRefunds(
		booking.WithRequestID(c.Request.Context(), getRequestID(c)),
		userID,
		bookingID,
	)
	if err != nil {
		if errors.Is(err, domain.ErrBookingNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "booking not found",
			})
			return
		}
		h.logger.ErrorContext(c.Request.Context(), "failed to retrieve booking refunds",
			slog.String("request_id", getRequestID(c)),
			slog.String("booking_id", bookingID.String()),
			slog.String("user_id", userID.String()),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to retrieve refunds",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"data": refunds,
	})
}

// RetryBookingRefund handles POST /api/v1/bookings/:id/refunds/:refundId/retry.
func (h *BookingHandler) RetryBookingRefund(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	refundID, err := uuid.Parse(c.Param("refundId"))
	if err != nil || refundID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid refund ID",
		})
		return
	}

	refundRecord, err := h.bookingUsecase.RetryBookingRefund(
		booking.WithRequestID(c.Request.Context(), getRequestID(c)),
		userID,
		bookingID,
		refundID,
	)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrBookingNotFound), errors.Is(err, domain.ErrRefundNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"error": err.Error(),
			})
		case errors.Is(err, domain.ErrRefundInProgress), errors.Is(err, domain.ErrRefundAlreadyProcessed), errors.Is(err, domain.ErrRefundExceedsPayment):
			c.JSON(http.StatusConflict, gin.H{
				"error": err.Error(),
			})
		case errors.Is(err, domain.ErrGatewayRefundFailed):
			c.JSON(http.StatusBadGateway, gin.H{
				"error": "payment gateway failed to process refund, please try again",
			})
		default:
			h.logger.ErrorContext(c.Request.Context(), "booking refund retry failed",
				slog.String("request_id", getRequestID(c)),
				slog.String("booking_id", bookingID.String()),
				slog.String("refund_id", refundID.String()),
				slog.String("user_id", userID.String()),
				slog.Any("error", err),
			)
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "failed to retry refund",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "refund processed",
		"data":    refundRecord,
	})
}

// GetBookingInvoice handles GET /api/v1/bookings/:id/invoice.
func (h *BookingHandler) GetBookingInvoice(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	ctx := c.Request.Context()
	dto, err := h.bookingUsecase.GetBookingInvoice(ctx, userID, bookingID)
	if err != nil {
		if errors.Is(err, domain.ErrBookingNotFound) || errors.Is(err, domain.ErrInvoiceNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "invoice not found",
			})
			return
		}

		h.logger.ErrorContext(ctx, "failed to retrieve booking invoice",
			slog.String("booking_id", bookingID.String()),
			slog.String("user_id", userID.String()),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to retrieve booking invoice",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    dto,
	})
}

// DownloadBookingInvoicePDF handles GET /api/v1/bookings/:id/invoice/download.
func (h *BookingHandler) DownloadBookingInvoicePDF(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized",
		})
		return
	}

	bookingID, err := uuid.Parse(c.Param("id"))
	if err != nil || bookingID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid booking ID",
		})
		return
	}

	ctx := c.Request.Context()
	pdfBytes, filename, err := h.bookingUsecase.GetBookingInvoicePDF(ctx, userID, bookingID)
	if err != nil {
		if errors.Is(err, domain.ErrBookingNotFound) || errors.Is(err, domain.ErrInvoiceNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "invoice not found",
			})
			return
		}

		h.logger.ErrorContext(ctx, "failed to download booking invoice PDF",
			slog.String("booking_id", bookingID.String()),
			slog.String("user_id", userID.String()),
			slog.Any("error", err),
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "failed to generate invoice PDF",
		})
		return
	}

	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Header("Content-Length", strconv.Itoa(len(pdfBytes)))
	c.Header("Cache-Control", "private, no-cache, no-store, must-revalidate")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")

	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}
