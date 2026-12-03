package booking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/invoice"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/ticket"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// RefundProcessor defines optional delegation to the centralized RefundUsecase for locking and gateway reconciliation.
type RefundProcessor interface {
	ProcessPendingRefund(ctx context.Context, refundID uuid.UUID) (*domain.Refund, error)
	GetRefundsByBookingID(ctx context.Context, bookingID uuid.UUID) ([]domain.Refund, error)
}

type BookingUsecase struct {
	transactionManager domain.TransactionManager
	refundProvider     domain.PaymentRefundProvider
	refundProcessor    RefundProcessor
	receiptPDFService  *invoice.ReceiptPDFService
	logger             *slog.Logger
	appLocation        *time.Location
	nowFunc            func() time.Time
}

func NewBookingUsecase(
	transactionManager domain.TransactionManager,
	refundProvider domain.PaymentRefundProvider,
	logger *slog.Logger,
) *BookingUsecase {
	if logger == nil {
		logger = slog.Default()
	}
	defaultLoc, _ := domain.LoadEventLocation("")
	return &BookingUsecase{
		transactionManager: transactionManager,
		refundProvider:     refundProvider,
		receiptPDFService:  invoice.NewReceiptPDFService(),
		logger:             logger,
		appLocation:        defaultLoc,
	}
}

func (u *BookingUsecase) SetRefundProcessor(processor RefundProcessor) {
	u.refundProcessor = processor
}

func (u *BookingUsecase) SetAppLocation(loc *time.Location) {
	if loc != nil {
		u.appLocation = loc
	}
}

func (u *BookingUsecase) SetNowFunc(fn func() time.Time) {
	u.nowFunc = fn
}

func (u *BookingUsecase) appLoc() *time.Location {
	if u.appLocation != nil {
		return u.appLocation
	}
	defaultLoc, _ := domain.LoadEventLocation("")
	return defaultLoc
}

func (u *BookingUsecase) now() time.Time {
	if u.nowFunc != nil {
		return u.nowFunc().In(u.appLoc())
	}
	return time.Now().In(u.appLoc())
}

type CreateBookingRequest struct {
	CheckoutID uuid.UUID
	UserID     uuid.UUID
}

func (u *BookingUsecase) CreateBooking(
	ctx context.Context,
	req CreateBookingRequest,
) (*domain.Booking, error) {
	if req.CheckoutID == uuid.Nil || req.UserID == uuid.Nil {
		u.logger.WarnContext(ctx, "invalid booking request",
			slog.String("checkout_id", req.CheckoutID.String()),
			slog.String("user_id", req.UserID.String()),
		)
		return nil, domain.ErrInvalidReservationRequest
	}

	var booking *domain.Booking

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			now := u.now()

			checkout, err := tx.CheckoutRepository().FindByID(
				ctx,
				req.CheckoutID,
			)
			if err != nil {
				return err
			}

			if checkout.UserID != req.UserID {
				return domain.ErrCheckoutNotFound
			}

			// Return the existing booking if this reservation was already booked.
			existing, err := tx.BookingRepository().FindByReservationID(
				ctx,
				checkout.ReservationID,
			)
			if err == nil {
				if existing.UserID != req.UserID {
					return domain.ErrBookingNotFound
				}

				booking = existing
				return nil
			}

			if !errors.Is(err, domain.ErrBookingNotFound) {
				return err
			}

			// A checkout must still be active and unexpired.
			if checkout.Status != domain.CheckoutStatusActive ||
				!checkout.ExpiresAt.After(now) {
				return domain.ErrInvalidReservationRequest
			}

			// Lock and revalidate the reservation inside this transaction.
			reservation, err := tx.SeatReservationRepository().
				FindByIDForUpdate(ctx, checkout.ReservationID)
			if err != nil {
				return err
			}

			if reservation.UserID != req.UserID {
				return domain.ErrSeatReservationNotFound
			}

			if reservation.Status != domain.ReservationStatusActive ||
				!reservation.ExpiresAt.After(now) {
				return domain.ErrInvalidReservationRequest
			}

			// Enforce publication status, active schedule lifecycle, and sales window for new purchases.
			if err := domain.ValidateEventPurchaseByRepositories(
				tx.EventRepository(),
				tx.EventScheduleRepository(),
				tx.EventSettingRepository(),
				reservation.EventID,
				now,
				u.appLoc(),
			); err != nil {
				return err
			}

			reservationItems, err := tx.SeatReservationRepository().
				FindItemsByReservationID(ctx, reservation.ID)
			if err != nil {
				return err
			}

			if len(reservationItems) == 0 {
				return domain.ErrInvalidReservationRequest
			}

			// Generate a booking number. The database unique constraint
			// must remain the final protection against collisions.
			bookingID := uuid.New()
			bookingNumber := fmt.Sprintf(
				"EVH-%s",
				bookingID.String()[:12],
			)

			// Retrieve the event's cancellation policy applicable at booking time.
			cancellationAllowed := false
			cancellationDeadlineHours := 0
			cancellationRefundPolicy := domain.RefundPolicyNoRefund
			cancellationRefundPercentage := 0

			cancellation, err := tx.EventCancellationRepository().FindByEventID(reservation.EventID)
			if err != nil {
				if errors.Is(err, domain.ErrEventNotFound) {
					u.logger.WarnContext(ctx, "event cancellation policy not found, applying default no-refund snapshot",
						slog.String("event_id", reservation.EventID.String()),
						slog.String("booking_id", bookingID.String()),
					)
				} else {
					u.logger.ErrorContext(ctx, "failed to retrieve event cancellation policy for booking snapshot",
						slog.String("event_id", reservation.EventID.String()),
						slog.String("booking_id", bookingID.String()),
						slog.String("error", err.Error()),
					)
					return err
				}
			} else if cancellation != nil {
				cancellationAllowed = cancellation.CancellationAllowed
				cancellationDeadlineHours = cancellation.CancellationDeadlineHours
				cancellationRefundPolicy = cancellation.RefundPolicy
				cancellationRefundPercentage = cancellation.RefundPercentage
			}

			booking = &domain.Booking{
				ID:            bookingID,
				BookingNumber: bookingNumber,
				UserID:        req.UserID,
				EventID:       reservation.EventID,
				ReservationID: &reservation.ID,

				// Use the server-generated checkout snapshot, never
				// client-supplied amounts.
				Subtotal:    checkout.Subtotal,
				PlatformFee: checkout.PlatformFee,
				Tax:         checkout.TaxAmount,
				Discount:    checkout.DiscountAmount,
				Total:       checkout.TotalAmount,

				CancellationAllowed:       cancellationAllowed,
				CancellationDeadlineHours: cancellationDeadlineHours,
				RefundPolicy:              cancellationRefundPolicy,
				RefundPercentage:          cancellationRefundPercentage,

				Status:    domain.BookingStatusPending,
				CreatedAt: now,
				UpdatedAt: now,
			}

			u.logger.InfoContext(ctx, "booking_cancellation_policy_snapshotted",
				slog.String("booking_id", bookingID.String()),
				slog.String("event_id", reservation.EventID.String()),
				slog.Bool("cancellation_allowed", booking.CancellationAllowed),
				slog.Int("cancellation_deadline_hours", booking.CancellationDeadlineHours),
				slog.String("refund_policy", booking.RefundPolicy),
				slog.Int("refund_percentage", booking.RefundPercentage),
			)

			bookingItems := make([]domain.BookingItem, 0, len(reservationItems))

			for _, item := range reservationItems {
				if item.Quantity <= 0 || item.Price.IsNegative() {
					return domain.ErrInvalidReservationRequest
				}

				bookingItems = append(bookingItems, domain.BookingItem{
					ID:           uuid.New(),
					BookingID:    bookingID,
					SeatID:       item.SeatID,
					TicketTypeID: item.TicketTypeID,
					Quantity:     item.Quantity,
					UnitPrice:    item.Price,
					TotalPrice:   item.Total(),
					CreatedAt:    now,
					UpdatedAt:    now,
				})
			}

			if err := tx.BookingRepository().Create(
				ctx,
				booking,
				bookingItems,
			); err != nil {
				return err
			}

			return nil
		},
	)

	if err != nil {
		if errors.Is(err, domain.ErrDuplicateReservationBooking) {
			// The failed transaction has rolled back.
			// Fetch the existing booking outside that transaction.
			existing, findErr := u.getExistingBookingAfterConflict(
				ctx,
				req.CheckoutID,
				req.UserID,
			)
			if findErr == nil {
				u.logger.InfoContext(ctx, "returning existing booking after duplicate request",
					slog.String("booking_id", existing.ID.String()),
					slog.String("checkout_id", req.CheckoutID.String()),
					slog.String("user_id", req.UserID.String()),
				)
				return existing, nil
			}

			u.logger.WarnContext(ctx, "duplicate booking detected but existing booking could not be returned",
				slog.String("checkout_id", req.CheckoutID.String()),
				slog.String("user_id", req.UserID.String()),
				slog.String("error", findErr.Error()),
			)
		}

		if errors.Is(err, domain.ErrInvalidReservationRequest) ||
			errors.Is(err, domain.ErrEventNotPublic) ||
			errors.Is(err, domain.ErrEventNotFound) ||
			errors.Is(err, domain.ErrCheckoutNotFound) ||
			errors.Is(err, domain.ErrSeatReservationNotFound) {
			u.logger.WarnContext(ctx, "booking creation rejected",
				slog.String("checkout_id", req.CheckoutID.String()),
				slog.String("user_id", req.UserID.String()),
				slog.String("error", err.Error()),
			)
		} else {
			u.logger.ErrorContext(ctx, "booking creation failed",
				slog.String("checkout_id", req.CheckoutID.String()),
				slog.String("user_id", req.UserID.String()),
				slog.String("error", err.Error()),
			)
		}
		return nil, err
	}

	u.logger.InfoContext(ctx, "booking created or retrieved",
		slog.String("booking_id", booking.ID.String()),
		slog.String("booking_number", booking.BookingNumber),
		slog.String("checkout_id", req.CheckoutID.String()),
		slog.String("user_id", req.UserID.String()),
		slog.String("total_amount", booking.Total.String()),
		slog.String("status", booking.Status),
	)

	return booking, nil
}

