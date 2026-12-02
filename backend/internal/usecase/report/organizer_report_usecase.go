package report

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appLogger "github.com/adhithyan443/EventHub/backend/internal/logger"
	"github.com/google/uuid"
)

var (
	ErrNilOrganizerRepository = errors.New("organizer repository cannot be nil")
	ErrNilEventRepository     = errors.New("event repository cannot be nil")
	ErrNilBookingRepository   = errors.New("booking repository cannot be nil")
	ErrNilTicketRepository    = errors.New("ticket repository cannot be nil")
)

type organizerReportUsecase struct {
	reportRepo     domain.ReportRepository
	organizerRepo  domain.OrganizerRepository
	eventRepo      domain.EventRepository
	bookingRepo    domain.BookingRepository
	ticketRepo     domain.TicketRepository
	balanceUsecase domain.OrganizerBalanceUsecase
	logger         *slog.Logger
}

// NewOrganizerReportUsecase constructs a tenant-isolated OrganizerReportUsecase.
func NewOrganizerReportUsecase(
	reportRepo domain.ReportRepository,
	organizerRepo domain.OrganizerRepository,
	eventRepo domain.EventRepository,
	bookingRepo domain.BookingRepository,
	ticketRepo domain.TicketRepository,
	balanceUsecase domain.OrganizerBalanceUsecase,
	logger *slog.Logger,
) (domain.OrganizerReportUsecase, error) {
	if reportRepo == nil {
		return nil, ErrNilReportRepository
	}
	if organizerRepo == nil {
		return nil, ErrNilOrganizerRepository
	}
	if eventRepo == nil {
		return nil, ErrNilEventRepository
	}
	if bookingRepo == nil {
		return nil, ErrNilBookingRepository
	}
	if ticketRepo == nil {
		return nil, ErrNilTicketRepository
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &organizerReportUsecase{
		reportRepo:     reportRepo,
		organizerRepo:  organizerRepo,
		eventRepo:      eventRepo,
		bookingRepo:    bookingRepo,
		ticketRepo:     ticketRepo,
		balanceUsecase: balanceUsecase,
		logger:         appLogger.WithContextRequestID(logger),
	}, nil
}

func (u *organizerReportUsecase) resolveOrganizerAndScope(
	ctx context.Context,
	userID uuid.UUID,
	filter *domain.ReportFilter,
) (*domain.Organizer, error) {
	if userID == uuid.Nil {
		return nil, domain.ErrUnauthorizedReportAccess
	}

	organizer, err := u.organizerRepo.FindByUserID(userID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerNotFound) {
			u.logger.WarnContext(ctx, "organizer report denied: organizer profile not found",
				slog.String("user_id", userID.String()),
			)
			return nil, domain.ErrUnauthorizedReportAccess
		}
		return nil, err
	}

	status := strings.ToUpper(strings.TrimSpace(organizer.Status))
	if status != "APPROVED" && status != "ACTIVE" {
		u.logger.WarnContext(ctx, "organizer report denied: organizer not approved/active",
			slog.String("user_id", userID.String()),
			slog.String("organizer_id", organizer.ID.String()),
			slog.String("status", organizer.Status),
		)
		return nil, domain.ErrUnauthorizedReportAccess
	}

	// Never trust caller-supplied OrganizerID on organizer-scoped endpoints.
	orgID := organizer.ID
	filter.OrganizerID = &orgID

	if filter.EventID != nil {
		if *filter.EventID == uuid.Nil {
			return nil, domain.ErrInvalidReportFilter
		}
		event, err := u.eventRepo.FindByID(*filter.EventID)
		if err != nil {
			if errors.Is(err, domain.ErrEventNotFound) {
				return nil, domain.ErrEventNotFound
			}
			return nil, err
		}
		if event.OrganizerID != organizer.ID {
			u.logger.WarnContext(ctx, "security: organizer attempted report access for foreign event",
				slog.String("organizer_id", organizer.ID.String()),
				slog.String("requested_event_id", filter.EventID.String()),
				slog.String("actual_event_owner_id", event.OrganizerID.String()),
			)
			return nil, domain.ErrUnauthorizedReportAccess
		}
	}

	return organizer, nil
}

