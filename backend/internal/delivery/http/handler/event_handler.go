package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
	eventUsecase "github.com/adhithyan443/EventHub/backend/internal/usecase/events"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const maxEventBannerSize = 5 * 1024 * 1024 // 5 MB

type EventHandler struct {
	eventUsecase *eventUsecase.EventUsecase
	logger       *slog.Logger
}

func NewEventHandler(
	eventUsecase *eventUsecase.EventUsecase,
	logger *slog.Logger,
) *EventHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &EventHandler{
		eventUsecase: eventUsecase,
		logger:       logger,
	}
}

type CreateEventRequest struct {
	CategoryID uuid.UUID `json:"category_id"`

	EventType string `json:"event_type"`
	OnlineURL string `json:"online_url"`

	Title          string `json:"title"`
	Description    string `json:"description"`
	BannerURL      string `json:"banner_url"`
	Language       string `json:"language"`
	AgeRestriction int    `json:"age_restriction"`

	EventDate string `json:"event_date"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`

	SeatLayoutType      string              `json:"seat_layout_type"`
	BookingLimitPerUser int                 `json:"booking_limit_per_user"`
	TicketTypes         []TicketTypeRequest `json:"ticket_types"`
	SeatLayout          SeatLayoutRequest   `json:"seat_layout"`

	CancellationAllowed       bool `json:"cancellation_allowed"`
	CancellationDeadlineHours int  `json:"cancellation_deadline_hours"`

	Venue VenueRequest `json:"venue"`

	Contact             EventContactRequest `json:"contact"`
	Visibility          string              `json:"visibility"`
	Highlights          string              `json:"highlights"`
	Rules               string              `json:"rules"`
	AttendeeInformation string              `json:"attendee_information"`

	IsAllDay bool `json:"is_all_day"`

	SalesStartDate string `json:"sales_start_date"`
	SalesEndDate   string `json:"sales_end_date"`

	RefundPolicy     string `json:"refund_policy"`
	RefundPercentage int    `json:"refund_percentage"`
}

