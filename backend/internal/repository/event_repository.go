package repository

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/repository/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type EventRepository struct {
	db          *gorm.DB
	logger      *slog.Logger
	appLocation *time.Location
	nowFunc     func() time.Time
}

func NewEventRepository(db *gorm.DB, logger *slog.Logger) *EventRepository {
	defaultLoc, _ := domain.LoadEventLocation("")
	return &EventRepository{
		db:          db,
		logger:      logger,
		appLocation: defaultLoc,
	}
}

func NewEventRepositoryWithLocation(db *gorm.DB, logger *slog.Logger, appLocation *time.Location) *EventRepository {
	repo := NewEventRepository(db, logger)
	repo.SetAppLocation(appLocation)
	return repo
}

// SetAppLocation configures the application timezone used for SQL schedule evaluations.
func (r *EventRepository) SetAppLocation(loc *time.Location) {
	if loc != nil {
		r.appLocation = loc
	}
}

// SetNowFunc overrides time.Now for deterministic lifecycle tests.
func (r *EventRepository) SetNowFunc(fn func() time.Time) {
	r.nowFunc = fn
}

func (r *EventRepository) now() time.Time {
	if r.nowFunc != nil {
		return r.nowFunc()
	}
	return time.Now()
}

func (r *EventRepository) appLoc() *time.Location {
	if r.appLocation != nil {
		return r.appLocation
	}
	defaultLoc, _ := domain.LoadEventLocation("")
	return defaultLoc
}

func (r *EventRepository) Create(event *domain.Event) error {
	eventModel := toEventModel(event)

	if err := r.db.Create(eventModel).Error; err != nil {
		r.logger.Error(
			"event_create_failed",
			"event_id", event.ID,
			"organizer_id", event.OrganizerID,
			"error", err,
		)

		return err
	}

	*event = *toEventDomain(eventModel)

	r.logger.Info(
		"event_created",
		"event_id", event.ID,
		"organizer_id", event.OrganizerID,
	)

	return nil
}

func (r *EventRepository) Update(event *domain.Event) error {
	if event == nil {
		return errors.New("event cannot be nil")
	}

	model := toEventModel(event)

	result := r.db.
		Model(&models.EventModel{}).
		Where("id = ?", event.ID).
		Updates(map[string]interface{}{
			"organizer_id":         model.OrganizerID,
			"category_id":          model.CategoryID,
			"venue_id":             model.VenueID,
			"event_type":           model.EventType,
			"online_url":           model.OnlineURL,
			"title":                model.Title,
			"description":          model.Description,
			"banner_url":           model.BannerURL,
			"language":             model.Language,
			"age_restriction":      model.AgeRestriction,
			"visibility":           model.Visibility,
			"highlights":           model.Highlights,
			"rules":                model.Rules,
			"attendee_information": model.AttendeeInformation,
			"status":               model.Status,
			"updated_at":           model.UpdatedAt,
		})

	if result.Error != nil {
		r.logger.Error(
			"event_update_failed",
			"event_id", event.ID,
			"error", result.Error,
		)

		return result.Error
	}

	if result.RowsAffected == 0 {
		r.logger.Warn(
			"event_update_not_found",
			"event_id", event.ID,
		)

		return domain.ErrEventNotFound
	}

	r.logger.Info(
		"event_updated",
		"event_id", event.ID,
		"organizer_id", event.OrganizerID,
	)

	return nil
}

func (r *EventRepository) Delete(id uuid.UUID) error {
	result := r.db.Where("id = ?", id).Delete(&models.EventModel{})
	if result.Error != nil {
		r.logger.Error(
			"event_delete_failed",
			"event_id", id,
			"error", result.Error,
		)
		return result.Error
	}

	if result.RowsAffected == 0 {
		r.logger.Warn(
			"event_delete_not_found",
			"event_id", id,
		)
		return domain.ErrEventNotFound
	}

	r.logger.Info("event_deleted", "event_id", id)
	return nil
}

