package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/repository/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type bookingRepository struct {
	db     *gorm.DB
	logger *slog.Logger
}

func NewBookingRepository(db *gorm.DB, logger *slog.Logger) domain.BookingRepository {
	return &bookingRepository{
		db:     db,
		logger: logger,
	}
}

// Create persists a booking and its items.
// It relies on the surrounding transaction manager for atomicity.
func (r *bookingRepository) Create(
	ctx context.Context,
	booking *domain.Booking,
	items []domain.BookingItem,
) error {
	if booking == nil || len(items) == 0 {
		return errors.New("booking and at least one booking item are required")
	}

	bookingModel := bookingToModel(booking)

	itemModels := make([]models.BookingItemModel, 0, len(items))
	for _, item := range items {
		itemModels = append(itemModels, models.BookingItemModel{
			ID:           item.ID,
			BookingID:    booking.ID,
			SeatID:       item.SeatID,
			TicketTypeID: item.TicketTypeID,
			Quantity:     item.Quantity,
			UnitPrice:    item.UnitPrice,
			TotalPrice:   item.TotalPrice,
			CreatedAt:    item.CreatedAt,
			UpdatedAt:    item.UpdatedAt,
		})
	}

	db := r.db.WithContext(ctx)

	if err := db.Create(bookingModel).Error; err != nil {
		if isDuplicateReservationBooking(err) {
			r.logger.WarnContext(ctx, "duplicate reservation booking rejected",
				slog.String("user_id", booking.UserID.String()),
				slog.String("error", err.Error()),
			)
			return domain.ErrDuplicateReservationBooking
		}

		r.logger.ErrorContext(ctx, "failed to create booking",
			slog.String("booking_id", booking.ID.String()),
			slog.String("booking_number", booking.BookingNumber),
			slog.String("user_id", booking.UserID.String()),
			slog.String("event_id", booking.EventID.String()),
			slog.String("error", err.Error()),
		)
		return err
	}

	if err := db.Create(&itemModels).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to create booking items",
			slog.String("booking_id", booking.ID.String()),
			slog.Int("item_count", len(itemModels)),
			slog.String("error", err.Error()),
		)
		return err
	}

	return nil
}

