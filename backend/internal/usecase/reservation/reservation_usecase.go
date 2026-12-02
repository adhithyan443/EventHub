package reservation

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
)

const (
	SeatLayoutTypeSeated  = "SEATED"
	SeatLayoutTypeGeneral = "GENERAL"
)

type ReservationUsecase struct {
	transactionManager domain.TransactionManager
	logger             *slog.Logger
	nowFunc            func() time.Time
	appLocation        *time.Location
}

func NewReservationUsecase(
	transactionManager domain.TransactionManager,
	logger *slog.Logger,
) *ReservationUsecase {
	defaultLoc, _ := domain.LoadEventLocation("")
	return &ReservationUsecase{
		transactionManager: transactionManager,
		logger:             logger,
		appLocation:        defaultLoc,
	}
}

func (u *ReservationUsecase) SetAppLocation(loc *time.Location) {
	if loc != nil {
		u.appLocation = loc
	}
}

func (u *ReservationUsecase) appLoc() *time.Location {
	if u.appLocation != nil {
		return u.appLocation
	}
	defaultLoc, _ := domain.LoadEventLocation("")
	return defaultLoc
}

func (u *ReservationUsecase) now() time.Time {
	if u.nowFunc != nil {
		return u.nowFunc().In(u.appLoc())
	}
	return time.Now().In(u.appLoc())
}

// SetNowFunc sets a deterministic clock function for testing.
func (u *ReservationUsecase) SetNowFunc(fn func() time.Time) {
	u.nowFunc = fn
}

type TicketSelection struct {
	TicketTypeID uuid.UUID
	Quantity     int
}

type CreateReservationRequest struct {
	UserID       uuid.UUID
	EventID      uuid.UUID
	SeatIDs      []uuid.UUID
	TicketTypeID *uuid.UUID
	Quantity     int
	Tickets      []TicketSelection
}

func normalizeTickets(req *CreateReservationRequest) {
	if len(req.Tickets) == 0 && req.TicketTypeID != nil && req.Quantity > 0 {
		req.Tickets = []TicketSelection{
			{
				TicketTypeID: *req.TicketTypeID,
				Quantity:     req.Quantity,
			},
		}
	}
}