func (r *EventRepository) FindByID(id uuid.UUID) (*domain.Event, error) {
	var eventModel models.EventModel

	if err := r.db.
		Where("id = ?", id).
		First(&eventModel).Error; err != nil {

		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrEventNotFound
		}

		r.logger.Error(
			"event_find_by_id_failed",
			"event_id", id,
			"error", err,
		)

		return nil, err
	}

	return toEventDomain(&eventModel), nil
}

func (r *EventRepository) FindByIDForUpdate(id uuid.UUID) (*domain.Event, error) {
	var eventModel models.EventModel

	if err := r.db.
		Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).
		Where("id = ?", id).
		First(&eventModel).Error; err != nil {

		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrEventNotFound
		}

		r.logger.Error(
			"event_find_by_id_for_update_failed",
			"event_id", id,
			"error", err,
		)

		return nil, err
	}

	return toEventDomain(&eventModel), nil
}

func (r *EventRepository) FindByOrganizerID(
	organizerID uuid.UUID,
	page int,
	limit int,
	status string,
	search string,
) ([]*domain.OrganizerEvent, int64, error) {

	var events []*domain.OrganizerEvent
	var total int64

	now := r.now()
	loc := r.appLoc()
	nowWall := formatWallClockTimestamp(now, loc)

	countQuery := r.db.
		Table("events AS e").
		Joins("LEFT JOIN event_schedules AS es ON es.event_id = e.id").
		Where("e.organizer_id = ?::uuid", organizerID)

	countQuery = applyEventStatusFilter(countQuery, status, now, loc)
	if search != "" {
		countQuery = countQuery.Where(
			"LOWER(e.title) LIKE ?",
			"%"+strings.ToLower(search)+"%",
		)
	}

	if err := countQuery.Count(&total).Error; err != nil {
		r.logger.Error(
			"event_list_count_failed",
			"organizer_id", organizerID,
			"error", err,
		)
		return nil, 0, err
	}

	listQuery := r.buildOrganizerEventsListQuery(organizerID, page, limit, status, search, now, loc, nowWall)

	if err := listQuery.
		Scan(&events).Error; err != nil {

		r.logger.Error(
			"event_list_fetch_failed",
			"organizer_id", organizerID,
			"page", page,
			"limit", limit,
			"status", status,
			"search", search,
			"error", err,
		)
		return nil, 0, err
	}

	r.logger.Info(
		"organizer_events_fetched",
		"organizer_id", organizerID,
		"count", len(events),
		"total", total,
		"page", page,
		"limit", limit,
	)

	return events, total, nil
}