func (r *bookingRepository) FindByID(
	ctx context.Context,
	id uuid.UUID,
) (*domain.Booking, error) {
	var bookingModel models.BookingModel

	err := r.db.WithContext(ctx).
		Where("id = ?", id).
		First(&bookingModel).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrBookingNotFound
		}

		r.logger.ErrorContext(ctx, "failed to find booking by ID",
			slog.String("booking_id", id.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	return bookingFromModel(&bookingModel), nil
}

func (r *bookingRepository) FindByIDForUpdate(
	ctx context.Context,
	id uuid.UUID,
) (*domain.Booking, error) {
	var bookingModel models.BookingModel

	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", id).
		First(&bookingModel).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrBookingNotFound
		}

		r.logger.ErrorContext(ctx, "failed to lock booking by ID",
			slog.String("booking_id", id.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	return bookingFromModel(&bookingModel), nil
}

func (r *bookingRepository) FindByBookingNumber(
	ctx context.Context,
	bookingNumber string,
) (*domain.Booking, error) {
	var bookingModel models.BookingModel

	err := r.db.WithContext(ctx).
		Where("LOWER(booking_number) = LOWER(?)", strings.TrimSpace(bookingNumber)).
		First(&bookingModel).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrBookingNotFound
		}

		r.logger.ErrorContext(ctx, "failed to find booking by booking number",
			slog.String("booking_number", bookingNumber),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	return bookingFromModel(&bookingModel), nil
}

func (r *bookingRepository) FindByReservationID(
	ctx context.Context,
	reservationID uuid.UUID,
) (*domain.Booking, error) {
	var bookingModel models.BookingModel

	err := r.db.WithContext(ctx).
		Where("reservation_id = ?", reservationID).
		First(&bookingModel).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrBookingNotFound
		}

		r.logger.ErrorContext(ctx, "failed to find booking by reservation ID",
			slog.String("reservation_id", reservationID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	return bookingFromModel(&bookingModel), nil
}

func (r *bookingRepository) UpdateStatus(
	ctx context.Context,
	id uuid.UUID,
	status string,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.BookingModel{}).
		Where("id = ?", id).
		Update("status", status)

	if result.Error != nil {
		r.logger.ErrorContext(ctx, "failed to update booking status",
			slog.String("booking_id", id.String()),
			slog.String("error", result.Error.Error()),
		)
		return result.Error
	}

	if result.RowsAffected == 0 {
		return domain.ErrBookingNotFound
	}

	r.logger.InfoContext(ctx, "booking status updated",
		slog.String("booking_id", id.String()),
		slog.String("status", status),
	)

	return nil
}

func (r *bookingRepository) ConfirmPending(
	ctx context.Context,
	id uuid.UUID,
) error {
	result := r.db.WithContext(ctx).
		Model(&models.BookingModel{}).
		Where(
			"id = ? AND status = ?",
			id,
			domain.BookingStatusPending,
		).
		Update("status", domain.BookingStatusConfirmed)

	if result.Error != nil {
		r.logger.ErrorContext(ctx, "failed to confirm pending booking",
			slog.String("booking_id", id.String()),
			slog.Any("error", result.Error),
		)
		return result.Error
	}

	if result.RowsAffected == 0 {
		return domain.ErrBookingNotFound
	}

	r.logger.InfoContext(ctx, "booking confirmed",
		slog.String("booking_id", id.String()),
	)

	return nil
}

func (r *bookingRepository) FindByUserID(
	ctx context.Context,
	userID uuid.UUID,
) ([]domain.Booking, error) {
	var bookingModels []models.BookingModel

	err := r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("created_at DESC").
		Find(&bookingModels).Error

	if err != nil {
		r.logger.ErrorContext(ctx, "failed to find bookings by user ID",
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	bookings := make([]domain.Booking, 0, len(bookingModels))
	for _, m := range bookingModels {
		bookings = append(bookings, *bookingFromModel(&m))
	}

	return bookings, nil
}

func (r *bookingRepository) FindByUserIDPaginated(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.CustomerBookingFilter,
) ([]domain.Booking, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	limit := filter.Limit
	if limit < 1 {
		limit = 5
	} else if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit

	query := r.db.WithContext(ctx).
		Model(&models.BookingModel{}).
		Where("bookings.user_id = ?", userID)

	status := strings.ToUpper(strings.TrimSpace(filter.Status))
	switch status {
	case "CONFIRMED":
		query = query.Where("bookings.status IN ?", []string{domain.BookingStatusConfirmed, "COMPLETED", domain.BookingStatusPartiallyCancelled})
	case "CANCELLED":
		query = query.Where("bookings.status = ?", domain.BookingStatusCancelled)
	case "PARTIALLY_CANCELLED":
		query = query.Where("bookings.status = ?", domain.BookingStatusPartiallyCancelled)
	case "REFUNDED":
		query = query.Where("bookings.status = ?", "REFUNDED")
	}

	search := strings.TrimSpace(filter.Search)
	if search != "" {
		query = query.
			Joins("LEFT JOIN events ON events.id = bookings.event_id").
			Where("(bookings.booking_number ILIKE ? OR events.title ILIKE ?)", "%"+search+"%", "%"+search+"%")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to count customer bookings",
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
		return nil, 0, err
	}

	if total == 0 {
		return []domain.Booking{}, 0, nil
	}

	if strings.ToLower(strings.TrimSpace(filter.SortBy)) == "oldest" {
		query = query.Order("bookings.created_at ASC")
	} else {
		query = query.Order("bookings.created_at DESC")
	}

	var bookingModels []models.BookingModel
	if err := query.Select("bookings.*").Offset(offset).Limit(limit).Find(&bookingModels).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to find paginated customer bookings",
			slog.String("user_id", userID.String()),
			slog.String("error", err.Error()),
		)
		return nil, 0, err
	}

	bookings := make([]domain.Booking, 0, len(bookingModels))
	for _, m := range bookingModels {
		bookings = append(bookings, *bookingFromModel(&m))
	}

	return bookings, total, nil
}

func (r *bookingRepository) FindWithItemsByID(
	ctx context.Context,
	id uuid.UUID,
) (*domain.Booking, []domain.BookingItem, error) {
	booking, err := r.FindByID(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	items, err := r.FindItemsByBookingID(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	if items == nil {
		items = []domain.BookingItem{}
	}

	return booking, items, nil
}

func (r *bookingRepository) FindItemsByBookingID(
	ctx context.Context,
	bookingID uuid.UUID,
) ([]domain.BookingItem, error) {
	var itemModels []models.BookingItemModel

	if err := r.db.WithContext(ctx).
		Where("booking_id = ?", bookingID).
		Find(&itemModels).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to find booking items",
			slog.String("booking_id", bookingID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	items := make([]domain.BookingItem, 0, len(itemModels))
	for _, item := range itemModels {
		items = append(items, domain.BookingItem{
			ID:           item.ID,
			BookingID:    item.BookingID,
			SeatID:       item.SeatID,
			TicketTypeID: item.TicketTypeID,
			Quantity:     item.Quantity,
			UnitPrice:    item.UnitPrice,
			TotalPrice:   item.TotalPrice,
			CreatedAt:    item.CreatedAt,
			UpdatedAt:    item.UpdatedAt,
		})
	}

	return items, nil
}

func (r *bookingRepository) FindItemsByBookingIDs(
	ctx context.Context,
	bookingIDs []uuid.UUID,
) (map[uuid.UUID][]domain.BookingItem, error) {
	result := make(map[uuid.UUID][]domain.BookingItem)
	if len(bookingIDs) == 0 {
		return result, nil
	}

	var itemModels []models.BookingItemModel
	if err := r.db.WithContext(ctx).
		Where("booking_id IN ?", bookingIDs).
		Find(&itemModels).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to find booking items by booking IDs",
			slog.Int("booking_count", len(bookingIDs)),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	for _, item := range itemModels {
		result[item.BookingID] = append(result[item.BookingID], domain.BookingItem{
			ID:           item.ID,
			BookingID:    item.BookingID,
			SeatID:       item.SeatID,
			TicketTypeID: item.TicketTypeID,
			Quantity:     item.Quantity,
			UnitPrice:    item.UnitPrice,
			TotalPrice:   item.TotalPrice,
			CreatedAt:    item.CreatedAt,
			UpdatedAt:    item.UpdatedAt,
		})
	}

	return result, nil
}

func (r *bookingRepository) FindByEventID(
	ctx context.Context,
	eventID uuid.UUID,
) ([]domain.Booking, error) {
	var bookingModels []models.BookingModel

	if err := r.db.WithContext(ctx).
		Where("event_id = ?", eventID).
		Order("created_at ASC").
		Find(&bookingModels).Error; err != nil {
		r.logger.ErrorContext(ctx, "failed to find bookings by event id",
			slog.String("event_id", eventID.String()),
			slog.String("error", err.Error()),
		)
		return nil, err
	}

	bookings := make([]domain.Booking, len(bookingModels))
	for i := range bookingModels {
		bookings[i] = *bookingFromModel(&bookingModels[i])
	}

	return bookings, nil
}

func (r *bookingRepository) CountConfirmedByEventID(
	ctx context.Context,
	eventID uuid.UUID,
) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&models.BookingModel{}).
		Where("event_id = ? AND status = ?", eventID, domain.BookingStatusConfirmed).
		Count(&count).Error
	if err != nil {
		r.logger.ErrorContext(ctx, "failed to count confirmed bookings by event id", "event_id", eventID, "error", err)
		return 0, err
	}
	return count, nil
}

func (r *bookingRepository) CountByEventID(
	ctx context.Context,
	eventID uuid.UUID,
) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&models.BookingModel{}).
		Where("event_id = ?", eventID).
		Count(&count).Error
	if err != nil {
		r.logger.ErrorContext(ctx, "failed to count bookings by event id", "event_id", eventID, "error", err)
		return 0, err
	}
	return count, nil
}

func (r *bookingRepository) GetBookingStatsByEventID(
	ctx context.Context,
	eventID uuid.UUID,
) (domain.AdminEventBookingStats, error) {
	var stats domain.AdminEventBookingStats
	db := r.db.WithContext(ctx)

	type bookingAgg struct {
		TotalBookings             int64           `gorm:"column:total_bookings"`
		ConfirmedBookings         int64           `gorm:"column:confirmed_bookings"`
		CancelledBookings         int64           `gorm:"column:cancelled_bookings"`
		TicketsSold               int64           `gorm:"column:tickets_sold"`
		GrossCapturedRevenue      decimal.Decimal `gorm:"column:gross_captured_revenue"`
		TotalRefundedAmount       decimal.Decimal `gorm:"column:total_refunded_amount"`
		ExceptionalCapturedAmount decimal.Decimal `gorm:"column:exceptional_captured_amount"`
		ExceptionalRefundedAmount decimal.Decimal `gorm:"column:exceptional_refunded_amount"`
	}

	selectClause := fmt.Sprintf(`
		COUNT(*) AS total_bookings,
		COUNT(CASE WHEN b.status = 'CONFIRMED' THEN 1 END) AS confirmed_bookings,
		COUNT(CASE WHEN b.status = 'CANCELLED' THEN 1 END) AS cancelled_bookings,
		COALESCE(SUM(%s), 0) AS tickets_sold,
		COALESCE(SUM(%s), 0) AS gross_captured_revenue,
		COALESCE(SUM(%s), 0) AS total_refunded_amount,
		COALESCE(SUM(%s), 0) AS exceptional_captured_amount,
		COALESCE(SUM(%s), 0) AS exceptional_refunded_amount
	`,
		authoritativeActiveTicketsForBookingExprSQL,
		primaryCapturedPaymentAmountExprSQL,
		eligibleBookingRefundedAmountExprSQL,
		exceptionalCapturedPaymentAmountExprSQL,
		exceptionalBookingRefundedAmountExprSQL,
	)

	var agg bookingAgg
	err := db.Table("bookings b").
		Select(selectClause).
		Where("b.event_id = ? AND b.deleted_at IS NULL", eventID).
		Scan(&agg).Error
	if err != nil {
		return stats, err
	}

	netCaptured := computeOrganizerNetCaptured(agg.GrossCapturedRevenue, agg.TotalRefundedAmount)

	stats.TotalBookings = agg.TotalBookings
	stats.ConfirmedBookings = agg.ConfirmedBookings
	stats.CancelledBookings = agg.CancelledBookings
	stats.TicketsSold = agg.TicketsSold
	stats.GrossCapturedRevenue = agg.GrossCapturedRevenue
	stats.TotalRefundedAmount = agg.TotalRefundedAmount
	stats.NetCapturedRevenue = netCaptured
	stats.ExceptionalCapturedAmount = agg.ExceptionalCapturedAmount
	stats.ExceptionalRefundedAmount = agg.ExceptionalRefundedAmount
	// TotalRevenue preserves gross captured revenue semantics for existing consumers.
	stats.TotalRevenue = agg.GrossCapturedRevenue

	return stats, nil
}

func (r *bookingRepository) GetConfirmedSoldByTicketTypeByEventID(
	ctx context.Context,
	eventID uuid.UUID,
) (map[uuid.UUID]int, error) {
	type tierSoldRow struct {
		TicketTypeID uuid.UUID `gorm:"column:ticket_type_id"`
		SoldQuantity int       `gorm:"column:sold_quantity"`
	}

	query := fmt.Sprintf(`
		SELECT ticket_type_id, COALESCE(SUM(sold_quantity), 0) AS sold_quantity
		FROM (
			SELECT t.ticket_type_id AS ticket_type_id, COUNT(t.id) AS sold_quantity
			FROM tickets t
			INNER JOIN bookings b ON b.id = t.booking_id
			WHERE b.event_id = ?
			  AND b.deleted_at IS NULL
			  AND b.status IN ('CONFIRMED', 'PARTIALLY_CANCELLED')
			  AND t.ticket_type_id IS NOT NULL
			  AND t.status IN ('VALID', 'USED')
			  AND %s
			GROUP BY t.ticket_type_id

			UNION ALL

			SELECT bi.ticket_type_id AS ticket_type_id, COALESCE(SUM(bi.quantity), 0) AS sold_quantity
			FROM booking_items bi
			INNER JOIN bookings b ON b.id = bi.booking_id
			WHERE b.event_id = ?
			  AND b.deleted_at IS NULL
			  AND b.status = 'CONFIRMED'
			  AND bi.ticket_type_id IS NOT NULL
			  AND %s
			  AND NOT EXISTS (SELECT 1 FROM tickets t WHERE t.booking_id = b.id)
			  AND NOT EXISTS (SELECT 1 FROM refunds r WHERE r.booking_id = b.id AND r.status = 'SUCCESS')
			GROUP BY bi.ticket_type_id
		) AS tier_counts
		GROUP BY ticket_type_id
	`, authoritativeSuccessfulPaymentExistsSQL, authoritativeSuccessfulPaymentExistsSQL)

	var rows []tierSoldRow
	if err := r.db.WithContext(ctx).Raw(query, eventID, eventID).Scan(&rows).Error; err != nil {
		return nil, err
	}

	result := make(map[uuid.UUID]int, len(rows))
	for _, row := range rows {
		result[row.TicketTypeID] = row.SoldQuantity
	}

	return result, nil
}

func bookingToModel(booking *domain.Booking) *models.BookingModel {
	return &models.BookingModel{
		ID:                        booking.ID,
		BookingNumber:             booking.BookingNumber,
		UserID:                    booking.UserID,
		EventID:                   booking.EventID,
		ReservationID:             booking.ReservationID,
		Subtotal:                  booking.Subtotal,
		PlatformFee:               booking.PlatformFee,
		Tax:                       booking.Tax,
		Discount:                  booking.Discount,
		Total:                     booking.Total,
		CancellationAllowed:       booking.CancellationAllowed,
		CancellationDeadlineHours: booking.CancellationDeadlineHours,
		RefundPolicy:              booking.RefundPolicy,
		RefundPercentage:          booking.RefundPercentage,
		Status:                    booking.Status,
		CreatedAt:                 booking.CreatedAt,
		UpdatedAt:                 booking.UpdatedAt,
	}
}

func bookingFromModel(model *models.BookingModel) *domain.Booking {
	return &domain.Booking{
		ID:                        model.ID,
		BookingNumber:             model.BookingNumber,
		UserID:                    model.UserID,
		EventID:                   model.EventID,
		ReservationID:             model.ReservationID,
		Subtotal:                  model.Subtotal,
		PlatformFee:               model.PlatformFee,
		Tax:                       model.Tax,
		Discount:                  model.Discount,
		Total:                     model.Total,
		CancellationAllowed:       model.CancellationAllowed,
		CancellationDeadlineHours: model.CancellationDeadlineHours,
		RefundPolicy:              model.RefundPolicy,
		RefundPercentage:          model.RefundPercentage,
		Status:                    model.Status,
		CreatedAt:                 model.CreatedAt,
		UpdatedAt:                 model.UpdatedAt,
	}
}

func isDuplicateReservationBooking(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) &&
		pgErr.Code == "23505" && //unique constraint violation code 23505
		pgErr.ConstraintName == "uq_bookings_reservation_id"
}