func (u *ReservationUsecase) CreateReservation(
	ctx context.Context,
	req CreateReservationRequest,
) (*domain.SeatReservation, error) {
	if err := validateReservationRequest(&req); err != nil {
		u.logger.WarnContext(ctx, "invalid reservation request",
			slog.String("user_id", req.UserID.String()),
			slog.String("event_id", req.EventID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	var reservation *domain.SeatReservation

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			event, err := tx.EventRepository().FindByIDForUpdate(req.EventID)
			if err != nil {
				return err
			}

			if event.Status != domain.EventStatusPublished {
				return domain.ErrEventNotPublic
			}

			now := u.now()

			scheduleRepo := tx.EventScheduleRepository()
			if scheduleRepo == nil {
				u.logger.WarnContext(ctx, "reservation rejected: event schedule repository unavailable",
					slog.String("event_id", req.EventID.String()),
					slog.String("user_id", req.UserID.String()),
				)
				return errors.Join(domain.ErrInvalidReservationRequest, domain.ErrMissingEventSchedule)
			}
			schedule, sErr := scheduleRepo.FindByEventID(req.EventID)
			if sErr != nil {
				u.logger.WarnContext(ctx, "reservation rejected: failed to load event schedule",
					slog.String("event_id", req.EventID.String()),
					slog.String("user_id", req.UserID.String()),
					slog.String("error", sErr.Error()),
				)
				return errors.Join(domain.ErrInvalidReservationRequest, domain.ErrMissingEventSchedule)
			}

			lifecycle, lcErr := domain.ResolveEventLifecycle(event.Status, schedule, now, u.appLoc())
			if lcErr != nil {
				u.logger.WarnContext(ctx, "reservation rejected: invalid or missing event schedule",
					slog.String("event_id", req.EventID.String()),
					slog.String("user_id", req.UserID.String()),
					slog.String("error", lcErr.Error()),
				)
				return errors.Join(domain.ErrInvalidReservationRequest, lcErr)
			}
			if lifecycle == domain.EventLifecycleCompleted {
				u.logger.WarnContext(ctx, "reservation rejected: event already completed",
					slog.String("event_id", req.EventID.String()),
					slog.String("user_id", req.UserID.String()),
					slog.String("lifecycle", lifecycle),
				)
				return errors.Join(domain.ErrInvalidReservationRequest, domain.ErrEventCompleted)
			}

			// Validate that the event type is supported.
			switch event.EventType {
			case domain.EventTypeOnline,
				domain.EventTypePhysical,
				domain.EventTypeHybrid:
				// Supported event type.
			default:
				u.logger.WarnContext(ctx, "reservation rejected: unsupported event type",
					slog.String("event_id", req.EventID.String()),
					slog.String("event_type", event.EventType),
				)
				return domain.ErrInvalidReservationRequest
			}

			setting, err := tx.EventSettingRepository().FindByEventID(req.EventID)
			if err != nil {
				return err
			}

			requestedQuantity := 0
			if len(req.SeatIDs) > 0 {
				requestedQuantity = len(req.SeatIDs)
			} else {
				for _, t := range req.Tickets {
					requestedQuantity += t.Quantity
				}
			}

			if requestedQuantity > setting.BookingLimitPerUser {
				u.logger.WarnContext(ctx, "reservation exceeds per-booking ticket limit",
					slog.String("user_id", req.UserID.String()),
					slog.String("event_id", req.EventID.String()),
					slog.Int("requested_quantity", requestedQuantity),
					slog.Int("booking_limit", setting.BookingLimitPerUser),
				)
				return domain.ErrInvalidReservationRequest
			}

			if domain.IsBeforeSalesStartDate(now, setting.SalesStartDate, u.appLoc()) {
				u.logger.WarnContext(ctx, "reservation rejected: sales window has not started",
					slog.String("event_id", req.EventID.String()),
					slog.String("user_id", req.UserID.String()),
					slog.Time("now", now),
					slog.String("sales_start_date", setting.SalesStartDate.Format("2006-01-02")),
					slog.String("reason", "sales_not_started"),
				)
				return errors.Join(domain.ErrInvalidReservationRequest, domain.ErrEventSalesNotStarted)
			}

			if domain.IsAfterSalesEndDate(now, setting.SalesEndDate, u.appLoc()) {
				u.logger.WarnContext(ctx, "reservation rejected: sales window has closed",
					slog.String("event_id", req.EventID.String()),
					slog.String("user_id", req.UserID.String()),
					slog.Time("now", now),
					slog.String("sales_end_date", setting.SalesEndDate.Format("2006-01-02")),
					slog.String("reason", "sales_closed"),
				)
				return errors.Join(domain.ErrInvalidReservationRequest, domain.ErrEventSalesClosed)
			}

			hasSeats := len(req.SeatIDs) > 0

			if hasSeats {
				// Online events must never use reserved seating.
				if event.EventType == domain.EventTypeOnline ||
					setting.SeatLayoutType != SeatLayoutTypeSeated {
					u.logger.WarnContext(ctx, "reservation rejected: seated reservation not permitted for event",
						slog.String("event_id", req.EventID.String()),
						slog.String("event_type", event.EventType),
						slog.String("seat_layout_type", setting.SeatLayoutType),
					)
					return domain.ErrInvalidReservationRequest
				}
			} else {
				// General Admission requires GENERAL ticketing mode.
				if setting.SeatLayoutType != SeatLayoutTypeGeneral {
					u.logger.WarnContext(ctx, "reservation rejected: general reservation requires general layout type",
						slog.String("event_id", req.EventID.String()),
						slog.String("seat_layout_type", setting.SeatLayoutType),
					)
					return domain.ErrInvalidReservationRequest
				}
			}

			reservation = &domain.SeatReservation{
				ID:        uuid.New(),
				UserID:    req.UserID,
				EventID:   req.EventID,
				Status:    domain.ReservationStatusActive,
				ExpiresAt: now.Add(10 * time.Minute),
				CreatedAt: now,
				UpdatedAt: now,
			}

			if err := tx.SeatReservationRepository().Create(
				ctx, reservation,
			); err != nil {
				return err
			}

			var createdItems []domain.SeatReservationItem

			if hasSeats {
				layout, err := tx.SeatLayoutRepository().FindByEventID(
					req.EventID,
				)
				if err != nil {
					return err
				}

				for _, seatID := range req.SeatIDs {
					seat, err := tx.SeatRepository().FindByID(seatID)
					if err != nil {
						return err
					}

					row, err := tx.SeatRowRepository().FindByID(
						seat.RowID,
					)
					if err != nil {
						return err
					}

					section, err := tx.SeatSectionRepository().FindByID(
						row.SectionID,
					)
					if err != nil {
						return err
					}

					if section.SeatLayoutID != layout.ID {
						u.logger.WarnContext(ctx, "reservation rejected: seat section does not belong to event layout",
							slog.String("event_id", req.EventID.String()),
							slog.String("seat_id", seatID.String()),
							slog.String("section_id", section.ID.String()),
							slog.String("layout_id", layout.ID.String()),
						)
						return domain.ErrInvalidReservationRequest
					}

					if err := tx.SeatRepository().ReserveIfAvailable(
						ctx, seatID,
					); err != nil {
						return err
					}

					seatIDCopy := seatID
					item := &domain.SeatReservationItem{
						ID:            uuid.New(),
						ReservationID: reservation.ID,
						SeatID:        &seatIDCopy,
						Quantity:      1,
						Price:         section.Price,
						CreatedAt:     now,
					}

					if err := tx.SeatReservationRepository().CreateItem(
						ctx, item,
					); err != nil {
						return err
					}

					createdItems = append(createdItems, *item)
				}
			} else {
				for _, t := range req.Tickets {
					ticketType, err := tx.TicketTypeRepository().FindByID(
						ctx,
						t.TicketTypeID,
					)
					if err != nil {
						return err
					}

					if ticketType.EventID != req.EventID {
						return domain.ErrTicketTypeEventMismatch
					}

					if err := tx.TicketTypeRepository().ReserveQuantityIfAvailable(
						ctx,
						ticketType.ID,
						t.Quantity,
					); err != nil {
						return err
					}

					ticketTypeID := ticketType.ID
					item := &domain.SeatReservationItem{
						ID:            uuid.New(),
						ReservationID: reservation.ID,
						TicketTypeID:  &ticketTypeID,
						Quantity:      t.Quantity,
						Price:         ticketType.Price,
						CreatedAt:     now,
					}

					if err := tx.SeatReservationRepository().CreateItem(
						ctx, item,
					); err != nil {
						return err
					}

					createdItems = append(createdItems, *item)
				}
			}

			reservation.Items = createdItems
			return nil
		},
	)

	if err != nil {
		u.logger.ErrorContext(ctx, "reservation creation failed",
			slog.String("user_id", req.UserID.String()),
			slog.String("event_id", req.EventID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	u.logger.InfoContext(ctx, "reservation created",
		slog.String("reservation_id", reservation.ID.String()),
		slog.String("user_id", req.UserID.String()),
		slog.String("event_id", req.EventID.String()),
	)

	return reservation, nil
}

func (u *ReservationUsecase) ExpireReservation(
	ctx context.Context,
	reservationID uuid.UUID,
) error {
	if reservationID == uuid.Nil {
		return domain.ErrInvalidReservationRequest
	}

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			now := u.now()

			expired, err := tx.SeatReservationRepository().ExpireIfActive(
				ctx,
				reservationID,
				now,
			)
			if err != nil {
				return err
			}

			// Nothing to release if the reservation was not expired.
			if !expired {
				return nil
			}

			if _, err := tx.CheckoutRepository().
				ExpireActiveByReservationID(ctx, reservationID); err != nil {
				return err
			}

			items, err := tx.SeatReservationRepository().
				FindItemsByReservationID(ctx, reservationID)
			if err != nil {
				return err
			}

			for _, item := range items {
				if item.SeatID != nil {
					if err := tx.SeatRepository().ReleaseReservedSeat(
						ctx,
						*item.SeatID,
					); err != nil {
						return err
					}

					continue
				}

				if item.TicketTypeID != nil {
					if err := tx.TicketTypeRepository().
						ReleaseReservedQuantity(
							ctx,
							*item.TicketTypeID,
							item.Quantity,
						); err != nil {
						return err
					}

					continue
				}

				return domain.ErrInvalidReservationRequest
			}

			return nil
		},
	)

	if err != nil {
		u.logger.ErrorContext(ctx, "reservation expiry failed",
			slog.String("reservation_id", reservationID.String()),
			slog.String("error", err.Error()),
		)
		return err
	}

	u.logger.InfoContext(ctx, "reservation expiry processed",
		slog.String("reservation_id", reservationID.String()),
	)

	return nil
}

func (u *ReservationUsecase) CancelReservation(
	ctx context.Context,
	reservationID uuid.UUID,
	userID uuid.UUID,
) error {

	if reservationID == uuid.Nil || userID == uuid.Nil {
		return domain.ErrInvalidReservationRequest
	}

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			cancelled, err := tx.SeatReservationRepository().CancelIfActive(
				ctx,
				reservationID,
				userID,
			)
			if err != nil {
				return err
			}

			if !cancelled {
				return domain.ErrSeatReservationNotFound
			}

			if _, err := tx.CheckoutRepository().
				ExpireActiveByReservationID(ctx, reservationID); err != nil {
				return err
			}

			items, err := tx.SeatReservationRepository().
				FindItemsByReservationID(ctx, reservationID)
			if err != nil {
				return err
			}

			for _, item := range items {
				if item.SeatID != nil {
					if err := tx.SeatRepository().ReleaseReservedSeat(
						ctx,
						*item.SeatID,
					); err != nil {
						return err
					}
					continue
				}

				if item.TicketTypeID != nil {
					if err := tx.TicketTypeRepository().ReleaseReservedQuantity(
						ctx,
						*item.TicketTypeID,
						item.Quantity,
					); err != nil {
						return err
					}
					continue
				}

				return domain.ErrInvalidReservationRequest
			}

			return nil
		},
	)

	if err != nil {
		u.logger.ErrorContext(ctx, "reservation cancellation failed",
			slog.String("reservation_id", reservationID.String()),
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
		return err
	}

	u.logger.InfoContext(ctx, "reservation cancelled",
		slog.String("reservation_id", reservationID.String()),
		slog.String("user_id", userID.String()),
	)

	return nil
}

func (u *ReservationUsecase) ProcessExpiredReservations(
	ctx context.Context,
	limit int,
) error {
	if limit <= 0 {
		return domain.ErrInvalidReservationRequest
	}

	var expiredReservations []domain.SeatReservation

	err := u.transactionManager.WithinTransaction(
		func(tx domain.TransactionRepositories) error {
			var err error

			expiredReservations, err =
				tx.SeatReservationRepository().FindExpiredActive(
					ctx,
					u.now(),
					limit,
				)

			return err
		},
	)
	if err != nil {
		u.logger.ErrorContext(
			ctx,
			"failed to fetch expired reservations",
			slog.String("error", err.Error()),
		)
		return err
	}

	var firstErr error

	for _, reservation := range expiredReservations {
		if err := u.ExpireReservation(ctx, reservation.ID); err != nil {
			u.logger.ErrorContext(
				ctx,
				"failed to process expired reservation",
				slog.String("reservation_id", reservation.ID.String()),
				slog.String("error", err.Error()),
			)

			if firstErr == nil {
				firstErr = err
			}
		}
	}

	return firstErr
}

func validateReservationRequest(req *CreateReservationRequest) error {
	normalizeTickets(req)

	hasSeats := len(req.SeatIDs) > 0
	hasTickets := len(req.Tickets) > 0

	if hasSeats == hasTickets {
		return domain.ErrInvalidReservationRequest
	}

	if req.UserID == uuid.Nil || req.EventID == uuid.Nil {
		return domain.ErrInvalidReservationRequest
	}

	if hasSeats {
		if req.Quantity != 0 {
			return domain.ErrInvalidReservationRequest
		}

		seen := make(map[uuid.UUID]struct{}, len(req.SeatIDs))
		for _, seatID := range req.SeatIDs {
			if seatID == uuid.Nil {
				return domain.ErrInvalidReservationRequest
			}

			if _, exists := seen[seatID]; exists {
				return domain.ErrInvalidReservationRequest
			}

			seen[seatID] = struct{}{}
		}
	}

	if hasTickets {
		seen := make(map[uuid.UUID]struct{}, len(req.Tickets))
		for _, t := range req.Tickets {
			if t.TicketTypeID == uuid.Nil || t.Quantity <= 0 {
				return domain.ErrInvalidReservationRequest
			}

			if _, exists := seen[t.TicketTypeID]; exists {
				return domain.ErrInvalidReservationRequest
			}

			seen[t.TicketTypeID] = struct{}{}
		}
	}

	return nil
}