func (r *EventRepository) buildOrganizerEventsListQuery(
	organizerID uuid.UUID,
	page int,
	limit int,
	status string,
	search string,
	now time.Time,
	loc *time.Location,
	nowWall string,
) *gorm.DB {
	offset := (page - 1) * limit

	listQuery := r.db.
		Table("events AS e").
		Select(fmt.Sprintf(`
			e.id,
			e.organizer_id,
			e.category_id,
			c.name AS category_name,

			e.venue_id,
			COALESCE(v.name, '') AS venue_name,
			COALESCE(v.city, '') AS venue_city,

			e.event_type,
			e.online_url,

			e.title,
			e.description,
			e.banner_url,
			e.language,
			e.age_restriction,

			e.visibility,
			e.status,
			%s AS lifecycle_status,

			COALESCE(eset.seat_layout_type, '') AS seat_layout_type,

			es.event_date,
			es.start_time,
			es.end_time,
			es.is_all_day,

			CASE
				WHEN eset.seat_layout_type = 'SEATED' THEN COALESCE((
					SELECT COUNT(*)
					FROM seats s
					INNER JOIN seat_rows sr ON sr.id = s.row_id
					INNER JOIN seat_sections ss ON ss.id = sr.section_id
					INNER JOIN seat_layouts sl ON sl.id = ss.seat_layout_id
					WHERE sl.event_id = e.id AND s.status != 'DISABLED'
				), 0)
				ELSE COALESCE((
					SELECT SUM(tt.total_quantity)
					FROM ticket_types tt
					WHERE tt.event_id = e.id
				), 0)
			END AS ticket_capacity,

			CASE
				WHEN eset.seat_layout_type = 'SEATED' THEN COALESCE((
					SELECT COUNT(*)
					FROM seats s
					INNER JOIN seat_rows sr ON sr.id = s.row_id
					INNER JOIN seat_sections ss ON ss.id = sr.section_id
					INNER JOIN seat_layouts sl ON sl.id = ss.seat_layout_id
					WHERE sl.event_id = e.id AND s.status = 'AVAILABLE'
				), 0)
				ELSE COALESCE((
					SELECT SUM(tt.available_quantity)
					FROM ticket_types tt
					WHERE tt.event_id = e.id
				), 0)
			END AS tickets_available,

			COALESCE((
				SELECT SUM(%s)
				FROM bookings b
				WHERE b.event_id = e.id
				  AND b.deleted_at IS NULL
			), 0) AS tickets_sold,

			e.created_at,
			e.updated_at
		`, eventLifecycleCaseSQL, authoritativeActiveTicketsForBookingExprSQL), nowWall, nowWall).
		Joins("INNER JOIN categories AS c ON c.id = e.category_id").
		Joins("LEFT JOIN venues AS v ON v.id = e.venue_id::uuid").
		Joins("LEFT JOIN event_schedules AS es ON es.event_id = e.id").
		Joins("LEFT JOIN event_settings AS eset ON eset.event_id = e.id").
		Where("e.organizer_id = ?::uuid", organizerID)

	listQuery = applyEventStatusFilter(listQuery, status, now, loc)
	if search != "" {
		listQuery = listQuery.Where(
			"LOWER(e.title) LIKE ?",
			"%"+strings.ToLower(search)+"%",
		)
	}

	return listQuery.
		Order("e.created_at DESC").
		Offset(offset).
		Limit(limit)
}

func toEventModel(event *domain.Event) *models.EventModel {
	return &models.EventModel{
		ID:                  event.ID,
		OrganizerID:         event.OrganizerID,
		CategoryID:          event.CategoryID,
		VenueID:             event.VenueID,
		EventType:           event.EventType,
		OnlineURL:           event.OnlineURL,
		Title:               event.Title,
		Description:         event.Description,
		BannerURL:           event.BannerURL,
		Language:            event.Language,
		AgeRestriction:      event.AgeRestriction,
		Visibility:          event.Visibility,
		Highlights:          event.Highlights,
		Rules:               event.Rules,
		AttendeeInformation: event.AttendeeInformation,
		Status:              event.Status,
		CreatedAt:           event.CreatedAt,
		UpdatedAt:           event.UpdatedAt,
	}
}

func toEventDomain(
	eventModel *models.EventModel,
) *domain.Event {
	return &domain.Event{
		ID:                  eventModel.ID,
		OrganizerID:         eventModel.OrganizerID,
		CategoryID:          eventModel.CategoryID,
		VenueID:             eventModel.VenueID,
		EventType:           eventModel.EventType,
		OnlineURL:           eventModel.OnlineURL,
		Title:               eventModel.Title,
		Description:         eventModel.Description,
		BannerURL:           eventModel.BannerURL,
		Language:            eventModel.Language,
		AgeRestriction:      eventModel.AgeRestriction,
		Visibility:          eventModel.Visibility,
		Highlights:          eventModel.Highlights,
		Rules:               eventModel.Rules,
		AttendeeInformation: eventModel.AttendeeInformation,
		Status:              eventModel.Status,
		CreatedAt:           eventModel.CreatedAt,
		UpdatedAt:           eventModel.UpdatedAt,
	}
}