// GetMyBookings returns all bookings belonging to the authenticated customer.
func (u *BookingUsecase) GetMyBookings(
	ctx context.Context,
	userID uuid.UUID,
) ([]domain.Booking, error) {
	if userID == uuid.Nil {
		u.logger.WarnContext(ctx, "booking listing rejected: invalid user ID")
		return nil, domain.ErrBookingNotFound
	}

	var bookings []domain.Booking

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			var err error
			bookings, err = tx.BookingRepository().FindByUserID(ctx, userID)
			if err != nil {
				return err
			}

			return u.populateBookingSeats(ctx, tx, bookings)
		},
	)
	if err != nil {
		u.logger.ErrorContext(ctx, "failed to retrieve customer bookings",
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	if bookings == nil {
		bookings = []domain.Booking{}
	}

	return bookings, nil
}

// GetMyBookingsPaginated returns paginated bookings belonging to the authenticated customer.
func (u *BookingUsecase) GetMyBookingsPaginated(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.CustomerBookingFilter,
) (*domain.CustomerBookingList, error) {
	if userID == uuid.Nil {
		u.logger.WarnContext(ctx, "booking listing rejected: invalid user ID")
		return nil, domain.ErrBookingNotFound
	}

	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.Limit < 1 {
		filter.Limit = 5
	} else if filter.Limit > 100 {
		filter.Limit = 100
	}

	var bookings []domain.Booking
	var total int64

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			var err error
			bookings, total, err = tx.BookingRepository().FindByUserIDPaginated(ctx, userID, filter)
			if err != nil {
				return err
			}

			return u.populateBookingSeats(ctx, tx, bookings)
		},
	)
	if err != nil {
		u.logger.ErrorContext(ctx, "failed to retrieve paginated customer bookings",
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	if bookings == nil {
		bookings = []domain.Booking{}
	}

	totalPages := 1
	if total > 0 {
		totalPages = int(math.Ceil(float64(total) / float64(filter.Limit)))
	}

	return &domain.CustomerBookingList{
		Bookings:   bookings,
		Total:      total,
		Page:       filter.Page,
		Limit:      filter.Limit,
		TotalPages: totalPages,
	}, nil
}

func (u *BookingUsecase) populateBookingSeats(
	ctx context.Context,
	tx domain.TransactionRepositories,
	bookings []domain.Booking,
) error {
	if len(bookings) == 0 {
		return nil
	}

	bookingIDs := make([]uuid.UUID, 0, len(bookings))
	for _, b := range bookings {
		bookingIDs = append(bookingIDs, b.ID)
	}

	itemsByBooking, err := tx.BookingRepository().FindItemsByBookingIDs(ctx, bookingIDs)
	if err != nil {
		u.logger.WarnContext(ctx, "failed to find items for customer bookings", slog.Any("error", err))
		return nil
	}

	var allSeatIDs []uuid.UUID
	for _, items := range itemsByBooking {
		for _, item := range items {
			if item.SeatID != nil && *item.SeatID != uuid.Nil {
				allSeatIDs = append(allSeatIDs, *item.SeatID)
			}
		}
	}

	seatMap := make(map[uuid.UUID]domain.SeatDetail)
	if len(allSeatIDs) > 0 {
		details, err := tx.SeatRepository().FindDetailsBySeatIDs(ctx, allSeatIDs)
		if err != nil {
			u.logger.WarnContext(ctx, "failed to resolve seats for customer bookings", slog.Any("error", err))
		} else {
			seatMap = details
		}
	}

	for i := range bookings {
		bID := bookings[i].ID
		items := itemsByBooking[bID]
		var seats []domain.SeatDetail
		for _, item := range items {
			if item.SeatID != nil {
				if d, ok := seatMap[*item.SeatID]; ok {
					seats = append(seats, d)
				}
			}
		}
		bookings[i].Seats = seats
	}

	return nil
}

func (u *BookingUsecase) isBookingEligibleForOnlineAccess(
	ctx context.Context,
	tx domain.TransactionRepositories,
	booking *domain.Booking,
) (bool, string) {
	if booking == nil {
		return false, "missing_booking"
	}

	status := strings.ToUpper(strings.TrimSpace(booking.Status))
	if status != domain.BookingStatusConfirmed && status != domain.BookingStatusPartiallyCancelled {
		return false, "booking_status_" + strings.ToLower(status)
	}

	if ticketRepo := tx.TicketRepository(); ticketRepo != nil {
		tickets, err := ticketRepo.FindByBookingID(ctx, booking.ID)
		if err != nil {
			u.logger.WarnContext(ctx, "failed to verify tickets for online meeting access",
				slog.String("booking_id", booking.ID.String()),
				slog.Any("error", err),
			)
			return false, "ticket_verification_failed"
		}
		if len(tickets) > 0 {
			hasActiveTicket := false
			for _, tk := range tickets {
				tkStatus := strings.ToUpper(strings.TrimSpace(tk.Status))
				if tkStatus != domain.TicketStatusCancelled && tkStatus != domain.TicketStatusRefunded {
					hasActiveTicket = true
					break
				}
			}
			if !hasActiveTicket {
				return false, "no_active_tickets"
			}
		}
	}

	if payRepo := tx.PaymentRepository(); payRepo != nil {
		payments, err := payRepo.FindByBookingID(ctx, booking.ID.String())
		if err != nil {
			u.logger.WarnContext(ctx, "failed to verify payments for online meeting access",
				slog.String("booking_id", booking.ID.String()),
				slog.Any("error", err),
			)
			return false, "payment_verification_failed"
		}
		if len(payments) > 0 {
			var successfulPayment *domain.Payment
			for i := range payments {
				if strings.EqualFold(strings.TrimSpace(string(payments[i].Status)), string(domain.PaymentStatusSuccess)) {
					successfulPayment = &payments[i]
					break
				}
			}
			if successfulPayment == nil {
				return false, "payment_not_confirmed"
			}

			if refundRepo := tx.RefundRepository(); refundRepo != nil && successfulPayment.Amount.GreaterThan(decimal.Zero) {
				if paymentUUID, parseErr := uuid.Parse(successfulPayment.ID); parseErr == nil {
					refunds, rErr := refundRepo.FindByPaymentID(ctx, paymentUUID)
					if rErr == nil && len(refunds) > 0 {
						totalRefunded := decimal.Zero
						for _, ref := range refunds {
							if strings.EqualFold(strings.TrimSpace(ref.Status), domain.RefundStatusSuccess) {
								totalRefunded = totalRefunded.Add(ref.Amount)
							}
						}
						if totalRefunded.GreaterThanOrEqual(successfulPayment.Amount) {
							return false, "payment_fully_refunded"
						}
					}
				}
			}
		}
	}

	return true, "confirmed"
}

// GetBookingByID returns a specific booking and its associated items only when it belongs to the authenticated user.
func (u *BookingUsecase) GetBookingByID(
	ctx context.Context,
	userID uuid.UUID,
	bookingID uuid.UUID,
) (*domain.BookingWithItems, error) {
	if userID == uuid.Nil || bookingID == uuid.Nil {
		return nil, domain.ErrBookingNotFound
	}

	var result *domain.BookingWithItems

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			booking, items, err := tx.BookingRepository().FindWithItemsByID(ctx, bookingID)
			if err != nil {
				return err
			}

			// Do not reveal whether another customer's booking exists.
			if booking.UserID != userID {
				u.logger.WarnContext(ctx, "booking access denied",
					slog.String("user_id", userID.String()),
					slog.String("booking_id", bookingID.String()),
				)
				return domain.ErrBookingNotFound
			}

			var seatIDs []uuid.UUID
			for _, item := range items {
				if item.SeatID != nil && *item.SeatID != uuid.Nil {
					seatIDs = append(seatIDs, *item.SeatID)
				}
			}

			var seats []domain.SeatDetail
			if len(seatIDs) > 0 {
				seatMap, err := tx.SeatRepository().FindDetailsBySeatIDs(ctx, seatIDs)
				if err != nil {
					u.logger.WarnContext(ctx, "failed to resolve seat details for booking",
						slog.String("booking_id", bookingID.String()),
						slog.Any("error", err),
					)
				} else {
					for i := range items {
						if items[i].SeatID != nil {
							if detail, ok := seatMap[*items[i].SeatID]; ok {
								items[i].Seat = &detail
								seats = append(seats, detail)
							}
						}
					}
				}
			}

			booking.Seats = seats

			var eventType string
			var onlineURL string
			if eventRepo := tx.EventRepository(); eventRepo != nil {
				if ev, evErr := eventRepo.FindByID(booking.EventID); evErr == nil && ev != nil {
					eventType = ev.EventType
					if ev.EventType == domain.EventTypeOnline || ev.EventType == domain.EventTypeHybrid {
						if eligible, reason := u.isBookingEligibleForOnlineAccess(ctx, tx, booking); eligible {
							onlineURL = strings.TrimSpace(ev.OnlineURL)
						} else {
							u.logger.InfoContext(ctx, "booking_online_url_withheld",
								slog.String("booking_id", booking.ID.String()),
								slog.String("user_id", userID.String()),
								slog.String("event_id", booking.EventID.String()),
								slog.String("event_type", ev.EventType),
								slog.String("reason", reason),
							)
						}
					}
				}
			}

			var refunds []domain.Refund
			if refRepo := tx.RefundRepository(); refRepo != nil {
				if refs, rErr := refRepo.FindByBookingID(ctx, booking.ID); rErr == nil {
					refunds = refs
				}
			}

			result = &domain.BookingWithItems{
				Booking:   *booking,
				Items:     items,
				EventType: eventType,
				OnlineURL: onlineURL,
				Refunds:   refunds,
			}
			return nil
		},
	)
	if err != nil {
		if errors.Is(err, domain.ErrBookingNotFound) {
			return nil, domain.ErrBookingNotFound
		}

		u.logger.ErrorContext(ctx, "failed to retrieve booking",
			slog.String("booking_id", bookingID.String()),
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	u.logger.InfoContext(ctx, "customer booking retrieved",
		slog.String("booking_id", bookingID.String()),
		slog.String("user_id", userID.String()),
		slog.Bool("online_access_granted", result.OnlineURL != ""),
	)

	return result, nil
}

// GetBookingMeetingAccess returns the online meeting URL exclusively for the owner of an active confirmed ONLINE or HYBRID booking.
func (u *BookingUsecase) GetBookingMeetingAccess(
	ctx context.Context,
	userID uuid.UUID,
	bookingID uuid.UUID,
) (*domain.BookingMeetingAccess, error) {
	if userID == uuid.Nil || bookingID == uuid.Nil {
		return nil, domain.ErrBookingNotFound
	}

	var access *domain.BookingMeetingAccess

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			booking, _, err := tx.BookingRepository().FindWithItemsByID(ctx, bookingID)
			if err != nil {
				return err
			}

			// Do not disclose existence of another customer's booking.
			if booking.UserID != userID {
				u.logger.WarnContext(ctx, "booking_meeting_access_denied_ownership",
					slog.String("user_id", userID.String()),
					slog.String("booking_id", bookingID.String()),
				)
				return domain.ErrBookingNotFound
			}

			if eligible, reason := u.isBookingEligibleForOnlineAccess(ctx, tx, booking); !eligible {
				u.logger.WarnContext(ctx, "booking_meeting_access_denied_status",
					slog.String("user_id", userID.String()),
					slog.String("booking_id", bookingID.String()),
					slog.String("booking_status", booking.Status),
					slog.String("reason", reason),
				)
				return domain.ErrMeetingAccessDenied
			}

			event, err := tx.EventRepository().FindByID(booking.EventID)
			if err != nil {
				return err
			}

			if event.EventType != domain.EventTypeOnline && event.EventType != domain.EventTypeHybrid {
				return domain.ErrMeetingAccessUnavailable
			}

			trimmedURL := strings.TrimSpace(event.OnlineURL)
			if trimmedURL == "" {
				return domain.ErrMeetingAccessUnavailable
			}

			access = &domain.BookingMeetingAccess{
				BookingID: booking.ID,
				EventID:   event.ID,
				EventType: event.EventType,
				OnlineURL: trimmedURL,
			}
			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	u.logger.InfoContext(ctx, "booking_meeting_access_granted",
		slog.String("user_id", userID.String()),
		slog.String("booking_id", bookingID.String()),
		slog.String("event_id", access.EventID.String()),
		slog.String("event_type", access.EventType),
	)

	return access, nil
}

func (u *BookingUsecase) getExistingBookingAfterConflict(
	ctx context.Context,
	checkoutID uuid.UUID,
	userID uuid.UUID,
) (*domain.Booking, error) {
	var booking *domain.Booking

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			checkout, err := tx.CheckoutRepository().FindByID(
				ctx,
				checkoutID,
			)
			if err != nil {
				return err
			}

			if checkout.UserID != userID {
				return domain.ErrCheckoutNotFound
			}

			existing, err := tx.BookingRepository().FindByReservationID(
				ctx,
				checkout.ReservationID,
			)
			if err != nil {
				return err
			}

			if existing.UserID != userID {
				return domain.ErrBookingNotFound
			}

			booking = existing
			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	return booking, nil
}

// GetBookingPDFData verifies booking ownership and compiles booking, ticket, seat, and venue details for PDF generation.
func (u *BookingUsecase) GetBookingPDFData(
	ctx context.Context,
	userID uuid.UUID,
	bookingID uuid.UUID,
) (*ticket.BookingPDFData, error) {
	if userID == uuid.Nil || bookingID == uuid.Nil {
		return nil, domain.ErrBookingNotFound
	}

	var pdfData *ticket.BookingPDFData

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			booking, items, err := tx.BookingRepository().FindWithItemsByID(ctx, bookingID)
			if err != nil {
				return err
			}

			if booking.UserID != userID {
				u.logger.WarnContext(ctx, "booking access denied for PDF download",
					slog.String("user_id", userID.String()),
					slog.String("booking_id", bookingID.String()),
				)
				return domain.ErrBookingNotFound
			}

			// Retrieve customer details
			customerName := "Valued Customer"
			user, err := tx.UserRepository().FindByID(booking.UserID)
			if err == nil && user != nil {
				if strings.TrimSpace(user.FullName) != "" {
					customerName = strings.TrimSpace(user.FullName)
				} else if strings.TrimSpace(user.Email) != "" {
					customerName = strings.TrimSpace(user.Email)
				}
			}

			// Retrieve event
			event, err := tx.EventRepository().FindByID(booking.EventID)
			if err != nil {
				return err
			}
			eventName := "EventHub Event"
			if strings.TrimSpace(event.Title) != "" {
				eventName = strings.TrimSpace(event.Title)
			}

			// Retrieve schedule
			var eventDate time.Time
			schedule, err := tx.EventScheduleRepository().FindByEventID(event.ID)
			if err == nil && schedule != nil && !schedule.EventDate.IsZero() {
				eventDate = schedule.EventDate
				if !schedule.StartTime.IsZero() {
					eventDate = time.Date(
						schedule.EventDate.Year(),
						schedule.EventDate.Month(),
						schedule.EventDate.Day(),
						schedule.StartTime.Hour(),
						schedule.StartTime.Minute(),
						schedule.StartTime.Second(),
						0,
						schedule.EventDate.Location(),
					)
				}
			}

			// Retrieve venue
			var venueName string
			var venueAddress string
			if event.EventType != domain.EventTypeOnline && event.VenueID != nil && *event.VenueID != uuid.Nil {
				venue, err := tx.VenueRepository().FindByID(*event.VenueID)
				if err == nil && venue != nil {
					venueName = strings.TrimSpace(venue.Name)
					var addrParts []string
					if strings.TrimSpace(venue.Address) != "" {
						addrParts = append(addrParts, strings.TrimSpace(venue.Address))
					}
					if strings.TrimSpace(venue.City) != "" {
						addrParts = append(addrParts, strings.TrimSpace(venue.City))
					}
					if strings.TrimSpace(venue.State) != "" {
						addrParts = append(addrParts, strings.TrimSpace(venue.State))
					}
					if strings.TrimSpace(venue.PostalCode) != "" {
						addrParts = append(addrParts, strings.TrimSpace(venue.PostalCode))
					}
					venueAddress = strings.Join(addrParts, ", ")
				}
			}

			// Retrieve tickets
			tickets, _ := tx.TicketRepository().FindByBookingID(ctx, bookingID)

			// Count admissions
			admissionCount := len(tickets)
			if admissionCount == 0 {
				for _, it := range items {
					admissionCount += it.Quantity
				}
			}
			if admissionCount == 0 {
				admissionCount = 1
			}

			// Resolve seat details
			var seatIDs []uuid.UUID
			for _, item := range items {
				if item.SeatID != nil && *item.SeatID != uuid.Nil {
					seatIDs = append(seatIDs, *item.SeatID)
				}
			}
			var seatLabels []string
			if len(seatIDs) > 0 {
				seatMap, err := tx.SeatRepository().FindDetailsBySeatIDs(ctx, seatIDs)
				if err == nil {
					for _, sid := range seatIDs {
						if d, ok := seatMap[sid]; ok {
							seatLabels = append(seatLabels, d.Label)
						}
					}
				}
			}

			// Retrieve ticket tier name
			ticketTypeName := "General Admission"
			var tierID *uuid.UUID
			if len(items) > 0 && items[0].TicketTypeID != nil {
				tierID = items[0].TicketTypeID
			} else if len(tickets) > 0 && tickets[0].TicketTypeID != nil {
				tierID = tickets[0].TicketTypeID
			}
			if tierID != nil && *tierID != uuid.Nil {
				tt, err := tx.TicketTypeRepository().FindByID(ctx, *tierID)
				if err == nil && tt != nil && strings.TrimSpace(tt.Name) != "" {
					ticketTypeName = strings.TrimSpace(tt.Name)
				}
			}

			pdfData = &ticket.BookingPDFData{
				BookingID:     booking.ID,
				BookingNumber: booking.BookingNumber,
				EventName:     eventName,
				CustomerName:  customerName,
				TicketCount:   admissionCount,
				TicketType:    ticketTypeName,
				Seats:         seatLabels,
				EventDate:     eventDate,
				VenueName:     venueName,
				VenueAddress:  venueAddress,
			}
			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	return pdfData, nil
}

type CancelBookingOutput struct {
	BookingID            uuid.UUID       `json:"booking_id"`
	BookingNumber        string          `json:"booking_number"`
	Status               string          `json:"status"`
	RefundAmount         decimal.Decimal `json:"refund_amount"`
	RefundStatus         string          `json:"refund_status"`
	RefundID             string          `json:"refund_id,omitempty"`
	CancelledTicketIDs   []uuid.UUID     `json:"cancelled_ticket_ids,omitempty"`
	RemainingTicketCount int             `json:"remaining_ticket_count"`
	CancelledAt          time.Time       `json:"cancelled_at"`
}

func (u *BookingUsecase) CancelBooking(
	ctx context.Context,
	userID uuid.UUID,
	bookingID uuid.UUID,
	ticketIDs ...uuid.UUID,
) (*CancelBookingOutput, error) {
	if userID == uuid.Nil || bookingID == uuid.Nil {
		return nil, domain.ErrBookingNotFound
	}

	var uniqueRequestedTicketIDs []uuid.UUID
	if len(ticketIDs) > 0 {
		seen := make(map[uuid.UUID]bool, len(ticketIDs))
		for _, id := range ticketIDs {
			if id != uuid.Nil && !seen[id] {
				seen[id] = true
				uniqueRequestedTicketIDs = append(uniqueRequestedTicketIDs, id)
			}
		}
		if len(uniqueRequestedTicketIDs) == 0 {
			return nil, domain.ErrTicketNotFound
		}
	}

	var (
		booking              *domain.Booking
		refundAmount         decimal.Decimal
		successfulPayment    *domain.Payment
		paymentUUID          uuid.UUID
		pendingRefund        *domain.Refund
		isFreeOrNoRefund     bool
		isRefundRetry        bool
		ticketsToCancel      []domain.Ticket
		cancelledTicketIDs   []uuid.UUID
		remainingValidCount  int
		targetBookingStatus  string
		allExistingRefunds   []domain.Refund
		now                  = u.now()
	)

	// Phase 1: Validate booking state, policy, deadline, tickets, cancel tickets & release inventory in DB.
	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			var err error
			booking, err = tx.BookingRepository().FindByIDForUpdate(ctx, bookingID)
			if err != nil {
				return err
			}

			if booking.UserID != userID {
				u.logger.WarnContext(ctx, "unauthorized booking cancellation attempt",
					slog.String("request_id", extractRequestID(ctx)),
					slog.String("booking_id", bookingID.String()),
					slog.String("user_id", userID.String()),
				)
				return domain.ErrBookingNotFound
			}

			// Check tickets
			allTickets, err := tx.TicketRepository().FindByBookingID(ctx, booking.ID)
			if err != nil {
				return err
			}

			// Load existing refunds for this booking
			allExistingRefunds, err = tx.RefundRepository().FindByBookingID(ctx, booking.ID)
			if err != nil {
				return err
			}

			ticketByID := make(map[uuid.UUID]domain.Ticket, len(allTickets))
			var totalValidTickets int
			var allCancelledTickets []domain.Ticket
			for _, t := range allTickets {
				ticketByID[t.ID] = t
				if t.Status == domain.TicketStatusValid {
					totalValidTickets++
				} else if t.Status == domain.TicketStatusCancelled || t.Status == domain.TicketStatusRefunded {
					allCancelledTickets = append(allCancelledTickets, t)
				}
			}

			// Check if this is a RETRY or RECOVERY of an earlier cancellation attempt:
			var failedOrPendingRefunds []*domain.Refund
			for i := range allExistingRefunds {
				r := &allExistingRefunds[i]
				if r.Status == domain.RefundStatusFailed || r.Status == domain.RefundStatusPending {
					failedOrPendingRefunds = append(failedOrPendingRefunds, r)
				}
			}

			var retryRefund *domain.Refund
			if len(failedOrPendingRefunds) > 0 {
				if len(uniqueRequestedTicketIDs) > 0 {
					var reqCancelledTickets []domain.Ticket
					allReqCancelled := true
					for _, reqID := range uniqueRequestedTicketIDs {
						tk, exists := ticketByID[reqID]
						if !exists || tk.UserID != userID {
							allReqCancelled = false
							break
						}
						if tk.Status != domain.TicketStatusCancelled && tk.Status != domain.TicketStatusRefunded {
							allReqCancelled = false
							break
						}
						reqCancelledTickets = append(reqCancelledTickets, tk)
					}
					if allReqCancelled {
						isRefundRetry = true
						expectedRetryAmount := u.computePolicyRefundAmount(ctx, tx, booking, reqCancelledTickets, allTickets)
						for _, candidate := range failedOrPendingRefunds {
							if expectedRetryAmount.IsPositive() && candidate.Amount.Equal(expectedRetryAmount) {
								retryRefund = candidate
								break
							}
						}
						if retryRefund == nil {
							retryRefund = failedOrPendingRefunds[0]
						}
					}
				} else {
					if (booking.Status == domain.BookingStatusCancelled || totalValidTickets == 0) && len(allCancelledTickets) > 0 {
						isRefundRetry = true
						retryRefund = failedOrPendingRefunds[0]
					}
				}
			}

			if isRefundRetry {
				// Retry / Recovery path:
				// Tickets are already cancelled and inventory was already restored in the initial attempt.
				// Do not re-cancel tickets and do not re-release inventory!
				pendingRefund = retryRefund
				if pendingRefund.Status == domain.RefundStatusFailed {
					pendingRefund.Status = domain.RefundStatusPending
					pendingRefund.UpdatedAt = now
					if err := tx.RefundRepository().Update(ctx, pendingRefund); err != nil {
						return err
					}
				}

				refundAmount = pendingRefund.Amount
				targetBookingStatus = booking.Status
				remainingValidCount = totalValidTickets
				if len(uniqueRequestedTicketIDs) > 0 {
					cancelledTicketIDs = uniqueRequestedTicketIDs
				} else {
					for _, t := range allCancelledTickets {
						cancelledTicketIDs = append(cancelledTicketIDs, t.ID)
					}
				}

				// Locate successful payment
				payments, err := tx.PaymentRepository().FindByBookingID(ctx, booking.ID.String())
				if err != nil {
					return err
				}
				for i := range payments {
					if payments[i].Status == domain.PaymentStatusSuccess {
						successfulPayment = &payments[i]
						break
					}
				}
				if successfulPayment == nil || successfulPayment.TransactionID == nil || *successfulPayment.TransactionID == "" {
					return domain.ErrPaymentNotFound
				}
				return nil
			}

			// Not a retry/recovery: check for in-progress refund conflict
			for i := range allExistingRefunds {
				r := &allExistingRefunds[i]
				if r.Status == domain.RefundStatusProcessing && now.Sub(r.UpdatedAt) < 5*time.Minute {
					return domain.ErrRefundInProgress
				}
				if r.Status == domain.RefundStatusPending && (r.GatewayRefundID == nil || *r.GatewayRefundID == "") && now.Sub(r.CreatedAt) < 2*time.Minute {
					return domain.ErrRefundInProgress
				}
			}

			// Normal cancellation validation
			if booking.Status == domain.BookingStatusCancelled {
				return domain.ErrBookingAlreadyCancelled
			}

			if booking.Status != domain.BookingStatusConfirmed && booking.Status != domain.BookingStatusPartiallyCancelled {
				return domain.ErrBookingCannotBeCancelled
			}

			if eventRepo := tx.EventRepository(); eventRepo != nil {
				if ev, evErr := eventRepo.FindByID(booking.EventID); evErr == nil && ev != nil && ev.Status == domain.EventStatusCancelled {
					return domain.ErrBookingCannotBeCancelled
				}
			}

			if !booking.CancellationAllowed {
				return domain.ErrCancellationNotAllowed
			}

			// Validate deadline against event start time in configured APP_TIMEZONE.
			schedule, err := tx.EventScheduleRepository().FindByEventID(booking.EventID)
			if err != nil {
				return err
			}
			if schedule == nil {
				return domain.ErrEventNotFound
			}

			eventStartTime := resolveScheduleStartTimeInLocation(schedule, u.appLoc())
			deadline := eventStartTime.Add(-time.Duration(booking.CancellationDeadlineHours) * time.Hour)
			if now.After(deadline) {
				u.logger.WarnContext(ctx, "booking cancellation rejected: deadline passed",
					slog.String("request_id", extractRequestID(ctx)),
					slog.String("booking_id", bookingID.String()),
					slog.Time("event_start_time", eventStartTime),
					slog.Time("deadline", deadline),
					slog.Time("attempted_at", now),
				)
				return domain.ErrCancellationDeadlinePassed
			}

			if len(uniqueRequestedTicketIDs) > 0 {
				for _, reqID := range uniqueRequestedTicketIDs {
					tk, exists := ticketByID[reqID]
					if !exists || tk.UserID != userID {
						return domain.ErrTicketNotFound
					}
					if tk.Status == domain.TicketStatusUsed {
						return domain.ErrTicketAlreadyUsed
					}
					if tk.Status == domain.TicketStatusCancelled || tk.Status == domain.TicketStatusRefunded {
						return domain.ErrTicketAlreadyCancelled
					}
					if tk.Status != domain.TicketStatusValid {
						return domain.ErrTicketAlreadyCancelled
					}
					ticketsToCancel = append(ticketsToCancel, tk)
					cancelledTicketIDs = append(cancelledTicketIDs, tk.ID)
				}
			} else {
				for _, t := range allTickets {
					if t.Status == domain.TicketStatusUsed {
						return domain.ErrTicketAlreadyUsed
					}
					if t.Status == domain.TicketStatusValid {
						ticketsToCancel = append(ticketsToCancel, t)
						cancelledTicketIDs = append(cancelledTicketIDs, t.ID)
					}
				}
				if len(allTickets) > 0 && len(ticketsToCancel) == 0 {
					return domain.ErrBookingAlreadyCancelled
				}
			}

			remainingValidCount = totalValidTickets - len(ticketsToCancel)
			if remainingValidCount < 0 {
				remainingValidCount = 0
			}
			if remainingValidCount == 0 {
				targetBookingStatus = domain.BookingStatusCancelled
			} else {
				targetBookingStatus = domain.BookingStatusPartiallyCancelled
			}

			items, _ := tx.BookingRepository().FindItemsByBookingID(ctx, booking.ID)
			itemByID := make(map[uuid.UUID]domain.BookingItem, len(items))
			itemByTypeID := make(map[uuid.UUID]domain.BookingItem, len(items))
			itemBySeatID := make(map[uuid.UUID]domain.BookingItem, len(items))
			for _, it := range items {
				itemByID[it.ID] = it
				if it.TicketTypeID != nil {
					itemByTypeID[*it.TicketTypeID] = it
				}
				if it.SeatID != nil {
					itemBySeatID[*it.SeatID] = it
				}
			}

			// Calculate ticket price sum for the tickets being cancelled.
			var ticketPriceSum decimal.Decimal = decimal.Zero
			for i := range ticketsToCancel {
				t := &ticketsToCancel[i]
				price := t.Price
				if price.IsZero() {
					if it, ok := itemByID[t.BookingItemID]; ok && it.UnitPrice.IsPositive() {
						price = it.UnitPrice
					} else if t.TicketTypeID != nil {
						if it, ok := itemByTypeID[*t.TicketTypeID]; ok && it.UnitPrice.IsPositive() {
							price = it.UnitPrice
						}
					} else if t.SeatID != nil {
						if it, ok := itemBySeatID[*t.SeatID]; ok && it.UnitPrice.IsPositive() {
							price = it.UnitPrice
						}
					}
					if price.IsZero() && len(allTickets) > 0 {
						if booking.Subtotal.IsPositive() {
							price = booking.Subtotal.Div(decimal.NewFromInt(int64(len(allTickets))))
						} else if booking.Total.IsPositive() {
							price = booking.Total.Div(decimal.NewFromInt(int64(len(allTickets))))
						}
					}
					t.Price = price
				}
				ticketPriceSum = ticketPriceSum.Add(price)
			}

			// Calculate the proportion of total paid amount attributable to the cancelled tickets.
			var cancelledTotalPaid decimal.Decimal = decimal.Zero
			if len(cancelledTicketIDs) == len(allTickets) {
				cancelledTotalPaid = booking.Total
			} else if booking.Subtotal.IsPositive() && ticketPriceSum.IsPositive() {
				cancelledRatio := ticketPriceSum.Div(booking.Subtotal)
				if cancelledRatio.GreaterThan(decimal.NewFromInt(1)) {
					cancelledRatio = decimal.NewFromInt(1)
				}
				cancelledTotalPaid = booking.Total.Mul(cancelledRatio)
			} else if len(allTickets) > 0 && len(ticketsToCancel) > 0 {
				cancelledRatio := decimal.NewFromInt(int64(len(ticketsToCancel))).Div(decimal.NewFromInt(int64(len(allTickets))))
				cancelledTotalPaid = booking.Total.Mul(cancelledRatio)
			} else {
				cancelledTotalPaid = booking.Total
			}

			// Calculate eligible refund amount based on snapshotted policy applied to customer's total paid amount.
			if cancelledTotalPaid.IsZero() || !cancelledTotalPaid.IsPositive() {
				refundAmount = decimal.Zero
				isFreeOrNoRefund = true
			} else {
				switch strings.ToUpper(strings.TrimSpace(booking.RefundPolicy)) {
				case domain.RefundPolicyFull:
					refundAmount = cancelledTotalPaid.RoundBank(2)
				case domain.RefundPolicyPartial:
					if booking.RefundPercentage <= 0 {
						refundAmount = decimal.Zero
						isFreeOrNoRefund = true
					} else {
						pct := decimal.NewFromInt(int64(booking.RefundPercentage))
						refundAmount = cancelledTotalPaid.Mul(pct).Div(decimal.NewFromInt(100)).RoundBank(2)
						if refundAmount.IsZero() || !refundAmount.IsPositive() {
							refundAmount = decimal.Zero
							isFreeOrNoRefund = true
						}
					}
				case domain.RefundPolicyNoRefund:
					refundAmount = decimal.Zero
					isFreeOrNoRefund = true
				default:
					refundAmount = decimal.Zero
					isFreeOrNoRefund = true
				}
			}

			if !isFreeOrNoRefund {
				payments, err := tx.PaymentRepository().FindByBookingID(ctx, booking.ID.String())
				if err != nil {
					return err
				}
				for i := range payments {
					if payments[i].Status == domain.PaymentStatusSuccess {
						successfulPayment = &payments[i]
						break
					}
				}
				if successfulPayment == nil || successfulPayment.TransactionID == nil || *successfulPayment.TransactionID == "" {
					u.logger.ErrorContext(ctx, "successful payment record missing for paid booking cancellation",
						slog.String("booking_id", bookingID.String()),
					)
					return domain.ErrPaymentNotFound
				}

				paymentUUID, err = uuid.Parse(successfulPayment.ID)
				if err != nil {
					return fmt.Errorf("invalid payment id format: %w", err)
				}

				// Check existing refund records for this booking.
				for i := range allExistingRefunds {
					r := &allExistingRefunds[i]
					if (r.Status == domain.RefundStatusSuccess || r.Status == domain.RefundStatusPending) && r.GatewayRefundID != nil && *r.GatewayRefundID != "" {
						if pendingRefund == nil && (len(uniqueRequestedTicketIDs) == 0 && len(allExistingRefunds) == 1) {
							pendingRefund = r
						}
					}
				}

				var totalAlreadyRefunded decimal.Decimal = decimal.Zero
				for i := range allExistingRefunds {
					r := &allExistingRefunds[i]
					if pendingRefund != nil && r.ID == pendingRefund.ID {
						continue
					}
					if r.Status == domain.RefundStatusSuccess || (r.Status == domain.RefundStatusPending && r.GatewayRefundID != nil && *r.GatewayRefundID != "") {
						totalAlreadyRefunded = totalAlreadyRefunded.Add(r.Amount)
					}
				}

				maxRefundable := successfulPayment.Amount.Sub(totalAlreadyRefunded)
				if maxRefundable.IsNegative() {
					maxRefundable = decimal.Zero
				}
				if refundAmount.GreaterThan(maxRefundable) {
					refundAmount = maxRefundable
				}

				if refundAmount.IsZero() || !refundAmount.IsPositive() {
					refundAmount = decimal.Zero
					isFreeOrNoRefund = true
				}
			}

			// Invalidate tickets and update booking status IMMEDIATELY in DB:
			if err := tx.BookingRepository().UpdateStatus(ctx, booking.ID, targetBookingStatus); err != nil {
				return err
			}
			if len(cancelledTicketIDs) > 0 {
				if err := tx.TicketRepository().UpdateStatusForTicketIDs(ctx, cancelledTicketIDs, domain.TicketStatusCancelled); err != nil {
					return err
				}
			}
			// Restore inventory for the cancelled tickets
			if err := u.restoreInventoryForTickets(ctx, tx, booking.ID, ticketsToCancel); err != nil {
				return err
			}

			if !isFreeOrNoRefund {
				if pendingRefund == nil {
					// Create PENDING refund record
					pendingRefund = &domain.Refund{
						ID:        uuid.New(),
						BookingID: booking.ID,
						PaymentID: paymentUUID,
						Amount:    refundAmount,
						Status:    domain.RefundStatusPending,
						Reason:    "CUSTOMER_CANCELLATION",
						CreatedAt: now,
						UpdatedAt: now,
					}

					if err := tx.RefundRepository().Create(ctx, pendingRefund); err != nil {
						return err
					}
				}
			}

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	if isFreeOrNoRefund {
		u.logger.InfoContext(ctx, "booking_cancelled_successfully",
			slog.String("booking_id", booking.ID.String()),
			slog.String("booking_number", booking.BookingNumber),
			slog.String("status", targetBookingStatus),
			slog.String("refund_policy", booking.RefundPolicy),
			slog.String("refund_amount", decimal.Zero.String()),
			slog.Int("cancelled_ticket_count", len(cancelledTicketIDs)),
			slog.Int("remaining_ticket_count", remainingValidCount),
		)

		return &CancelBookingOutput{
			BookingID:            booking.ID,
			BookingNumber:        booking.BookingNumber,
			Status:               targetBookingStatus,
			RefundAmount:         decimal.Zero,
			RefundStatus:         "NO_REFUND",
			CancelledTicketIDs:   cancelledTicketIDs,
			RemainingTicketCount: remainingValidCount,
			CancelledAt:          now,
		}, nil
	}

	// Gateway execution outside DB transaction: delegate to centralized RefundProcessor when configured.
	processedRefund, err := u.executeGatewayRefund(ctx, booking, pendingRefund, successfulPayment, allExistingRefunds)
	if err != nil {
		return nil, err
	}

	gatewayRefundRef := ""
	if processedRefund.GatewayRefundID != nil {
		gatewayRefundRef = *processedRefund.GatewayRefundID
	}
	completedAt := u.now()
	if processedRefund.ProcessedAt != nil {
		completedAt = *processedRefund.ProcessedAt
	}

	u.logger.InfoContext(ctx, "booking_cancelled_with_refund_success",
		slog.String("request_id", extractRequestID(ctx)),
		slog.String("booking_id", booking.ID.String()),
		slog.String("booking_number", booking.BookingNumber),
		slog.String("status", targetBookingStatus),
		slog.String("refund_id", processedRefund.ID.String()),
		slog.String("gateway_refund_id", gatewayRefundRef),
		slog.String("refund_amount", processedRefund.Amount.String()),
		slog.String("refund_status", processedRefund.Status),
		slog.String("refund_policy", booking.RefundPolicy),
		slog.Int("cancelled_ticket_count", len(cancelledTicketIDs)),
		slog.Int("remaining_ticket_count", remainingValidCount),
	)

	return &CancelBookingOutput{
		BookingID:            booking.ID,
		BookingNumber:        booking.BookingNumber,
		Status:               targetBookingStatus,
		RefundAmount:         processedRefund.Amount,
		RefundStatus:         processedRefund.Status,
		RefundID:             gatewayRefundRef,
		CancelledTicketIDs:   cancelledTicketIDs,
		RemainingTicketCount: remainingValidCount,
		CancelledAt:          completedAt,
	}, nil
}

func resolveScheduleStartTimeInLocation(schedule *domain.EventSchedule, loc *time.Location) time.Time {
	if schedule == nil {
		return time.Time{}
	}
	if loc == nil {
		loc = time.UTC
	}
	if startAt, _, err := domain.ComputeEventScheduleWindow(schedule, loc); err == nil {
		return startAt
	}
	year, month, day := schedule.EventDate.Date()
	if schedule.IsAllDay || schedule.StartTime.IsZero() {
		return time.Date(year, month, day, 0, 0, 0, 0, loc)
	}
	return time.Date(year, month, day, schedule.StartTime.Hour(), schedule.StartTime.Minute(), schedule.StartTime.Second(), 0, loc)
}

func (u *BookingUsecase) computePolicyRefundAmount(
	ctx context.Context,
	tx domain.TransactionRepositories,
	booking *domain.Booking,
	ticketsSubset []domain.Ticket,
	allTickets []domain.Ticket,
) decimal.Decimal {
	if booking == nil || !booking.Total.IsPositive() {
		return decimal.Zero
	}
	items, _ := tx.BookingRepository().FindItemsByBookingID(ctx, booking.ID)
	itemByID := make(map[uuid.UUID]domain.BookingItem, len(items))
	for _, it := range items {
		itemByID[it.ID] = it
	}
	var sum decimal.Decimal
	for _, tk := range ticketsSubset {
		p := tk.Price
		if p.IsZero() {
			if it, ok := itemByID[tk.BookingItemID]; ok && it.UnitPrice.IsPositive() {
				p = it.UnitPrice
			}
		}
		sum = sum.Add(p)
	}
	var paidPortion decimal.Decimal
	if len(allTickets) > 0 && len(ticketsSubset) == len(allTickets) {
		paidPortion = booking.Total
	} else if booking.Subtotal.IsPositive() && sum.IsPositive() {
		ratio := sum.Div(booking.Subtotal)
		if ratio.GreaterThan(decimal.NewFromInt(1)) {
			ratio = decimal.NewFromInt(1)
		}
		paidPortion = booking.Total.Mul(ratio)
	} else if len(allTickets) > 0 && len(ticketsSubset) > 0 {
		ratio := decimal.NewFromInt(int64(len(ticketsSubset))).Div(decimal.NewFromInt(int64(len(allTickets))))
		paidPortion = booking.Total.Mul(ratio)
	} else {
		paidPortion = booking.Total
	}
	switch strings.ToUpper(strings.TrimSpace(booking.RefundPolicy)) {
	case domain.RefundPolicyFull:
		return paidPortion.RoundBank(2)
	case domain.RefundPolicyPartial:
		if booking.RefundPercentage <= 0 {
			return decimal.Zero
		}
		return paidPortion.Mul(decimal.NewFromInt(int64(booking.RefundPercentage))).Div(decimal.NewFromInt(100)).RoundBank(2)
	default:
		return decimal.Zero
	}
}

func normalizeProviderRefundStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "processed", "success":
		return domain.RefundStatusSuccess
	case "pending":
		return domain.RefundStatusPending
	case "processing":
		return domain.RefundStatusProcessing
	case "failed":
		return domain.RefundStatusFailed
	default:
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

func (u *BookingUsecase) executeGatewayRefund(
	ctx context.Context,
	booking *domain.Booking,
	pendingRefund *domain.Refund,
	successfulPayment *domain.Payment,
	allExistingRefunds []domain.Refund,
) (*domain.Refund, error) {
	if u.refundProcessor != nil {
		processed, err := u.refundProcessor.ProcessPendingRefund(ctx, pendingRefund.ID)
		if err != nil {
			u.logger.ErrorContext(ctx, "booking_refund_processor_failed",
				slog.String("request_id", extractRequestID(ctx)),
				slog.String("booking_id", booking.ID.String()),
				slog.String("refund_id", pendingRefund.ID.String()),
				slog.Any("error", err),
			)
			return nil, err
		}
		return processed, nil
	}

	if u.refundProvider == nil {
		u.logger.ErrorContext(ctx, "refund provider not configured",
			slog.String("request_id", extractRequestID(ctx)),
			slog.String("booking_id", booking.ID.String()),
		)
		return nil, errors.New("refund provider not configured")
	}

	gatewayPaymentID := ""
	if successfulPayment != nil && successfulPayment.TransactionID != nil {
		gatewayPaymentID = strings.TrimSpace(*successfulPayment.TransactionID)
	}
	if gatewayPaymentID == "" {
		return nil, domain.ErrPaymentNotFound
	}
	idempotencyKey := pendingRefund.ID.String()
	refundAmount := pendingRefund.Amount

	var refundResult *domain.RefundResult
	if pendingRefund.GatewayRefundID != nil && *pendingRefund.GatewayRefundID != "" {
		refundResult = &domain.RefundResult{
			RefundID: *pendingRefund.GatewayRefundID,
			Amount:   pendingRefund.Amount,
			Status:   pendingRefund.Status,
			Receipt:  booking.ID.String(),
		}
	}

	if refundResult == nil {
		gatewayRefunds, fetchErr := u.refundProvider.FetchRefunds(ctx, gatewayPaymentID)
		if fetchErr == nil && len(gatewayRefunds) > 0 {
			refundResult = findMatchingGatewayRefund(gatewayRefunds, booking.ID, &pendingRefund.ID, refundAmount, allExistingRefunds)
			if refundResult != nil {
				u.logger.InfoContext(ctx, "reconciled_existing_gateway_refund_preflight",
					slog.String("request_id", extractRequestID(ctx)),
					slog.String("booking_id", booking.ID.String()),
					slog.String("gateway_refund_id", refundResult.RefundID),
					slog.String("status", refundResult.Status),
				)
			}
		}
	}

	if refundResult == nil {
		res, gatewayErr := u.refundProvider.Refund(ctx, gatewayPaymentID, refundAmount, "INR", idempotencyKey)
		normalized := ""
		if res != nil {
			normalized = normalizeProviderRefundStatus(res.Status)
		}
		if gatewayErr == nil && res != nil && (normalized == domain.RefundStatusSuccess || normalized == domain.RefundStatusPending || normalized == domain.RefundStatusProcessing) {
			res.Status = normalized
			refundResult = res
		} else {
			reconciledRefunds, fetchErr := u.refundProvider.FetchRefunds(ctx, gatewayPaymentID)
			if fetchErr == nil && len(reconciledRefunds) > 0 {
				matched := findMatchingGatewayRefund(reconciledRefunds, booking.ID, &pendingRefund.ID, refundAmount, allExistingRefunds)
				if matched != nil {
					matched.Status = normalizeProviderRefundStatus(matched.Status)
					u.logger.InfoContext(ctx, "recovered_refund_from_gateway_reconciliation",
						slog.String("request_id", extractRequestID(ctx)),
						slog.String("booking_id", booking.ID.String()),
						slog.String("gateway_refund_id", matched.RefundID),
						slog.String("status", matched.Status),
					)
					refundResult = matched
				}
			}

			if refundResult == nil {
				failTime := u.now()
				_ = u.transactionManager.WithinTransaction(func(tx domain.TransactionRepositories) error {
					pendingRefund.Status = domain.RefundStatusFailed
					pendingRefund.UpdatedAt = failTime
					return tx.RefundRepository().Update(ctx, pendingRefund)
				})

				u.logger.ErrorContext(ctx, "booking_cancellation_gateway_refund_failed",
					slog.String("request_id", extractRequestID(ctx)),
					slog.String("booking_id", booking.ID.String()),
					slog.String("refund_id", pendingRefund.ID.String()),
					slog.String("gateway_payment_id", gatewayPaymentID),
					slog.Any("error", gatewayErr),
				)

				if gatewayErr != nil {
					return nil, fmt.Errorf("%w: %v", domain.ErrGatewayRefundFailed, gatewayErr)
				}
				return nil, domain.ErrGatewayRefundFailed
			}
		}
	}

	completionTime := u.now()
	finalStatus := normalizeProviderRefundStatus(refundResult.Status)
	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			locked, lockErr := tx.RefundRepository().FindByIDForUpdate(ctx, pendingRefund.ID)
			if lockErr == nil && locked != nil {
				if locked.Status == domain.RefundStatusSuccess {
					pendingRefund = locked
					return nil
				}
				pendingRefund = locked
			}
			pendingRefund.Status = finalStatus
			pendingRefund.GatewayRefundID = &refundResult.RefundID
			if finalStatus == domain.RefundStatusSuccess {
				pendingRefund.ProcessedAt = &completionTime
			}
			pendingRefund.UpdatedAt = completionTime
			return tx.RefundRepository().Update(ctx, pendingRefund)
		},
	)
	if err != nil {
		u.logger.ErrorContext(ctx, "booking_cancellation_refund_update_failed",
			slog.String("request_id", extractRequestID(ctx)),
			slog.String("booking_id", booking.ID.String()),
			slog.String("refund_id", pendingRefund.ID.String()),
			slog.Any("error", err),
		)
		return nil, err
	}
	return pendingRefund, nil
}

