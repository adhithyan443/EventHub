package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	ErrTicketNotFound   = errors.New("ticket not found")
	ErrTicketCodeExists = errors.New("ticket code already exists")
	ErrTicketNotValid   = errors.New("ticket is not valid")
)

const (
	TicketStatusValid     = "VALID"
	TicketStatusUsed      = "USED"
	TicketStatusCancelled = "CANCELLED"
	TicketStatusRefunded  = "REFUNDED"
)

type Ticket struct {
	ID              uuid.UUID
	TicketCode      string
	BookingID       uuid.UUID
	BookingItemID   uuid.UUID
	UserID          uuid.UUID
	EventID         uuid.UUID
	TicketTypeID    *uuid.UUID
	AdmissionNumber int
	SeatID          *uuid.UUID
	Price           decimal.Decimal
	Status          string
	IssuedAt        time.Time
	UsedAt          *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time

	Seat *SeatDetail `json:"seat,omitempty"`
}

type TicketRepository interface {
	Create(ctx context.Context, ticket *Ticket) error

	CreateMany(ctx context.Context, tickets []Ticket) error

	FindByID(ctx context.Context, id uuid.UUID) (*Ticket, error)

	FindByCode(ctx context.Context, code string) (*Ticket, error)

	FindByBookingID(
		ctx context.Context,
		bookingID uuid.UUID,
	) ([]Ticket, error)

	FindByUserID(
		ctx context.Context,
		userID uuid.UUID,
	) ([]Ticket, error)

	FindByEventID(
		ctx context.Context,
		eventID uuid.UUID,
	) ([]Ticket, error)

	UpdateStatus(
		ctx context.Context,
		id uuid.UUID,
		status string,
	) error

	UpdateStatusForTicketIDs(
		ctx context.Context,
		ticketIDs []uuid.UUID,
		status string,
	) error

	UpdateStatusByBookingID(
		ctx context.Context,
		bookingID uuid.UUID,
		status string,
	) error

	CountByEventID(
		ctx context.Context,
		eventID uuid.UUID,
	) (int64, error)

	MarkAsUsedIfValid(
		ctx context.Context,
		ticketID uuid.UUID,
		eventID uuid.UUID,
		usedAt time.Time,
	) (bool, error)

	FindOrganizerAttendees(
		ctx context.Context,
		filter OrganizerAttendeeFilter,
	) (*OrganizerAttendeeListResult, error)

	StreamOrganizerAttendees(
		ctx context.Context,
		filter OrganizerAttendeeFilter,
		fn func(OrganizerAttendeeListItem) error,
	) error

	GetOrganizerAttendeeStats(
		ctx context.Context,
		filter OrganizerAttendeeFilter,
	) (*OrganizerAttendeeStats, error)

	FindAdminAttendees(
		ctx context.Context,
		filter AdminAttendeeFilter,
	) (*AdminAttendeeListResult, error)

	GetAdminAttendeeStats(
		ctx context.Context,
		filter AdminAttendeeFilter,
	) (*AdminAttendeeStats, error)
}