func (r *EventRepository) FindPublicEvents(
	filter domain.PublicEventFilter,
) ([]*domain.PublicEvent, int64, error) {
	var events []*domain.PublicEvent
	var total int64

	now := r.now()
	loc := r.appLoc()
	nowWall := formatWallClockTimestamp(now, loc)

	baseQuery := r.buildPublicEventsBaseQuery(filter, nowWall)

	if err := baseQuery.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		r.logger.Error(
			"public_event_count_failed",
			"error", err,
		)

		return nil, 0, err
	}

	query := r.buildPublicEventsListQuery(baseQuery.Session(&gorm.Session{}), filter, nowWall)

	if err := query.Scan(&events).Error; err != nil {
		r.logger.Error(
			"public_event_fetch_failed",
			"page", filter.Page,
			"limit", filter.Limit,
			"error", err,
		)

		return nil, 0, err
	}

	r.logger.Info(
		"public_events_fetched",
		"count", len(events),
		"total", total,
		"page", filter.Page,
		"limit", filter.Limit,
	)

	return events, total, nil
}

func (r *EventRepository) buildPublicEventsBaseQuery(
	filter domain.PublicEventFilter,
	nowWall string,
) *gorm.DB {
	baseQuery := r.db.
		Table("events AS e").
		Joins("INNER JOIN categories AS c ON c.id = e.category_id").
		Joins("LEFT JOIN venues AS v ON v.id = e.venue_id").
		Joins("INNER JOIN event_schedules AS es ON es.event_id = e.id").
		Joins("LEFT JOIN event_settings AS eset ON eset.event_id = e.id").
		Where("e.visibility = ?", "PUBLIC").
		Where(activePublishedEventsConditionSQL, nowWall)

	if filter.Keyword != "" {
		keyword := "%" + strings.ToLower(filter.Keyword) + "%"

		baseQuery = baseQuery.Where(
			`(
				LOWER(e.title) LIKE ?
				OR LOWER(e.description) LIKE ?
				OR LOWER(c.name) LIKE ?
				OR LOWER(COALESCE(v.name, '')) LIKE ?
				OR LOWER(COALESCE(v.city, '')) LIKE ?
			)`,
			keyword,
			keyword,
			keyword,
			keyword,
			keyword,
		)
	}

	if filter.CategoryID != nil {
		baseQuery = baseQuery.Where(
			"e.category_id = ?",
			*filter.CategoryID,
		)
	}

	if filter.City != "" {
		cityPattern := "%" + strings.ToLower(filter.City) + "%"
		baseQuery = baseQuery.Where(
			`(LOWER(COALESCE(v.city, '')) = ? OR LOWER(COALESCE(v.city, '')) LIKE ? OR LOWER(COALESCE(v.name, '')) LIKE ?)`,
			strings.ToLower(filter.City),
			cityPattern,
			cityPattern,
		)
	}

	if filter.StartDate != nil && filter.EndDate != nil {
		baseQuery = baseQuery.Where(
			"es.event_date >= ? AND es.event_date <= ?",
			*filter.StartDate,
			*filter.EndDate,
		)
	} else if filter.StartDate != nil {
		baseQuery = baseQuery.Where(
			"es.event_date >= ?",
			*filter.StartDate,
		)
	} else if filter.EndDate != nil {
		baseQuery = baseQuery.Where(
			"es.event_date <= ?",
			*filter.EndDate,
		)
	} else if filter.EventDate != nil {
		baseQuery = baseQuery.Where(
			"es.event_date = ?",
			*filter.EventDate,
		)
	}

	if filter.MinPrice != nil || filter.MaxPrice != nil {
		if filter.MinPrice != nil && filter.MaxPrice != nil {
			baseQuery = baseQuery.Where(
				`((eset.seat_layout_type = 'SEATED' AND EXISTS (
					SELECT 1 FROM seat_sections ss
					INNER JOIN seat_layouts sl ON sl.id = ss.seat_layout_id
					WHERE sl.event_id = e.id AND ss.price >= ? AND ss.price <= ?
				)) OR (COALESCE(eset.seat_layout_type, '') != 'SEATED' AND EXISTS (
					SELECT 1 FROM ticket_types tt
					WHERE tt.event_id = e.id AND tt.price >= ? AND tt.price <= ?
				)))`,
				*filter.MinPrice, *filter.MaxPrice,
				*filter.MinPrice, *filter.MaxPrice,
			)
		} else if filter.MinPrice != nil {
			baseQuery = baseQuery.Where(
				`((eset.seat_layout_type = 'SEATED' AND EXISTS (
					SELECT 1 FROM seat_sections ss
					INNER JOIN seat_layouts sl ON sl.id = ss.seat_layout_id
					WHERE sl.event_id = e.id AND ss.price >= ?
				)) OR (COALESCE(eset.seat_layout_type, '') != 'SEATED' AND EXISTS (
					SELECT 1 FROM ticket_types tt
					WHERE tt.event_id = e.id AND tt.price >= ?
				)))`,
				*filter.MinPrice,
				*filter.MinPrice,
			)
		} else if filter.MaxPrice != nil {
			baseQuery = baseQuery.Where(
				`((eset.seat_layout_type = 'SEATED' AND EXISTS (
					SELECT 1 FROM seat_sections ss
					INNER JOIN seat_layouts sl ON sl.id = ss.seat_layout_id
					WHERE sl.event_id = e.id AND ss.price <= ?
				)) OR (COALESCE(eset.seat_layout_type, '') != 'SEATED' AND EXISTS (
					SELECT 1 FROM ticket_types tt
					WHERE tt.event_id = e.id AND tt.price <= ?
				)))`,
				*filter.MaxPrice,
				*filter.MaxPrice,
			)
		}
	}

	return baseQuery
}