// GetBookingRefunds lists all refund records associated with the authenticated customer's booking.
func (u *BookingUsecase) GetBookingRefunds(
	ctx context.Context,
	userID uuid.UUID,
	bookingID uuid.UUID,
) ([]domain.Refund, error) {
	if userID == uuid.Nil || bookingID == uuid.Nil {
		return nil, domain.ErrBookingNotFound
	}

	var refunds []domain.Refund
	err := u.transactionManager.WithinTransaction(func(tx domain.TransactionRepositories) error {
		booking, _, bErr := tx.BookingRepository().FindWithItemsByID(ctx, bookingID)
		if bErr != nil {
			return bErr
		}
		if booking.UserID != userID {
			u.logger.WarnContext(ctx, "booking_refunds_access_denied",
				slog.String("request_id", extractRequestID(ctx)),
				slog.String("user_id", userID.String()),
				slog.String("booking_id", bookingID.String()),
			)
			return domain.ErrBookingNotFound
		}
		if tx.RefundRepository() != nil {
			refs, rErr := tx.RefundRepository().FindByBookingID(ctx, bookingID)
			if rErr != nil {
				return rErr
			}
			refunds = refs
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if refunds == nil {
		refunds = []domain.Refund{}
	}
	return refunds, nil
}

// RetryBookingRefund safely retries a failed or stalled refund for an owned booking without modifying inventory.
func (u *BookingUsecase) RetryBookingRefund(
	ctx context.Context,
	userID uuid.UUID,
	bookingID uuid.UUID,
	refundID uuid.UUID,
) (*domain.Refund, error) {
	if userID == uuid.Nil || bookingID == uuid.Nil || refundID == uuid.Nil {
		return nil, domain.ErrRefundNotFound
	}

	var (
		booking           *domain.Booking
		targetRefund      *domain.Refund
		successfulPayment *domain.Payment
		allExisting       []domain.Refund
	)

	err := u.transactionManager.WithinTransaction(func(tx domain.TransactionRepositories) error {
		bk, err := tx.BookingRepository().FindByIDForUpdate(ctx, bookingID)
		if err != nil {
			return err
		}
		if bk.UserID != userID {
			u.logger.WarnContext(ctx, "booking_refund_retry_unauthorized",
				slog.String("request_id", extractRequestID(ctx)),
				slog.String("user_id", userID.String()),
				slog.String("booking_id", bookingID.String()),
			)
			return domain.ErrBookingNotFound
		}
		booking = bk

		ref, err := tx.RefundRepository().FindByIDForUpdate(ctx, refundID)
		if err != nil {
			return err
		}
		if ref.BookingID != bookingID {
			return domain.ErrRefundNotFound
		}
		if ref.Status == domain.RefundStatusSuccess {
			return domain.ErrRefundAlreadyProcessed
		}
		if ref.Status == domain.RefundStatusProcessing && u.now().Sub(ref.UpdatedAt) < 5*time.Minute {
			return domain.ErrRefundInProgress
		}

		allExisting, err = tx.RefundRepository().FindByBookingID(ctx, bookingID)
		if err != nil {
			return err
		}

		payments, err := tx.PaymentRepository().FindByBookingID(ctx, bookingID.String())
		if err != nil {
			return err
		}
		for i := range payments {
			if payments[i].Status == domain.PaymentStatusSuccess || payments[i].Status == domain.PaymentStatusRefundRequired {
				successfulPayment = &payments[i]
				break
			}
		}
		if successfulPayment == nil || successfulPayment.TransactionID == nil || strings.TrimSpace(*successfulPayment.TransactionID) == "" {
			return domain.ErrPaymentNotFound
		}

		if ref.Status == domain.RefundStatusFailed {
			ref.Status = domain.RefundStatusPending
			ref.UpdatedAt = u.now()
			if err := tx.RefundRepository().Update(ctx, ref); err != nil {
				return err
			}
		}
		targetRefund = ref
		return nil
	})
	if err != nil {
		return nil, err
	}

	processed, err := u.executeGatewayRefund(ctx, booking, targetRefund, successfulPayment, allExisting)
	if err != nil {
		return nil, err
	}

	u.logger.InfoContext(ctx, "booking_refund_retried_successfully",
		slog.String("request_id", extractRequestID(ctx)),
		slog.String("user_id", userID.String()),
		slog.String("booking_id", bookingID.String()),
		slog.String("refund_id", processed.ID.String()),
		slog.String("refund_status", processed.Status),
		slog.String("refund_amount", processed.Amount.String()),
	)
	return processed, nil
}

func (u *BookingUsecase) restoreInventoryForTickets(
	ctx context.Context,
	tx domain.TransactionRepositories,
	bookingID uuid.UUID,
	tickets []domain.Ticket,
) error {
	if len(tickets) == 0 {
		return u.restoreInventory(ctx, tx, bookingID)
	}

	items, _ := tx.BookingRepository().FindItemsByBookingID(ctx, bookingID)
	itemByID := make(map[uuid.UUID]domain.BookingItem, len(items))
	for _, it := range items {
		itemByID[it.ID] = it
	}

	gaQuantities := make(map[uuid.UUID]int)
	var seatedIDs []uuid.UUID
	seenSeats := make(map[uuid.UUID]bool)

	for _, t := range tickets {
		seatID := t.SeatID
		typeID := t.TicketTypeID

		if (seatID == nil || *seatID == uuid.Nil) && (typeID == nil || *typeID == uuid.Nil) && t.BookingItemID != uuid.Nil {
			if it, ok := itemByID[t.BookingItemID]; ok {
				if it.SeatID != nil && *it.SeatID != uuid.Nil {
					seatID = it.SeatID
				} else if it.TicketTypeID != nil && *it.TicketTypeID != uuid.Nil {
					typeID = it.TicketTypeID
				}
			}
		}

		if seatID != nil && *seatID != uuid.Nil {
			if !seenSeats[*seatID] {
				seenSeats[*seatID] = true
				seatedIDs = append(seatedIDs, *seatID)
			}
		} else if typeID != nil && *typeID != uuid.Nil {
			gaQuantities[*typeID]++
		}
	}

	for typeID, qty := range gaQuantities {
		if err := tx.TicketTypeRepository().ReleaseReservedQuantity(
			ctx,
			typeID,
			qty,
		); err != nil {
			u.logger.ErrorContext(ctx, "failed to release ticket quantity on cancellation",
				slog.String("booking_id", bookingID.String()),
				slog.String("ticket_type_id", typeID.String()),
				slog.Int("quantity", qty),
				slog.Any("error", err),
			)
			return err
		}
	}

	for _, seatID := range seatedIDs {
		if err := tx.SeatRepository().ReleaseBookedSeat(
			ctx,
			seatID,
		); err != nil {
			u.logger.ErrorContext(ctx, "failed to release booked seat on cancellation",
				slog.String("booking_id", bookingID.String()),
				slog.String("seat_id", seatID.String()),
				slog.Any("error", err),
			)
			return err
		}
	}

	return nil
}

func (u *BookingUsecase) restoreInventory(
	ctx context.Context,
	tx domain.TransactionRepositories,
	bookingID uuid.UUID,
) error {
	items, err := tx.BookingRepository().FindItemsByBookingID(ctx, bookingID)
	if err != nil {
		return err
	}

	for _, item := range items {
		if item.TicketTypeID != nil && *item.TicketTypeID != uuid.Nil {
			if err := tx.TicketTypeRepository().ReleaseReservedQuantity(
				ctx,
				*item.TicketTypeID,
				item.Quantity,
			); err != nil {
				u.logger.ErrorContext(ctx, "failed to release ticket quantity on cancellation",
					slog.String("booking_id", bookingID.String()),
					slog.String("ticket_type_id", item.TicketTypeID.String()),
					slog.Int("quantity", item.Quantity),
					slog.Any("error", err),
				)
				return err
			}
		}

		if item.SeatID != nil && *item.SeatID != uuid.Nil {
			if err := tx.SeatRepository().ReleaseBookedSeat(
				ctx,
				*item.SeatID,
			); err != nil {
				u.logger.ErrorContext(ctx, "failed to release booked seat on cancellation",
					slog.String("booking_id", bookingID.String()),
					slog.String("seat_id", item.SeatID.String()),
					slog.Any("error", err),
				)
				return err
			}
		}
	}

	return nil
}

func findMatchingGatewayRefund(
	refunds []domain.RefundResult,
	bookingID uuid.UUID,
	pendingRefundID *uuid.UUID,
	expectedAmount decimal.Decimal,
	existingRefunds []domain.Refund,
) *domain.RefundResult {
	usedGatewayIDs := make(map[string]bool, len(existingRefunds))
	for _, er := range existingRefunds {
		if er.GatewayRefundID != nil && *er.GatewayRefundID != "" {
			usedGatewayIDs[*er.GatewayRefundID] = true
		}
	}

	bookingIDStr := bookingID.String()
	var pendingRefundIDStr string
	if pendingRefundID != nil {
		pendingRefundIDStr = pendingRefundID.String()
	}

	for i := range refunds {
		r := &refunds[i]
		if r.Status != domain.RefundStatusSuccess && r.Status != domain.RefundStatusPending {
			continue
		}
		// Never match a gateway refund that is already associated with an existing EventHub refund record
		if usedGatewayIDs[r.RefundID] {
			continue
		}
		// Exact receipt match against pending refund ID or booking ID with matching amount
		if r.Receipt != "" {
			if pendingRefundIDStr != "" && r.Receipt == pendingRefundIDStr && r.Amount.Equal(expectedAmount) {
				copied := *r
				return &copied
			}
			if r.Receipt == bookingIDStr && r.Amount.Equal(expectedAmount) {
				copied := *r
				return &copied
			}
		}
	}

	return nil
}

// GetBookingInvoice retrieves the authoritative booking receipt snapshot for an authorized user.
// If the booking is confirmed but the historical receipt snapshot does not exist, it self-heals
// by creating the invoice snapshot.
func (u *BookingUsecase) GetBookingInvoice(
	ctx context.Context,
	userID uuid.UUID,
	bookingID uuid.UUID,
) (*domain.InvoiceSummaryDTO, error) {
	if userID == uuid.Nil || bookingID == uuid.Nil {
		return nil, domain.ErrBookingNotFound
	}

	var dto *domain.InvoiceSummaryDTO

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			booking, _, err := tx.BookingRepository().FindWithItemsByID(ctx, bookingID)
			if err != nil {
				return err
			}

			if booking.UserID != userID {
				u.logger.WarnContext(ctx, "booking receipt access denied (user mismatch)",
					slog.String("user_id", userID.String()),
					slog.String("booking_id", bookingID.String()),
				)
				return domain.ErrBookingNotFound
			}

			invoice, invItems, err := tx.InvoiceRepository().FindByBookingIDWithItems(ctx, bookingID)
			if err != nil {
				if errors.Is(err, domain.ErrInvoiceNotFound) {
					// Check eligibility for historical self-healing
					if booking.Status != domain.BookingStatusConfirmed {
						return domain.ErrInvoiceNotFound
					}

					payments, pErr := tx.PaymentRepository().FindByBookingID(ctx, bookingID.String())
					if pErr != nil {
						return pErr
					}

					var successfulPayment *domain.Payment
					for i := range payments {
						if payments[i].Status == domain.PaymentStatusSuccess {
							successfulPayment = &payments[i]
							break
						}
					}

					if successfulPayment == nil {
						return domain.ErrInvoiceNotFound
					}

					// Self-heal snapshot
					healedInv, healErr := u.createReceiptSnapshot(ctx, tx, booking, successfulPayment, time.Now())
					if healErr != nil {
						return healErr
					}
					invoice = healedInv
					invItems = healedInv.Items
				} else {
					return err
				}
			}

			// Retrieve payment details
			payMethod := "ONLINE"
			var txID *string
			var orderID *string
			paidAt := invoice.IssuedAt

			payments, _ := tx.PaymentRepository().FindByBookingID(ctx, bookingID.String())
			for _, p := range payments {
				if p.Status == domain.PaymentStatusSuccess {
					payMethod = string(p.Method)
					txID = p.TransactionID
					orderID = p.ProviderOrderID
					if p.PaidAt != nil {
						paidAt = *p.PaidAt
					}
					break
				}
			}

			d := &domain.InvoiceSummaryDTO{
				ID:            invoice.ID,
				ReceiptNumber: invoice.InvoiceNumber,
				DocumentType:  "Booking Receipt",
				Status:        invoice.Status,
				IssuedAt:      invoice.IssuedAt,
				Items:         invItems,
			}

			d.Booking.ID = booking.ID
			d.Booking.BookingNumber = booking.BookingNumber

			d.Customer.Name = invoice.CustomerName
			d.Customer.Email = invoice.CustomerEmail
			d.Customer.Phone = invoice.CustomerPhone

			d.Event.Title = invoice.EventTitle
			d.Event.Date = invoice.EventDate
			d.Event.Time = invoice.EventTimeStr
			d.Event.VenueName = invoice.VenueName
			d.Event.VenueAddress = invoice.VenueAddress
			d.Event.IsOnline = invoice.IsOnline
			if eligible, _ := u.isBookingEligibleForOnlineAccess(ctx, tx, booking); eligible {
				d.Event.OnlineDetails = invoice.OnlineDetails
			}

			d.Issuer.IssuerName = invoice.IssuerName
			d.Issuer.OrganizerName = invoice.OrganizerName
			d.Issuer.Disclaimer = "This document is an official booking and payment receipt confirming your reservation and payment. Not a GST tax invoice."

			d.Pricing.Subtotal = invoice.Subtotal
			d.Pricing.PlatformFee = invoice.PlatformFee
			d.Pricing.TaxAmount = invoice.TaxAmount
			d.Pricing.DiscountAmount = invoice.DiscountAmount
			d.Pricing.TotalAmount = invoice.TotalAmount
			d.Pricing.PaidAmount = invoice.PaidAmount
			d.Pricing.Currency = invoice.Currency

			d.Payment.Method = payMethod
			d.Payment.TransactionID = txID
			d.Payment.ProviderOrderID = orderID
			d.Payment.PaidAt = paidAt

			dto = d
			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	return dto, nil
}

// GetBookingInvoicePDF generates the PDF bytes and recommended filename for a booking receipt.
func (u *BookingUsecase) GetBookingInvoicePDF(
	ctx context.Context,
	userID uuid.UUID,
	bookingID uuid.UUID,
) ([]byte, string, error) {
	dto, err := u.GetBookingInvoice(ctx, userID, bookingID)
	if err != nil {
		return nil, "", err
	}

	pdfBytes, err := u.receiptPDFService.GenerateReceiptPDF(*dto)
	if err != nil {
		u.logger.ErrorContext(ctx, "failed to generate receipt PDF",
			slog.String("booking_id", bookingID.String()),
			slog.String("receipt_number", dto.ReceiptNumber),
			slog.Any("error", err),
		)
		return nil, "", fmt.Errorf("failed to generate receipt PDF: %w", err)
	}

	filename := fmt.Sprintf("receipt-%s.pdf", dto.ReceiptNumber)
	return pdfBytes, filename, nil
}

func (u *BookingUsecase) createReceiptSnapshot(
	ctx context.Context,
	tx domain.TransactionRepositories,
	booking *domain.Booking,
	payment *domain.Payment,
	now time.Time,
) (*domain.Invoice, error) {
	if booking == nil || payment == nil {
		return nil, errors.New("booking and payment are required to create receipt snapshot")
	}

	existing, err := tx.InvoiceRepository().FindByBookingID(ctx, booking.ID)
	if err == nil && existing != nil {
		return existing, nil
	}

	paymentUUID, err := uuid.Parse(payment.ID)
	if err != nil {
		return nil, fmt.Errorf("invalid payment id %s: %w", payment.ID, err)
	}

	receiptNumber, err := tx.InvoiceRepository().NextReceiptNumber(ctx, now)
	if err != nil {
		return nil, fmt.Errorf("failed to generate receipt number: %w", err)
	}

	customerName := "Customer"
	customerEmail := ""
	var customerPhone *string
	user, userErr := tx.UserRepository().FindByID(booking.UserID)
	if userErr == nil && user != nil {
		if strings.TrimSpace(user.FullName) != "" {
			customerName = strings.TrimSpace(user.FullName)
		} else if strings.TrimSpace(user.Email) != "" {
			customerName = strings.TrimSpace(user.Email)
		}
		customerEmail = strings.TrimSpace(user.Email)
		if strings.TrimSpace(user.Phone) != "" {
			phone := strings.TrimSpace(user.Phone)
			customerPhone = &phone
		}
	}

	eventTitle := "Event"
	isOnline := false
	var onlineDetails *string
	var venueName *string
	var venueAddress *string
	var organizerName *string

	event, eventErr := tx.EventRepository().FindByID(booking.EventID)
	if eventErr == nil && event != nil {
		if strings.TrimSpace(event.Title) != "" {
			eventTitle = strings.TrimSpace(event.Title)
		}
		isOnline = event.EventType == domain.EventTypeOnline || event.EventType == domain.EventTypeHybrid
		if event.OnlineURL != "" {
			onlineDetails = &event.OnlineURL
		}

		if event.EventType != domain.EventTypeOnline && event.VenueID != nil && *event.VenueID != uuid.Nil {
			venue, vErr := tx.VenueRepository().FindByID(*event.VenueID)
			if vErr == nil && venue != nil {
				vName := strings.TrimSpace(venue.Name)
				if vName != "" {
					venueName = &vName
				}
				var addrParts []string
				if strings.TrimSpace(venue.Address) != "" {
					addrParts = append(addrParts, strings.TrimSpace(venue.Address))
				}
				if strings.TrimSpace(venue.City) != "" {
					addrParts = append(addrParts, strings.TrimSpace(venue.City))
				}
				if strings.TrimSpace(venue.State) != "" {
					addrParts = append(addrParts, strings.TrimSpace(venue.State))
				}
				if strings.TrimSpace(venue.PostalCode) != "" {
					addrParts = append(addrParts, strings.TrimSpace(venue.PostalCode))
				}
				if len(addrParts) > 0 {
					vAddr := strings.Join(addrParts, ", ")
					venueAddress = &vAddr
				}
			}
		}

		if event.OrganizerID != uuid.Nil {
			profile, pErr := tx.OrganizerProfileRepository().FindByOrganizerID(event.OrganizerID)
			if pErr == nil && profile != nil && strings.TrimSpace(profile.BusinessName) != "" {
				bName := strings.TrimSpace(profile.BusinessName)
				organizerName = &bName
			}
		}
	}

	eventDate := now.Format("2006-01-02")
	var eventTimeStr *string
	schedule, sErr := tx.EventScheduleRepository().FindByEventID(booking.EventID)
	if sErr == nil && schedule != nil && !schedule.EventDate.IsZero() {
		eventDate = schedule.EventDate.Format("2006-01-02")
		if !schedule.StartTime.IsZero() {
			tStr := schedule.StartTime.Format("03:04 PM")
			if !schedule.EndTime.IsZero() {
				tStr = fmt.Sprintf("%s - %s", tStr, schedule.EndTime.Format("03:04 PM"))
			}
			eventTimeStr = &tStr
		} else if schedule.IsAllDay {
			allDay := "All Day"
			eventTimeStr = &allDay
		}
	}

	bookingItems, bErr := tx.BookingRepository().FindItemsByBookingID(ctx, booking.ID)
	if bErr != nil {
		return nil, fmt.Errorf("failed to fetch booking items: %w", bErr)
	}

	var seatIDs []uuid.UUID
	for _, it := range bookingItems {
		if it.SeatID != nil && *it.SeatID != uuid.Nil {
			seatIDs = append(seatIDs, *it.SeatID)
		}
	}

	var seatDetailsMap map[uuid.UUID]domain.SeatDetail
	if len(seatIDs) > 0 {
		seatDetailsMap, _ = tx.SeatRepository().FindDetailsBySeatIDs(ctx, seatIDs)
	}

	ticketTypeCache := make(map[uuid.UUID]string)

	invoiceID := uuid.New()
	invoiceItems := make([]domain.InvoiceItem, 0, len(bookingItems))

	for _, it := range bookingItems {
		categoryName := "Admission"
		if it.TicketTypeID != nil && *it.TicketTypeID != uuid.Nil {
			if name, ok := ticketTypeCache[*it.TicketTypeID]; ok {
				categoryName = name
			} else {
				tt, ttErr := tx.TicketTypeRepository().FindByID(ctx, *it.TicketTypeID)
				if ttErr == nil && tt != nil && strings.TrimSpace(tt.Name) != "" {
					categoryName = strings.TrimSpace(tt.Name)
					ticketTypeCache[*it.TicketTypeID] = categoryName
				}
			}
		}

		var seatLabel *string
		if it.SeatID != nil && seatDetailsMap != nil {
			if sd, ok := seatDetailsMap[*it.SeatID]; ok && strings.TrimSpace(sd.Label) != "" {
				label := strings.TrimSpace(sd.Label)
				seatLabel = &label
			}
		}

		itemTotalPrice := it.UnitPrice.Mul(decimal.NewFromInt(int64(it.Quantity)))
		itemID := it.ID
		invoiceItems = append(invoiceItems, domain.InvoiceItem{
			ID:            uuid.New(),
			InvoiceID:     invoiceID,
			BookingItemID: &itemID,
			CategoryName:  categoryName,
			SeatLabel:     seatLabel,
			Quantity:      it.Quantity,
			UnitPrice:     it.UnitPrice,
			TotalPrice:    itemTotalPrice,
			CreatedAt:     now,
		})
	}

	if len(invoiceItems) == 0 {
		invoiceItems = append(invoiceItems, domain.InvoiceItem{
			ID:           uuid.New(),
			InvoiceID:    invoiceID,
			CategoryName: "General Admission",
			Quantity:     1,
			UnitPrice:    booking.Total,
			TotalPrice:   booking.Total,
			CreatedAt:    now,
		})
	}

	invoice := &domain.Invoice{
		ID:             invoiceID,
		InvoiceNumber:  receiptNumber,
		BookingID:      booking.ID,
		PaymentID:      paymentUUID,
		UserID:         booking.UserID,
		EventID:        booking.EventID,
		Status:         domain.InvoiceStatusIssued,
		Currency:       "INR",
		Subtotal:       booking.Subtotal,
		PlatformFee:    booking.PlatformFee,
		TaxAmount:      booking.Tax,
		DiscountAmount: booking.Discount,
		TotalAmount:    booking.Total,
		PaidAmount:     payment.Amount,
		CustomerName:   customerName,
		CustomerEmail:  customerEmail,
		CustomerPhone:  customerPhone,
		EventTitle:     eventTitle,
		EventDate:      eventDate,
		EventTimeStr:   eventTimeStr,
		VenueName:      venueName,
		VenueAddress:   venueAddress,
		IsOnline:       isOnline,
		OnlineDetails:  onlineDetails,
		IssuerName:     "EventHub Bookings",
		OrganizerName:  organizerName,
		IssuedAt:       now,
		CreatedAt:      now,
		UpdatedAt:      now,
		Items:          invoiceItems,
	}

	if err := tx.InvoiceRepository().Create(ctx, invoice, invoiceItems); err != nil {
		if errors.Is(err, domain.ErrInvoiceAlreadyExists) {
			existing, getErr := tx.InvoiceRepository().FindByBookingID(ctx, booking.ID)
			if getErr == nil {
				return existing, nil
			}
		}
		return nil, fmt.Errorf("failed to save invoice: %w", err)
	}

	return invoice, nil
}