func (u *organizerReportUsecase) GetRevenueReport(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
) (*domain.OrganizerRevenueReportResult, error) {
	if err := sanitizeCommonReportFilter(&filter); err != nil {
		return nil, err
	}
	status, err := validatePaymentStatus(filter.PaymentStatus, false)
	if err != nil {
		return nil, err
	}
	filter.PaymentStatus = status

	organizer, err := u.resolveOrganizerAndScope(ctx, userID, &filter)
	if err != nil {
		return nil, err
	}

	u.logger.InfoContext(ctx, "organizer_revenue_report_requested",
		slog.String("organizer_id", organizer.ID.String()),
		slog.Int("page", filter.Page),
		slog.Int("limit", filter.Limit),
		slog.String("payment_status", filter.PaymentStatus),
		slog.Bool("has_event_filter", filter.EventID != nil),
	)

	res, err := u.reportRepo.GetOrganizerRevenueReport(ctx, organizer.ID, filter)
	if err != nil {
		return nil, err
	}

	// Enrich with authoritative live organizer settlement balances when unfiltered across time/event.
	if u.balanceUsecase != nil &&
		filter.EventID == nil &&
		filter.StartDate == nil &&
		filter.EndDate == nil &&
		(filter.PaymentStatus == "" || filter.PaymentStatus == "ALL") &&
		filter.Search == "" {
		projection, balErr := u.balanceUsecase.GetOrganizerBalanceProjection(ctx, userID)
		if balErr != nil {
			u.logger.WarnContext(ctx, "organizer_revenue_report_balance_enrichment_failed",
				slog.String("organizer_id", organizer.ID.String()),
				slog.Any("error", balErr),
			)
		} else if projection != nil {
			settled := projection.SettledAmount
			pending := projection.InFlightSettlementHold
			available := projection.AvailableBalance
			res.Summary.SettledAmount = &settled
			res.Summary.PendingSettlementAmount = &pending
			res.Summary.AvailableSettlementBalance = &available
		}
	}

	return res, nil
}

func (u *organizerReportUsecase) StreamRevenueReport(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
	fn func(domain.RevenueReportItem) error,
) error {
	if err := sanitizeCommonReportFilter(&filter); err != nil {
		return err
	}
	status, err := validatePaymentStatus(filter.PaymentStatus, false)
	if err != nil {
		return err
	}
	filter.PaymentStatus = status

	organizer, err := u.resolveOrganizerAndScope(ctx, userID, &filter)
	if err != nil {
		return err
	}

	u.logger.InfoContext(ctx, "organizer_revenue_report_export_requested",
		slog.String("organizer_id", organizer.ID.String()),
		slog.String("payment_status", filter.PaymentStatus),
		slog.Bool("has_event_filter", filter.EventID != nil),
	)

	return u.reportRepo.StreamOrganizerRevenueReport(ctx, organizer.ID, filter, fn)
}

func (u *organizerReportUsecase) GetEventPerformanceReport(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
) (*domain.EventPerformanceReportResult, error) {
	if err := sanitizeCommonReportFilter(&filter); err != nil {
		return nil, err
	}
	status, err := validateEventStatus(filter.Status)
	if err != nil {
		return nil, err
	}
	filter.Status = status

	organizer, err := u.resolveOrganizerAndScope(ctx, userID, &filter)
	if err != nil {
		return nil, err
	}

	u.logger.InfoContext(ctx, "organizer_event_performance_report_requested",
		slog.String("organizer_id", organizer.ID.String()),
		slog.Int("page", filter.Page),
		slog.Int("limit", filter.Limit),
		slog.String("status", filter.Status),
	)

	return u.reportRepo.GetEventPerformanceReport(ctx, filter)
}

func (u *organizerReportUsecase) StreamEventPerformanceReport(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
	fn func(domain.EventPerformanceReportItem) error,
) error {
	if err := sanitizeCommonReportFilter(&filter); err != nil {
		return err
	}
	status, err := validateEventStatus(filter.Status)
	if err != nil {
		return err
	}
	filter.Status = status

	organizer, err := u.resolveOrganizerAndScope(ctx, userID, &filter)
	if err != nil {
		return err
	}

	u.logger.InfoContext(ctx, "organizer_event_performance_report_export_requested",
		slog.String("organizer_id", organizer.ID.String()),
		slog.String("status", filter.Status),
	)

	return u.reportRepo.StreamEventPerformanceReport(ctx, filter, fn)
}

func (u *organizerReportUsecase) buildBookingFilter(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
) (domain.OrganizerBookingFilter, error) {
	if err := sanitizeCommonReportFilter(&filter); err != nil {
		return domain.OrganizerBookingFilter{}, err
	}
	bookingStatus, err := validateBookingStatus(filter.BookingStatus)
	if err != nil {
		return domain.OrganizerBookingFilter{}, err
	}
	paymentStatus, err := validatePaymentStatus(filter.PaymentStatus, true)
	if err != nil {
		return domain.OrganizerBookingFilter{}, err
	}
	organizer, err := u.resolveOrganizerAndScope(ctx, userID, &filter)
	if err != nil {
		return domain.OrganizerBookingFilter{}, err
	}

	return domain.OrganizerBookingFilter{
		OrganizerID:   organizer.ID,
		EventID:       filter.EventID,
		BookingStatus: bookingStatus,
		PaymentStatus: paymentStatus,
		Search:        filter.Search,
		From:          filter.StartDate,
		To:            filter.EndDate,
		Page:          filter.Page,
		Limit:         filter.Limit,
	}, nil
}