func (r *EventRepository) buildPublicEventsListQuery(
	baseQuery *gorm.DB,
	filter domain.PublicEventFilter,
	nowWall string,
) *gorm.DB {
	offset := (filter.Page - 1) * filter.Limit

	query := baseQuery.
		Select(fmt.Sprintf(`
			e.id,
			e.category_id,
			c.name AS category_name,

			e.venue_id,
			COALESCE(v.name, '') AS venue_name,
			COALESCE(v.city, '') AS venue_city,

			e.event_type,
			e.title,
			e.description,
			e.banner_url,
			e.language,
			e.age_restriction,
			e.visibility,
			e.status,
			%s AS lifecycle_status,

			es.event_date,
			es.start_time,
			es.end_time,
			es.is_all_day,

			CASE
				WHEN eset.seat_layout_type = 'SEATED' THEN
					COALESCE((
						SELECT MIN(ss.price)
						FROM seat_sections ss
						INNER JOIN seat_layouts sl
							ON sl.id = ss.seat_layout_id
						WHERE sl.event_id = e.id
					), 0)
				ELSE
					COALESCE((
						SELECT MIN(tt.price)
						FROM ticket_types tt
						WHERE tt.event_id = e.id
					), 0)
			END AS starting_price,

			e.created_at,
			e.updated_at
		`, eventLifecycleCaseSQL), nowWall, nowWall)

	switch strings.ToLower(strings.TrimSpace(filter.Sort)) {
	case "price_asc":
		query = query.Order("starting_price ASC").Order("es.event_date ASC")
	case "price_desc":
		query = query.Order("starting_price DESC").Order("es.event_date ASC")
	case "date_desc":
		query = query.Order("es.event_date DESC").Order("es.start_time DESC").Order("e.created_at DESC")
	case "newest":
		query = query.Order("e.created_at DESC")
	case "date_asc":
		fallthrough
	default:
		query = query.Order("es.event_date ASC").Order("es.start_time ASC").Order("e.created_at DESC")
	}

	return query.Offset(offset).Limit(filter.Limit)
}