type UpdateEventRequest struct {
	CategoryID          uuid.UUID    `json:"category_id"`
	VenueID             *uuid.UUID   `json:"venue_id"`
	Venue               VenueRequest `json:"venue"`
	EventType           string       `json:"event_type"`
	OnlineURL           string       `json:"online_url"`
	Title               string       `json:"title"`
	Description         string       `json:"description"`
	Language            string       `json:"language"`
	AgeRestriction      int          `json:"age_restriction"`
	Visibility          string       `json:"visibility"`
	Highlights          string       `json:"highlights"`
	Rules               string       `json:"rules"`
	AttendeeInformation string       `json:"attendee_information"`

	EventDate string `json:"event_date"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	IsAllDay  bool   `json:"is_all_day"`

	SeatLayoutType string `json:"seat_layout_type"`

	BookingLimitPerUser int    `json:"booking_limit_per_user"`
	SalesStartDate      string `json:"sales_start_date"`
	SalesEndDate        string `json:"sales_end_date"`

	CancellationAllowed       bool   `json:"cancellation_allowed"`
	CancellationDeadlineHours int    `json:"cancellation_deadline_hours"`
	RefundPolicy              string `json:"refund_policy"`
	RefundPercentage          int    `json:"refund_percentage"`

	Contact     EventContactRequest `json:"contact"`
	TicketTypes []TicketTypeRequest `json:"ticket_types"`
}

type EventContactRequest struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Email string `json:"email"`
}

type VenueRequest struct {
	GooglePlaceID string  `json:"google_place_id"`
	Name          string  `json:"name"`
	Address       string  `json:"address"`
	City          string  `json:"city"`
	State         string  `json:"state"`
	Country       string  `json:"country"`
	PostalCode    string  `json:"postal_code"`
	Latitude      float64 `json:"latitude"`
	Longitude     float64 `json:"longitude"`
}

type TicketTypeRequest struct {
	ID          *uuid.UUID `json:"id,omitempty"`
	Name        string     `json:"name"`
	Price       float64    `json:"price"`
	Capacity    int        `json:"capacity"`
	Description string     `json:"description"`
}

type SeatLayoutRequest struct {
	LayoutName string               `json:"layout_name"`
	Columns    []SeatColumnRequest  `json:"columns"`
	Sections   []SeatSectionRequest `json:"sections"`
}

type SeatColumnRequest struct {
	ID         *uuid.UUID `json:"id,omitempty"`
	Label      string     `json:"label"`
	OrderIndex int        `json:"order_index"`
}

type SeatSectionRequest struct {
	Name  string           `json:"name"`
	Price float64          `json:"price"`
	Rows  []SeatRowRequest `json:"rows"`
}

type SeatRowRequest struct {
	RowName   string            `json:"row_name"`
	Seats     int               `json:"seats"`
	SeatsList []SeatItemRequest `json:"seats_list,omitempty"`
}

type SeatItemRequest struct {
	ID         *uuid.UUID `json:"id,omitempty"`
	ColumnID   *uuid.UUID `json:"column_id,omitempty"`
	GridCol    int        `json:"grid_col"`
	SeatNumber int        `json:"seat_number"`
	Status     string     `json:"status,omitempty"`
}

func (h *EventHandler) CreateEvent(ctx *gin.Context) {
	userID, err := getAuthenticatedUserID(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	h.logger.Info(
		"event_multipart_request_received",
		"user_id", userID,
		"content_length", ctx.Request.ContentLength,
	)

	// 1. Read "event" JSON field from multipart form.
	eventJSON := ctx.Request.FormValue("event")
	if eventJSON == "" {
		eventJSON = ctx.PostForm("event")
	}

	if eventJSON == "" {
		h.logger.Warn(
			"event_create_missing_event_payload",
			"user_id", userID,
		)

		ctx.Error(
			appErrors.NewValidationError(
				"event data is required",
			),
		)
		return
	}

	var req CreateEventRequest
	if err := json.Unmarshal([]byte(eventJSON), &req); err != nil {
		h.logger.Warn(
			"event_create_invalid_event_json",
			"user_id", userID,
			"error", err,
		)

		ctx.Error(
			appErrors.NewValidationError(
				"invalid event data",
			),
		)
		return
	}

	// 2. Read "banner" file from multipart form.
	bannerHeader, err := ctx.FormFile("banner")
	if err != nil {
		h.logger.Warn(
			"event_banner_validation_failed",
			"user_id", userID,
			"error", err,
		)

		ctx.Error(
			appErrors.NewValidationError(
				"banner image is required",
			),
		)
		return
	}

	if bannerHeader.Size > maxEventBannerSize {
		h.logger.Warn(
			"event_banner_validation_failed",
			"user_id", userID,
			"file_size", bannerHeader.Size,
			"error", "file exceeds maximum size of 5 MB",
		)

		ctx.Error(
			appErrors.NewValidationError(
				"banner image must not exceed 5 MB",
			),
		)
		return
	}

	bannerFile, err := bannerHeader.Open()
	if err != nil {
		h.logger.Error(
			"event_banner_open_failed",
			"user_id", userID,
			"error", err,
		)

		ctx.Error(err)
		return
	}
	defer bannerFile.Close()

	contentType, err := detectBannerContentType(bannerFile)
	if err != nil {
		h.logger.Warn(
			"event_banner_validation_failed",
			"user_id", userID,
			"error", err,
		)

		ctx.Error(
			appErrors.NewValidationError(
				"invalid banner image",
			),
		)
		return
	}

	if contentType != "image/jpeg" &&
		contentType != "image/png" &&
		contentType != "image/webp" {
		h.logger.Warn(
			"event_banner_validation_failed",
			"user_id", userID,
			"content_type", contentType,
			"error", "unsupported content type",
		)

		ctx.Error(
			appErrors.NewValidationError(
				"only JPEG, PNG, and WebP images are allowed",
			),
		)
		return
	}

	eventDate, err := parseDate(req.EventDate)
	if err != nil {
		h.logger.Warn(
			"event_create_invalid_event_date",
			"user_id", userID,
			"event_date", req.EventDate,
			"error", err,
		)

		ctx.Error(
			appErrors.NewValidationError(
				"invalid event date",
			),
		)
		return
	}

	salesStartDate, err := parseOptionalDate(req.SalesStartDate)
	if err != nil {
		h.logger.Warn(
			"event_create_invalid_sales_start_date",
			"user_id", userID,
			"sales_start_date", req.SalesStartDate,
			"error", err,
		)

		ctx.Error(
			appErrors.NewValidationError(
				"invalid sales start date",
			),
		)
		return
	}

	salesEndDate, err := parseOptionalDate(req.SalesEndDate)
	if err != nil {
		h.logger.Warn(
			"event_create_invalid_sales_end_date",
			"user_id", userID,
			"sales_end_date", req.SalesEndDate,
			"error", err,
		)

		ctx.Error(
			appErrors.NewValidationError(
				"invalid sales end date",
			),
		)
		return
	}

	var startTime time.Time
	var endTime time.Time

	if !req.IsAllDay {
		startTime, err = parseTime(req.StartTime)
		if err != nil {
			h.logger.Warn(
				"event_create_invalid_start_time",
				"user_id", userID,
				"start_time", req.StartTime,
				"error", err,
			)

			ctx.Error(
				appErrors.NewValidationError(
					"invalid start time",
				),
			)
			return
		}

		endTime, err = parseTime(req.EndTime)
		if err != nil {
			h.logger.Warn(
				"event_create_invalid_end_time",
				"user_id", userID,
				"end_time", req.EndTime,
				"error", err,
			)

			ctx.Error(
				appErrors.NewValidationError(
					"invalid end time",
				),
			)
			return
		}
	}

	ticketTypes := make([]eventUsecase.TicketTypeInput, 0, len(req.TicketTypes))

	for _, ticketType := range req.TicketTypes {
		ticketTypes = append(ticketTypes, eventUsecase.TicketTypeInput{
			ID:          ticketType.ID,
			Name:        ticketType.Name,
			Price:       decimal.NewFromFloat(ticketType.Price).Round(2),
			Capacity:    ticketType.Capacity,
			Description: ticketType.Description,
		})
	}

	seatColumns := make([]eventUsecase.SeatColumnInput, 0, len(req.SeatLayout.Columns))
	for _, col := range req.SeatLayout.Columns {
		seatColumns = append(seatColumns, eventUsecase.SeatColumnInput{
			ID:         col.ID,
			Label:      col.Label,
			OrderIndex: col.OrderIndex,
		})
	}

	seatSections := make([]eventUsecase.SeatSectionInput, 0, len(req.SeatLayout.Sections))

	for _, section := range req.SeatLayout.Sections {
		rows := make([]eventUsecase.SeatRowInput, 0, len(section.Rows))

		for _, row := range section.Rows {
			seatItems := make([]eventUsecase.SeatItemInput, 0, len(row.SeatsList))
			for _, seat := range row.SeatsList {
				seatItems = append(seatItems, eventUsecase.SeatItemInput{
					ID:         seat.ID,
					ColumnID:   seat.ColumnID,
					GridCol:    seat.GridCol,
					SeatNumber: seat.SeatNumber,
					Status:     seat.Status,
				})
			}

			rows = append(rows, eventUsecase.SeatRowInput{
				RowName:   row.RowName,
				Seats:     row.Seats,
				SeatItems: seatItems,
			})
		}

		seatSections = append(seatSections, eventUsecase.SeatSectionInput{
			Name:  section.Name,
			Price: decimal.NewFromFloat(section.Price).Round(2),
			Rows:  rows,
		})
	}

	input := eventUsecase.CreateEventInput{
		UserID:      userID,
		CategoryID:  req.CategoryID,
		TicketTypes: ticketTypes,

		SeatLayout: eventUsecase.CreateSeatLayoutInput{
			LayoutName: req.SeatLayout.LayoutName,
			Columns:    seatColumns,
			Sections:   seatSections,
		},

		EventType: req.EventType,
		OnlineURL: req.OnlineURL,

		Title:          req.Title,
		Description:    req.Description,
		BannerURL:      req.BannerURL,
		Language:       req.Language,
		AgeRestriction: req.AgeRestriction,

		EventDate: eventDate,
		StartTime: startTime,
		EndTime:   endTime,

		SeatLayoutType:      req.SeatLayoutType,
		BookingLimitPerUser: req.BookingLimitPerUser,

		CancellationAllowed:       req.CancellationAllowed,
		CancellationDeadlineHours: req.CancellationDeadlineHours,

		Venue: eventUsecase.VenueInput{
			GooglePlaceID: req.Venue.GooglePlaceID,
			Name:          req.Venue.Name,
			Address:       req.Venue.Address,
			City:          req.Venue.City,
			State:         req.Venue.State,
			Country:       req.Venue.Country,
			PostalCode:    req.Venue.PostalCode,
			Latitude:      req.Venue.Latitude,
			Longitude:     req.Venue.Longitude,
		},

		Contact: eventUsecase.EventContactInput{
			Name:  req.Contact.Name,
			Phone: req.Contact.Phone,
			Email: req.Contact.Email,
		},

		Visibility:          req.Visibility,
		Highlights:          req.Highlights,
		Rules:               req.Rules,
		AttendeeInformation: req.AttendeeInformation,

		IsAllDay: req.IsAllDay,

		SalesStartDate:   salesStartDate,
		SalesEndDate:     salesEndDate,
		RefundPolicy:     req.RefundPolicy,
		RefundPercentage: req.RefundPercentage,

		BannerReader:      bannerFile,
		BannerContentType: contentType,
		BannerSize:        bannerHeader.Size,
	}

	output, err := h.eventUsecase.CreateEvent(ctx.Request.Context(), input)
	if err != nil {
		h.logger.Warn(
			"event_create_request_failed",
			"user_id", userID,
			"event_type", req.EventType,
			"error", err,
		)

		switch {
		case errors.Is(
			err,
			eventUsecase.ErrInvalidEventInput,
		):
			ctx.Error(
				appErrors.NewValidationError(
					"invalid event data",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrInvalidBanner,
		):
			ctx.Error(
				appErrors.NewValidationError(
					"invalid event banner",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrInvalidEventSchedule,
		):
			ctx.Error(
				appErrors.NewValidationError(
					"invalid event schedule",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrInvalidEventSettings,
		):
			ctx.Error(
				appErrors.NewValidationError(
					"invalid event settings",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrInvalidSeatLayout,
		), errors.Is(
			err,
			eventUsecase.ErrInvalidSeatSection,
		), errors.Is(
			err,
			eventUsecase.ErrInvalidSeatRow,
		):
			ctx.Error(
				appErrors.NewValidationError(
					err.Error(),
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrInvalidCancellation,
		):
			ctx.Error(
				appErrors.NewValidationError(
					"invalid cancellation settings",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrUnauthorizedOrganizer,
		):
			ctx.Error(
				appErrors.NewForbiddenError(
					"only active organizers can create events",
				),
			)

		case errors.Is(
			err,
			domain.ErrCategoryNotFound,
		):
			ctx.Error(
				appErrors.NewNotFoundError(
					"category not found",
				),
			)

		default:
			ctx.Error(err)
		}

		return
	}

	h.logger.Info(
		"event_create_request_completed",
		"user_id", userID,
		"event_id", output.Event.ID,
		"event_type", output.Event.EventType,
		"status", output.Event.Status,
	)

	ctx.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data": gin.H{
			"event":        output.Event,
			"schedule":     output.Schedule,
			"setting":      output.Setting,
			"cancellation": output.Cancellation,
			"contact":      output.Contact,
			"ticket_types": output.TicketTypes,
			"seat_layout":  output.SeatLayout,
		},
	})
}

func (h *EventHandler) UpdateEvent(c *gin.Context) {
	userID, err := getAuthenticatedUserID(c)
	if err != nil {
		c.Error(err)
		return
	}

	rawEventID := c.Param("eventId")
	if rawEventID == "" {
		rawEventID = c.Param("id")
	}

	eventID, err := uuid.Parse(rawEventID)
	if err != nil {
		h.logger.Warn(
			"event_update_invalid_event_id",
			"event_id", rawEventID,
			"user_id", userID,
			"error", err,
		)

		c.Error(
			appErrors.NewValidationError(
				"invalid event id",
			),
		)
		return
	}

	var req UpdateEventRequest
	var bannerReader io.Reader
	var bannerContentType string
	var bannerSize int64

	isMultipart := strings.HasPrefix(c.ContentType(), "multipart/form-data") ||
		strings.HasPrefix(c.Request.Header.Get("Content-Type"), "multipart/form-data")

	if isMultipart {
		eventJSON := c.PostForm("event")
		if eventJSON == "" {
			h.logger.Warn(
				"event_update_missing_event_json",
				"event_id", eventID,
				"user_id", userID,
			)
			c.Error(
				appErrors.NewValidationError(
					"invalid event data",
				),
			)
			return
		}

		if err := json.Unmarshal([]byte(eventJSON), &req); err != nil {
			h.logger.Warn(
				"event_update_invalid_event_json",
				"event_id", eventID,
				"user_id", userID,
				"error", err,
			)
			c.Error(
				appErrors.NewValidationError(
					"invalid event data",
				),
			)
			return
		}

		bannerHeader, err := c.FormFile("banner")
		if err == nil && bannerHeader != nil {
			if bannerHeader.Size > maxEventBannerSize {
				h.logger.Warn(
					"event_banner_validation_failed",
					"user_id", userID,
					"event_id", eventID,
					"file_size", bannerHeader.Size,
					"error", "file exceeds maximum size of 5 MB",
				)
				c.Error(
					appErrors.NewValidationError(
						"banner image must not exceed 5 MB",
					),
				)
				return
			}

			bannerFile, err := bannerHeader.Open()
			if err != nil {
				h.logger.Error(
					"event_banner_open_failed",
					"user_id", userID,
					"event_id", eventID,
					"error", err,
				)
				c.Error(err)
				return
			}
			defer bannerFile.Close()

			contentType, err := detectBannerContentType(bannerFile)
			if err != nil {
				h.logger.Warn(
					"event_banner_validation_failed",
					"user_id", userID,
					"event_id", eventID,
					"error", err,
				)
				c.Error(
					appErrors.NewValidationError(
						"invalid banner image",
					),
				)
				return
			}

			if contentType != "image/jpeg" &&
				contentType != "image/png" &&
				contentType != "image/webp" {
				h.logger.Warn(
					"event_banner_validation_failed",
					"user_id", userID,
					"event_id", eventID,
					"content_type", contentType,
					"error", "unsupported content type",
				)
				c.Error(
					appErrors.NewValidationError(
						"only JPEG, PNG, and WebP images are allowed",
					),
				)
				return
			}

			bannerReader = bannerFile
			bannerContentType = contentType
			bannerSize = bannerHeader.Size
		}
	} else {
		if err := c.ShouldBindJSON(&req); err != nil {
			h.logger.Warn(
				"event_update_invalid_request",
				"event_id", eventID,
				"user_id", userID,
				"error", err,
			)

			c.Error(
				appErrors.NewValidationError(
					"invalid event data",
				),
			)
			return
		}
	}

	eventDate, err := parseDate(req.EventDate)
	if err != nil {
		h.logger.Warn(
			"event_update_invalid_event_date",
			"user_id", userID,
			"event_date", req.EventDate,
			"error", err,
		)

		c.Error(
			appErrors.NewValidationError(
				"invalid event date",
			),
		)
		return
	}

	salesStartDate, err := parseOptionalDate(req.SalesStartDate)
	if err != nil {
		h.logger.Warn(
			"event_update_invalid_sales_start_date",
			"user_id", userID,
			"sales_start_date", req.SalesStartDate,
			"error", err,
		)

		c.Error(
			appErrors.NewValidationError(
				"invalid sales start date",
			),
		)
		return
	}

	salesEndDate, err := parseOptionalDate(req.SalesEndDate)
	if err != nil {
		h.logger.Warn(
			"event_update_invalid_sales_end_date",
			"user_id", userID,
			"sales_end_date", req.SalesEndDate,
			"error", err,
		)

		c.Error(
			appErrors.NewValidationError(
				"invalid sales end date",
			),
		)
		return
	}

	var startTime time.Time
	var endTime time.Time

	if !req.IsAllDay {
		startTime, err = parseTime(req.StartTime)
		if err != nil {
			h.logger.Warn(
				"event_update_invalid_start_time",
				"user_id", userID,
				"start_time", req.StartTime,
				"error", err,
			)

			c.Error(
				appErrors.NewValidationError(
					"invalid start time",
				),
			)
			return
		}

		endTime, err = parseTime(req.EndTime)
		if err != nil {
			h.logger.Warn(
				"event_update_invalid_end_time",
				"user_id", userID,
				"end_time", req.EndTime,
				"error", err,
			)

			c.Error(
				appErrors.NewValidationError(
					"invalid end time",
				),
			)
			return
		}
	}

	output, err := h.eventUsecase.UpdateEvent(
		c.Request.Context(),
		eventUsecase.UpdateEventInput{
			UserID:     userID,
			EventID:    eventID,
			CategoryID: req.CategoryID,
			VenueID:    req.VenueID,
			Venue: eventUsecase.VenueInput{
				GooglePlaceID: req.Venue.GooglePlaceID,
				Name:          req.Venue.Name,
				Address:       req.Venue.Address,
				City:          req.Venue.City,
				State:         req.Venue.State,
				Country:       req.Venue.Country,
				PostalCode:    req.Venue.PostalCode,
				Latitude:      req.Venue.Latitude,
				Longitude:     req.Venue.Longitude,
			},
			EventType:           req.EventType,
			OnlineURL:           req.OnlineURL,
			Title:               req.Title,
			Description:         req.Description,
			Language:            req.Language,
			AgeRestriction:      req.AgeRestriction,
			Visibility:          req.Visibility,
			Highlights:          req.Highlights,
			Rules:               req.Rules,
			AttendeeInformation: req.AttendeeInformation,

			EventDate: eventDate,
			StartTime: startTime,
			EndTime:   endTime,
			IsAllDay:  req.IsAllDay,

			SeatLayoutType:      req.SeatLayoutType,
			BookingLimitPerUser: req.BookingLimitPerUser,
			SalesStartDate:      salesStartDate,
			SalesEndDate:        salesEndDate,

			CancellationAllowed:       req.CancellationAllowed,
			CancellationDeadlineHours: req.CancellationDeadlineHours,
			RefundPolicy:              req.RefundPolicy,
			RefundPercentage:          req.RefundPercentage,

			Contact: eventUsecase.EventContactInput{
				Name:  req.Contact.Name,
				Phone: req.Contact.Phone,
				Email: req.Contact.Email,
			},

			TicketTypes: func() []eventUsecase.TicketTypeInput {
				ticketTypes := make([]eventUsecase.TicketTypeInput, 0, len(req.TicketTypes))

				for _, ticketType := range req.TicketTypes {
					ticketTypes = append(ticketTypes, eventUsecase.TicketTypeInput{
						ID:          ticketType.ID,
						Name:        ticketType.Name,
						Price:       decimal.NewFromFloat(ticketType.Price).Round(2),
						Capacity:    ticketType.Capacity,
						Description: ticketType.Description,
					})
				}

				return ticketTypes
			}(),

			BannerReader:      bannerReader,
			BannerContentType: bannerContentType,
			BannerSize:        bannerSize,
		},
	)
	if err != nil {
		h.logger.Warn(
			"event_update_request_failed",
			"event_id", eventID,
			"user_id", userID,
			"error", err,
		)

		switch {
		case errors.Is(
			err,
			eventUsecase.ErrInvalidEventInput,
		):
			c.Error(
				appErrors.NewValidationError(
					"invalid event data",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrInvalidEventSchedule,
		):
			c.Error(
				appErrors.NewValidationError(
					"invalid event schedule",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrInvalidEventSettings,
		):
			c.Error(
				appErrors.NewValidationError(
					"invalid event settings",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrInvalidCancellation,
		):
			c.Error(
				appErrors.NewValidationError(
					"invalid cancellation settings",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrUnauthorizedOrganizer,
		):
			c.Error(
				appErrors.NewForbiddenError(
					"you are not authorized to update this event",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrEventNotEditable,
		):
			c.Error(
				appErrors.NewValidationError(
					"event is not editable",
				),
			)

		case errors.Is(
			err,
			eventUsecase.ErrTicketingModeImmutable,
		):
			c.Error(
				appErrors.NewValidationError(
					"ticketing mode cannot be changed after event creation",
				),
			)

		case errors.Is(
			err,
			domain.ErrEventNotFound,
		):
			c.Error(
				appErrors.NewNotFoundError(
					"event not found",
				),
			)

		case errors.Is(
			err,
			domain.ErrCategoryNotFound,
		):
			c.Error(
				appErrors.NewNotFoundError(
					"category not found",
				),
			)

		case errors.Is(
			err,
			domain.ErrVenueNotFound,
		):
			c.Error(
				appErrors.NewNotFoundError(
					"venue not found",
				),
			)

		case errors.Is(
			err,
			domain.ErrTicketTypeNotFound,
		):
			c.Error(
				appErrors.NewNotFoundError(
					"ticket type not found",
				),
			)

		default:
			c.Error(err)
		}

		return
	}

	h.logger.Info(
		"event_update_request_completed",
		"event_id", output.Event.ID,
		"user_id", userID,
		"status", output.Event.Status,
	)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"event":        output.Event,
			"schedule":     output.Schedule,
			"setting":      output.Setting,
			"cancellation": output.Cancellation,
			"contact":      output.Contact,
			"ticket_types": output.TicketTypes,
		},
	})
}

func (h *EventHandler) GetMyEvents(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "unauthorized",
		})
		return
	}

	parsedUserID, ok := userID.(uuid.UUID)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "unauthorized",
		})
		return
	}

	page := 1
	limit := 10

	if value := c.Query("page"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid page",
			})
			return
		}

		page = parsed
	}

	if value := c.Query("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid limit",
			})
			return
		}

		limit = parsed
	}

	status := strings.TrimSpace(c.Query("status"))
	search := strings.TrimSpace(c.Query("search"))

	output, err := h.eventUsecase.GetMyEvents(
		c.Request.Context(),
		parsedUserID,
		page,
		limit,
		status,
		search,
	)

	if err != nil {
		switch {
		case errors.Is(err, eventUsecase.ErrUnauthorizedOrganizer):
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "organizer access required",
			})

		default:
			h.logger.Error(
				"event_list_handler_failed",
				"user_id", parsedUserID,
				"error", err,
			)

			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "failed to fetch events",
			})
		}

		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"events": output.Events,
			"page":   output.Page,
			"limit":  output.Limit,
			"total":  output.Total,
		},
	})
}

func (h *EventHandler) GetEventDetails(c *gin.Context) {
	userID, err := getAuthenticatedUserID(c)
	if err != nil {
		c.Error(err)
		return
	}

	rawEventID := c.Param("eventId")
	if rawEventID == "" {
		rawEventID = c.Param("id")
	}

	eventID, err := uuid.Parse(rawEventID)
	if err != nil {
		h.logger.Warn(
			"event_details_invalid_id",
			"user_id", userID,
			"event_id", rawEventID,
		)

		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid event id",
		})
		return
	}

	output, err := h.eventUsecase.GetEventDetails(
		c.Request.Context(),
		userID,
		eventID,
	)

	if err != nil {
		switch {
		case errors.Is(err, eventUsecase.ErrUnauthorizedOrganizer):
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "you are not authorized to access this event",
			})

		case errors.Is(err, domain.ErrEventNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event not found",
			})

		case errors.Is(err, domain.ErrCategoryNotFound),
			errors.Is(err, domain.ErrVenueNotFound),
			errors.Is(err, domain.ErrSeatLayoutNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event related data not found",
			})

		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "failed to fetch event details",
			})
		}

		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    output,
	})
}

func (h *EventHandler) DeleteEvent(c *gin.Context) {
	userID, err := getAuthenticatedUserID(c)
	if err != nil {
		c.Error(err)
		return
	}

	rawEventID := c.Param("eventId")
	if rawEventID == "" {
		rawEventID = c.Param("id")
	}

	eventID, err := uuid.Parse(rawEventID)
	if err != nil {
		h.logger.Warn(
			"event_delete_invalid_id",
			"user_id", userID,
			"event_id", rawEventID,
		)

		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid event id",
		})
		return
	}

	err = h.eventUsecase.DeleteEvent(
		c.Request.Context(),
		userID,
		eventID,
	)

	if err != nil {
		switch {
		case errors.Is(err, eventUsecase.ErrUnauthorizedOrganizer):
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "you are not authorized to delete this event",
			})

		case errors.Is(err, domain.ErrEventNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event not found",
			})

		case errors.Is(err, eventUsecase.ErrEventNotDeletable):
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "only draft events can be deleted",
			})

		default:
			h.logger.Error(
				"event_delete_handler_failed",
				"user_id", userID,
				"event_id", eventID,
				"error", err,
			)

			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "failed to delete event",
			})
		}

		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Event deleted successfully",
	})
}

type CancelEventRequest struct {
	Reason string `json:"reason"`
}

func (h *EventHandler) CancelEvent(c *gin.Context) {
	userID, err := getAuthenticatedUserID(c)
	if err != nil {
		c.Error(err)
		return
	}

	rawEventID := c.Param("eventId")
	if rawEventID == "" {
		rawEventID = c.Param("id")
	}

	eventID, err := uuid.Parse(rawEventID)
	if err != nil {
		h.logger.Warn(
			"event_cancel_invalid_id",
			"user_id", userID,
			"event_id", rawEventID,
		)

		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid event id",
		})
		return
	}

	var req CancelEventRequest
	if c.Request.Body != nil && c.Request.ContentLength > 0 {
		_ = c.ShouldBindJSON(&req)
	}

	summary, err := h.eventUsecase.CancelEvent(
		c.Request.Context(),
		userID,
		eventID,
		req.Reason,
	)

	if err != nil {
		switch {
		case errors.Is(err, eventUsecase.ErrUnauthorizedOrganizer):
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "you are not authorized to cancel this event",
			})

		case errors.Is(err, domain.ErrEventNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event not found",
			})

		case errors.Is(err, domain.ErrCancellationReasonRequired):
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "cancellation reason is required",
			})

		case errors.Is(err, domain.ErrCancellationReasonTooLong):
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": err.Error(),
			})

		case errors.Is(err, domain.ErrEventAlreadyCancelled):
			c.JSON(http.StatusConflict, gin.H{
				"success": false,
				"message": "event is already cancelled",
			})

		case errors.Is(err, domain.ErrEventCannotBeCancelledWithCompletedSettlement),
			errors.Is(err, domain.ErrEventCannotBeCancelledWithActiveSettlement):
			c.JSON(http.StatusConflict, gin.H{
				"success": false,
				"message": err.Error(),
			})

		case errors.Is(err, domain.ErrEventCannotBeCancelled):
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": err.Error(),
			})

		default:
			h.logger.Error(
				"event_cancel_handler_failed",
				"user_id", userID,
				"event_id", eventID,
				"error", err,
			)

			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "failed to cancel event",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "event cancelled successfully",
		"data":    summary,
	})
}

func (h *EventHandler) GetEventCancellationStatus(c *gin.Context) {
	userID, err := getAuthenticatedUserID(c)
	if err != nil {
		c.Error(err)
		return
	}

	rawEventID := c.Param("eventId")
	if rawEventID == "" {
		rawEventID = c.Param("id")
	}

	eventID, err := uuid.Parse(rawEventID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid event id",
		})
		return
	}

	summary, err := h.eventUsecase.GetCancellationStatus(
		c.Request.Context(),
		userID,
		eventID,
	)

	if err != nil {
		switch {
		case errors.Is(err, eventUsecase.ErrUnauthorizedOrganizer):
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "you are not authorized to view cancellation for this event",
			})

		case errors.Is(err, domain.ErrEventNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event not found",
			})

		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "failed to retrieve event cancellation status",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    summary,
	})
}

func (h *EventHandler) GetCancellationPreview(c *gin.Context) {
	userID, err := getAuthenticatedUserID(c)
	if err != nil {
		c.Error(err)
		return
	}

	rawEventID := c.Param("eventId")
	if rawEventID == "" {
		rawEventID = c.Param("id")
	}

	eventID, err := uuid.Parse(rawEventID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid event id",
		})
		return
	}

	preview, err := h.eventUsecase.GetCancellationPreview(
		c.Request.Context(),
		userID,
		eventID,
	)

	if err != nil {
		switch {
		case errors.Is(err, eventUsecase.ErrUnauthorizedOrganizer):
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "you are not authorized to preview cancellation for this event",
			})
		case errors.Is(err, domain.ErrEventNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event not found",
			})
		default:
			h.logger.ErrorContext(c.Request.Context(), "get_cancellation_preview_failed",
				slog.String("event_id", eventID.String()),
				slog.String("user_id", userID.String()),
				slog.Any("error", err),
			)
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "failed to generate cancellation preview",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    preview,
	})
}

func detectBannerContentType(file io.ReadSeeker) (string, error) {
	buffer := make([]byte, 512)

	n, err := file.Read(buffer)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}

	if n == 0 {
		return "", errors.New("empty banner file")
	}

	contentType := http.DetectContentType(buffer[:n])

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	return contentType, nil
}

func parseOptionalDate(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)

	if value == "" {
		return nil, nil
	}

	parsed, err := time.Parse("2006-01-02", value)
	if err == nil {
		return &parsed, nil
	}

	parsed, err = time.Parse(time.RFC3339, value)
	if err == nil {
		return &parsed, nil
	}

	return nil, err
}

func parseDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)

	if value == "" {
		return time.Time{}, errors.New("date is required")
	}

	parsed, err := time.Parse("2006-01-02", value)
	if err == nil {
		return parsed, nil
	}

	parsed, err = time.Parse(time.RFC3339, value)
	if err == nil {
		return parsed, nil
	}

	return time.Time{}, err
}

func parseTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)

	if value == "" {
		return time.Time{}, errors.New("time is required")
	}

	parsed, err := time.Parse("15:04", value)
	if err == nil {
		return parsed, nil
	}

	parsed, err = time.Parse("15:04:05", value)
	if err == nil {
		return parsed, nil
	}

	parsed, err = time.Parse(time.RFC3339, value)
	if err == nil {
		return parsed, nil
	}

	return time.Time{}, err
}

func (h *EventHandler) PublishEvent(c *gin.Context) {

	userID, err := getAuthenticatedUserID(c)
	if err != nil {
		c.Error(err)
		return
	}

	rawEventID := c.Param("eventId")
	if rawEventID == "" {
		rawEventID = c.Param("id")
	}

	eventID, err := uuid.Parse(rawEventID)
	if err != nil {
		h.logger.Warn(
			"event_publish_invalid_event_id",
			"user_id", userID,
			"event_id", rawEventID,
		)

		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid event id",
		})
		return
	}

	err = h.eventUsecase.PublishEvent(
		c.Request.Context(),
		userID,
		eventID,
	)

	if err != nil {
		switch {
		case errors.Is(err, eventUsecase.ErrUnauthorizedOrganizer):
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "you are not authorized to publish this event",
			})

		case errors.Is(err, domain.ErrEventNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event not found",
			})

		case errors.Is(err, eventUsecase.ErrEventNotPublishable):
			message := "event is not ready to be published"
			if detail := strings.TrimPrefix(err.Error(), eventUsecase.ErrEventNotPublishable.Error()+": "); detail != "" && detail != err.Error() {
				message = detail
			}
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": message,
			})

		default:
			h.logger.Error(
				"event_publish_handler_failed",
				"user_id", userID,
				"event_id", eventID,
				"error", err,
			)

			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "failed to publish event",
			})
		}

		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Event published successfully",
	})
}

func (h *EventHandler) ListPublicEvents(c *gin.Context) {
	page := 1
	limit := 12

	if value := c.Query("page"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid page",
			})
			return
		}

		page = parsed
	}

	if value := c.Query("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 100 {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid limit",
			})
			return
		}

		limit = parsed
	}

	city := strings.TrimSpace(c.Query("city"))
	if city == "" {
		city = strings.TrimSpace(c.Query("location"))
	}

	filter := domain.PublicEventFilter{
		Page:    page,
		Limit:   limit,
		Keyword: strings.TrimSpace(c.Query("keyword")),
		City:    city,
		Sort:    strings.TrimSpace(c.Query("sort")),
	}

	if value := strings.TrimSpace(c.Query("category_id")); value != "" {
		categoryID, err := uuid.Parse(value)
		if err != nil {
			h.logger.Warn(
				"public_event_invalid_category_id",
				"category_id", value,
			)

			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid category id",
			})
			return
		}

		filter.CategoryID = &categoryID
	}

	if value := strings.TrimSpace(c.Query("min_price")); value != "" {
		minPrice, err := strconv.ParseFloat(value, 64)
		if err != nil || minPrice < 0 {
			h.logger.Warn(
				"public_event_invalid_min_price",
				"min_price", value,
			)

			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid min_price",
			})
			return
		}

		filter.MinPrice = &minPrice
	}

	if value := strings.TrimSpace(c.Query("max_price")); value != "" {
		maxPrice, err := strconv.ParseFloat(value, 64)
		if err != nil || maxPrice < 0 {
			h.logger.Warn(
				"public_event_invalid_max_price",
				"max_price", value,
			)

			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid max_price",
			})
			return
		}

		filter.MaxPrice = &maxPrice
	}

	if filter.MinPrice != nil && filter.MaxPrice != nil && *filter.MinPrice > *filter.MaxPrice {
		h.logger.Warn(
			"public_event_min_price_exceeds_max_price",
			"min_price", *filter.MinPrice,
			"max_price", *filter.MaxPrice,
		)

		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "min_price cannot be greater than max_price",
		})
		return
	}

	if value := strings.TrimSpace(c.Query("start_date")); value != "" {
		startDate, err := time.Parse("2006-01-02", value)
		if err != nil {
			h.logger.Warn(
				"public_event_invalid_start_date",
				"start_date", value,
			)

			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid start_date",
			})
			return
		}

		filter.StartDate = &startDate
	}

	if value := strings.TrimSpace(c.Query("end_date")); value != "" {
		endDate, err := time.Parse("2006-01-02", value)
		if err != nil {
			h.logger.Warn(
				"public_event_invalid_end_date",
				"end_date", value,
			)

			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid end_date",
			})
			return
		}

		filter.EndDate = &endDate
	}

	if filter.StartDate != nil && filter.EndDate != nil && filter.StartDate.After(*filter.EndDate) {
		h.logger.Warn(
			"public_event_start_date_after_end_date",
			"start_date", filter.StartDate,
			"end_date", filter.EndDate,
		)

		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "start_date cannot be after end_date",
		})
		return
	}

	if value := strings.TrimSpace(c.Query("date")); value != "" {
		eventDate, err := time.Parse("2006-01-02", value)
		if err != nil {
			h.logger.Warn(
				"public_event_invalid_date",
				"date", value,
			)

			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "invalid date",
			})
			return
		}

		filter.EventDate = &eventDate
		if filter.StartDate == nil && filter.EndDate == nil {
			filter.StartDate = &eventDate
			filter.EndDate = &eventDate
		}
	}

	output, err := h.eventUsecase.DiscoverEvents(
		c.Request.Context(),
		filter,
	)

	if err != nil {
		h.logger.Error(
			"public_event_handler_failed",
			"page", page,
			"limit", limit,
			"error", err,
		)

		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to fetch events",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"events": output.Events,
			"page":   output.Page,
			"limit":  output.Limit,
			"total":  output.Total,
		},
	})
}

func (h *EventHandler) GetPublicEventDetails(c *gin.Context) {
	rawID := c.Param("eventId")
	if rawID == "" {
		rawID = c.Param("id")
	}

	eventID, err := uuid.Parse(rawID)
	if err != nil {
		h.logger.Warn(
			"public_event_details_invalid_id",
			"event_id", rawID,
		)

		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid event id",
		})
		return
	}

	output, err := h.eventUsecase.GetPublicEventDetails(
		c.Request.Context(),
		eventID,
	)

	if err != nil {
		switch {
		case errors.Is(err, domain.ErrEventNotFound),
			errors.Is(err, domain.ErrEventNotPublic):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event not found",
			})

		case errors.Is(err, domain.ErrCategoryNotFound),
			errors.Is(err, domain.ErrVenueNotFound):
			c.JSON(http.StatusNotFound, gin.H{
				"success": false,
				"message": "event not found",
			})

		default:
			h.logger.Error(
				"public_event_details_handler_failed",
				"event_id", eventID,
				"error", err,
			)

			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "failed to fetch event details",
			})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    output,
	})
}