func (u *organizerReportUsecase) GetBookingReport(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
) (*domain.OrganizerBookingReportResult, error) {
	bookingFilter, err := u.buildBookingFilter(ctx, userID, filter)
	if err != nil {
		return nil, err
	}

	u.logger.InfoContext(ctx, "organizer_booking_report_requested",
		slog.String("organizer_id", bookingFilter.OrganizerID.String()),
		slog.Int("page", bookingFilter.Page),
		slog.Int("limit", bookingFilter.Limit),
		slog.String("booking_status", bookingFilter.BookingStatus),
		slog.String("payment_status", bookingFilter.PaymentStatus),
	)

	stats, err := u.bookingRepo.GetOrganizerBookingStats(ctx, bookingFilter)
	if err != nil {
		return nil, err
	}
	listResult, err := u.bookingRepo.FindOrganizerBookings(ctx, bookingFilter)
	if err != nil {
		return nil, err
	}

	return &domain.OrganizerBookingReportResult{
		Summary:      *stats,
		Bookings:     listResult.Bookings,
		TotalRecords: listResult.TotalRecords,
		Page:         listResult.Page,
		Limit:        listResult.Limit,
		TotalPages:   listResult.TotalPages,
	}, nil
}

func (u *organizerReportUsecase) StreamBookingReport(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
	fn func(domain.OrganizerBookingListItem) error,
) error {
	bookingFilter, err := u.buildBookingFilter(ctx, userID, filter)
	if err != nil {
		return err
	}

	u.logger.InfoContext(ctx, "organizer_booking_report_export_requested",
		slog.String("organizer_id", bookingFilter.OrganizerID.String()),
		slog.String("booking_status", bookingFilter.BookingStatus),
		slog.String("payment_status", bookingFilter.PaymentStatus),
	)

	bookingFilter.Page = 1
	bookingFilter.Limit = maxReportLimit
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		pageResult, err := u.bookingRepo.FindOrganizerBookings(ctx, bookingFilter)
		if err != nil {
			return err
		}
		for _, item := range pageResult.Bookings {
			if err := fn(item); err != nil {
				return err
			}
		}
		if pageResult.TotalPages == 0 || bookingFilter.Page >= pageResult.TotalPages || len(pageResult.Bookings) == 0 {
			break
		}
		bookingFilter.Page++
	}
	return nil
}

func (u *organizerReportUsecase) buildAttendeeFilter(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
) (domain.OrganizerAttendeeFilter, error) {
	if err := sanitizeCommonReportFilter(&filter); err != nil {
		return domain.OrganizerAttendeeFilter{}, err
	}
	checkInStatus, err := validateCheckInStatus(filter.CheckInStatus)
	if err != nil {
		return domain.OrganizerAttendeeFilter{}, err
	}
	organizer, err := u.resolveOrganizerAndScope(ctx, userID, &filter)
	if err != nil {
		return domain.OrganizerAttendeeFilter{}, err
	}

	return domain.OrganizerAttendeeFilter{
		OrganizerID:   organizer.ID,
		EventID:       filter.EventID,
		CheckInStatus: checkInStatus,
		Search:        filter.Search,
		Page:          filter.Page,
		Limit:         filter.Limit,
	}, nil
}

func (u *organizerReportUsecase) GetAttendeeReport(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
) (*domain.OrganizerAttendeeReportResult, error) {
	attendeeFilter, err := u.buildAttendeeFilter(ctx, userID, filter)
	if err != nil {
		return nil, err
	}

	u.logger.InfoContext(ctx, "organizer_attendee_report_requested",
		slog.String("organizer_id", attendeeFilter.OrganizerID.String()),
		slog.Int("page", attendeeFilter.Page),
		slog.Int("limit", attendeeFilter.Limit),
		slog.String("check_in_status", attendeeFilter.CheckInStatus),
	)

	stats, err := u.ticketRepo.GetOrganizerAttendeeStats(ctx, attendeeFilter)
	if err != nil {
		return nil, err
	}
	breakdown, err := u.reportRepo.GetOrganizerAttendeeEventBreakdown(ctx, attendeeFilter.OrganizerID, attendeeFilter)
	if err != nil {
		return nil, err
	}
	listResult, err := u.ticketRepo.FindOrganizerAttendees(ctx, attendeeFilter)
	if err != nil {
		return nil, err
	}

	return &domain.OrganizerAttendeeReportResult{
		Summary:        *stats,
		EventBreakdown: breakdown,
		Attendees:      listResult.Attendees,
		TotalRecords:   listResult.TotalRecords,
		Page:           listResult.Page,
		Limit:          listResult.Limit,
		TotalPages:     listResult.TotalPages,
	}, nil
}

func (u *organizerReportUsecase) StreamAttendeeReport(
	ctx context.Context,
	userID uuid.UUID,
	filter domain.ReportFilter,
	fn func(domain.OrganizerAttendeeListItem) error,
) error {
	attendeeFilter, err := u.buildAttendeeFilter(ctx, userID, filter)
	if err != nil {
		return err
	}

	u.logger.InfoContext(ctx, "organizer_attendee_report_export_requested",
		slog.String("organizer_id", attendeeFilter.OrganizerID.String()),
		slog.String("check_in_status", attendeeFilter.CheckInStatus),
	)

	return u.ticketRepo.StreamOrganizerAttendees(ctx, attendeeFilter, fn)
}