func (r *EventRepository) FindAllEvents(
	filter domain.AdminEventFilter,
) ([]*domain.AdminEventListItem, int64, error) {
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.Limit <= 0 {
		filter.Limit = 10
	}

	now := r.now()
	loc := r.appLoc()
	nowWall := formatWallClockTimestamp(now, loc)
	var events []*domain.AdminEventListItem
	var total int64

	countQuery := r.db.Table("events AS e").
		Joins("LEFT JOIN organizer_profiles AS op ON op.organizer_id = e.organizer_id").
		Joins("LEFT JOIN categories AS c ON c.id = e.category_id").
		Joins("LEFT JOIN event_schedules AS es ON es.event_id = e.id")

	countQuery = applyEventStatusFilter(countQuery, filter.Status, now, loc)
	if filter.CategoryID != nil {
		countQuery = countQuery.Where("e.category_id = ?", *filter.CategoryID)
	}
	if filter.EventType != "" && !strings.EqualFold(filter.EventType, "ALL") {
		countQuery = countQuery.Where("e.event_type = ?", strings.ToUpper(filter.EventType))
	}
	if filter.OrganizerID != nil {
		countQuery = countQuery.Where("e.organizer_id = ?", *filter.OrganizerID)
	}
	if strings.TrimSpace(filter.Search) != "" {
		searchTerm := "%" + strings.ToLower(strings.TrimSpace(filter.Search)) + "%"
		countQuery = countQuery.Where(
			"(LOWER(e.title) LIKE ? OR LOWER(op.business_name) LIKE ? OR LOWER(c.name) LIKE ?)",
			searchTerm, searchTerm, searchTerm,
		)
	}

	if err := countQuery.Count(&total).Error; err != nil {
		r.logger.Error("admin_event_list_count_failed", "error", err)
		return nil, 0, err
	}

	listQuery := r.buildAdminEventsListQuery(filter, now, loc, nowWall)

	if err := listQuery.
		Scan(&events).Error; err != nil {
		r.logger.Error("admin_event_list_fetch_failed", "error", err)
		return nil, 0, err
	}

	return events, total, nil
}

func (r *EventRepository) buildAdminEventsListQuery(
	filter domain.AdminEventFilter,
	now time.Time,
	loc *time.Location,
	nowWall string,
) *gorm.DB {
	offset := (filter.Page - 1) * filter.Limit

	listQuery := r.db.Table("events AS e").
		Select(fmt.Sprintf(`
			e.id,
			e.organizer_id,
			COALESCE(op.business_name, '') AS organizer_business_name,
			COALESCE(op.email, u.email, '') AS organizer_email,

			e.category_id,
			COALESCE(c.name, '') AS category_name,

			e.venue_id,
			COALESCE(v.name, '') AS venue_name,
			COALESCE(v.city, '') AS venue_city,

			e.event_type,
			e.online_url,

			e.title,
			e.description,
			e.banner_url,
			e.language,
			e.age_restriction,

			e.visibility,
			e.status,
			%s AS lifecycle_status,

			COALESCE(eset.seat_layout_type, '') AS seat_layout_type,

			es.event_date,
			es.start_time,
			es.end_time,
			es.is_all_day,

			CASE
				WHEN eset.seat_layout_type = 'SEATED' THEN COALESCE((
					SELECT COUNT(*)
					FROM seats s
					INNER JOIN seat_rows sr ON sr.id = s.row_id
					INNER JOIN seat_sections ss ON ss.id = sr.section_id
					INNER JOIN seat_layouts sl ON sl.id = ss.seat_layout_id
					WHERE sl.event_id = e.id AND s.status != 'DISABLED'
				), 0)
				ELSE COALESCE((
					SELECT SUM(tt.total_quantity)
					FROM ticket_types tt
					WHERE tt.event_id = e.id
				), 0)
			END AS ticket_capacity,

			CASE
				WHEN eset.seat_layout_type = 'SEATED' THEN COALESCE((
					SELECT COUNT(*)
					FROM seats s
					INNER JOIN seat_rows sr ON sr.id = s.row_id
					INNER JOIN seat_sections ss ON ss.id = sr.section_id
					INNER JOIN seat_layouts sl ON sl.id = ss.seat_layout_id
					WHERE sl.event_id = e.id AND s.status = 'AVAILABLE'
				), 0)
				ELSE COALESCE((
					SELECT SUM(tt.available_quantity)
					FROM ticket_types tt
					WHERE tt.event_id = e.id
				), 0)
			END AS tickets_available,

			COALESCE((
				SELECT SUM(%s)
				FROM bookings b
				WHERE b.event_id = e.id
				  AND b.deleted_at IS NULL
			), 0) AS tickets_sold,

			e.created_at,
			e.updated_at
		`, eventLifecycleCaseSQL, authoritativeActiveTicketsForBookingExprSQL), nowWall, nowWall).
		Joins("LEFT JOIN organizer_profiles AS op ON op.organizer_id = e.organizer_id").
		Joins("LEFT JOIN organizers AS o ON o.id = e.organizer_id").
		Joins("LEFT JOIN users AS u ON u.id = o.user_id").
		Joins("LEFT JOIN categories AS c ON c.id = e.category_id").
		Joins("LEFT JOIN venues AS v ON v.id = e.venue_id::uuid").
		Joins("LEFT JOIN event_schedules AS es ON es.event_id = e.id").
		Joins("LEFT JOIN event_settings AS eset ON eset.event_id = e.id")

	listQuery = applyEventStatusFilter(listQuery, filter.Status, now, loc)
	if filter.CategoryID != nil {
		listQuery = listQuery.Where("e.category_id = ?", *filter.CategoryID)
	}
	if filter.EventType != "" && !strings.EqualFold(filter.EventType, "ALL") {
		listQuery = listQuery.Where("e.event_type = ?", strings.ToUpper(filter.EventType))
	}
	if filter.OrganizerID != nil {
		listQuery = listQuery.Where("e.organizer_id = ?", *filter.OrganizerID)
	}
	if strings.TrimSpace(filter.Search) != "" {
		searchTerm := "%" + strings.ToLower(strings.TrimSpace(filter.Search)) + "%"
		listQuery = listQuery.Where(
			"(LOWER(e.title) LIKE ? OR LOWER(op.business_name) LIKE ? OR LOWER(c.name) LIKE ?)",
			searchTerm, searchTerm, searchTerm,
		)
	}

	return listQuery.
		Order("e.created_at DESC").
		Offset(offset).
		Limit(filter.Limit)
}

func (r *EventRepository) GetAdminStatusCounts() (domain.AdminEventStatusCounts, error) {
	var statusCounts domain.AdminEventStatusCounts

	now := r.now()
	loc := r.appLoc()
	nowWall := formatWallClockTimestamp(now, loc)

	queryStr := fmt.Sprintf(`
		SELECT
			COUNT(*) AS total,
			COALESCE(SUM(CASE WHEN e.status = 'PUBLISHED' THEN 1 ELSE 0 END), 0) AS published,
			COALESCE(SUM(CASE WHEN e.status = 'DRAFT' THEN 1 ELSE 0 END), 0) AS draft,
			COALESCE(SUM(CASE WHEN e.status = 'CANCELLED' THEN 1 ELSE 0 END), 0) AS cancelled,
			COALESCE(SUM(CASE WHEN %s THEN 1 ELSE 0 END), 0) AS upcoming,
			COALESCE(SUM(CASE WHEN %s THEN 1 ELSE 0 END), 0) AS ongoing,
			COALESCE(SUM(CASE WHEN %s THEN 1 ELSE 0 END), 0) AS completed
		FROM events AS e
		LEFT JOIN event_schedules AS es ON es.event_id = e.id
	`, upcomingPublishedEventsConditionSQL, ongoingPublishedEventsConditionSQL, completedPublishedEventsConditionSQL)

	if err := r.db.Raw(queryStr, nowWall, nowWall, nowWall, nowWall).Scan(&statusCounts).Error; err != nil {
		r.logger.Error("event_status_counts_failed", "error", err)
		return statusCounts, err
	}

	return statusCounts, nil
}
