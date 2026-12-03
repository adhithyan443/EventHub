package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
)

const DefaultAppTimezone = "Asia/Kolkata"

const (
	EventLifecycleUpcoming  = "UPCOMING"
	EventLifecycleOngoing   = "ONGOING"
	EventLifecycleCompleted = "COMPLETED"
	EventLifecycleCancelled = "CANCELLED"
)

const (
	EventSalesStatusUpcoming = "UPCOMING"
	EventSalesStatusOpen     = "OPEN"
	EventSalesStatusClosed   = "CLOSED"
)

var (
	ErrMissingEventSchedule          = errors.New("event schedule is missing")
	ErrInvalidEventSchedule          = errors.New("event schedule is invalid")
	ErrInvalidEventPublicationStatus = errors.New("invalid event publication status")
	ErrInvalidAppTimezone            = errors.New("invalid application timezone")
	ErrEventCompleted                = errors.New("event has already completed")
	ErrEventSalesNotStarted          = errors.New("ticket sales have not started yet")
	ErrEventSalesClosed              = errors.New("ticket sales window has closed")
)

// LoadEventLocation loads the configured IANA timezone, falling back to DefaultAppTimezone when empty.
func LoadEventLocation(timezone string) (*time.Location, error) {
	tz := strings.TrimSpace(timezone)
	if tz == "" {
		tz = DefaultAppTimezone
	}

	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("%w (%s): %v", ErrInvalidAppTimezone, tz, err)
	}
	return loc, nil
}

// ScheduleFromTimeStrings constructs an EventSchedule from repository date and string clock columns.
func ScheduleFromTimeStrings(
	eventDate time.Time,
	startTime *string,
	endTime *string,
	isAllDay bool,
) (*EventSchedule, error) {
	if eventDate.IsZero() {
		return nil, ErrInvalidEventSchedule
	}

	var parsedStart time.Time
	if startTime != nil && strings.TrimSpace(*startTime) != "" {
		t, err := parseClockTime(strings.TrimSpace(*startTime))
		if err != nil {
			return nil, fmt.Errorf("%w: invalid start_time: %v", ErrInvalidEventSchedule, err)
		}
		parsedStart = t
	}

	var parsedEnd time.Time
	if endTime != nil && strings.TrimSpace(*endTime) != "" {
		t, err := parseClockTime(strings.TrimSpace(*endTime))
		if err != nil {
			return nil, fmt.Errorf("%w: invalid end_time: %v", ErrInvalidEventSchedule, err)
		}
		parsedEnd = t
	}

	return &EventSchedule{
		EventDate: eventDate,
		StartTime: parsedStart,
		EndTime:   parsedEnd,
		IsAllDay:  isAllDay,
	}, nil
}

// ComputeEventScheduleWindow returns the inclusive start instant and exclusive end instant
// for an event schedule evaluated in loc.
func ComputeEventScheduleWindow(
	schedule *EventSchedule,
	loc *time.Location,
) (startAt time.Time, endAt time.Time, err error) {
	if loc == nil {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: nil timezone location", ErrInvalidAppTimezone)
	}
	if schedule == nil {
		return time.Time{}, time.Time{}, ErrMissingEventSchedule
	}
	if schedule.EventDate.IsZero() {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: event date is zero", ErrInvalidEventSchedule)
	}

	year, month, day := schedule.EventDate.Date()

	if schedule.IsAllDay {
		startAt = time.Date(year, month, day, 0, 0, 0, 0, loc)
		endAt = time.Date(year, month, day+1, 0, 0, 0, 0, loc)
		return startAt, endAt, nil
	}

	if schedule.StartTime.IsZero() || schedule.EndTime.IsZero() {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: start_time and end_time are required for timed events", ErrInvalidEventSchedule)
	}

	startAt = time.Date(
		year, month, day,
		schedule.StartTime.Hour(), schedule.StartTime.Minute(), schedule.StartTime.Second(),
		0, loc,
	)
	endAt = time.Date(
		year, month, day,
		schedule.EndTime.Hour(), schedule.EndTime.Minute(), schedule.EndTime.Second(),
		0, loc,
	)

	// Single-day schedules require EndTime strictly after StartTime.
	if !endAt.After(startAt) {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: end_time must be after start_time", ErrInvalidEventSchedule)
	}

	return startAt, endAt, nil
}

// ResolveEventLifecycle derives the lifecycle status from publication status and schedule boundaries
// using inclusive start and exclusive end in loc. DRAFT events return an empty lifecycle string;
// missing or invalid schedules on PUBLISHED events return an explicit error instead of UPCOMING.
func ResolveEventLifecycle(
	publicationStatus string,
	schedule *EventSchedule,
	now time.Time,
	loc *time.Location,
) (string, error) {
	status := strings.ToUpper(strings.TrimSpace(publicationStatus))
	switch status {
	case EventStatusCancelled:
		return EventLifecycleCancelled, nil
	case EventStatusDraft:
		return "", nil
	case EventStatusPublished:
		startAt, endAt, err := ComputeEventScheduleWindow(schedule, loc)
		if err != nil {
			return "", err
		}

		nowLoc := now.In(loc)
		if nowLoc.Before(startAt) {
			return EventLifecycleUpcoming, nil
		}
		if nowLoc.Before(endAt) {
			return EventLifecycleOngoing, nil
		}
		return EventLifecycleCompleted, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidEventPublicationStatus, publicationStatus)
	}
}

// IsEventConcluded returns true when now in loc is at or past the event's exclusive end instant.
func IsEventConcluded(schedule *EventSchedule, now time.Time, loc *time.Location) (bool, error) {
	_, endAt, err := ComputeEventScheduleWindow(schedule, loc)
	if err != nil {
		return false, err
	}
	return !now.In(loc).Before(endAt), nil
}

// ResolveSalesDateLocation determines the timezone location for sales window date checks.
func ResolveSalesDateLocation(salesDate *time.Time, defaultLoc *time.Location, now time.Time) *time.Location {
	if salesDate != nil && salesDate.Location() != nil && salesDate.Location() != time.UTC {
		return salesDate.Location()
	}
	if defaultLoc != nil {
		return defaultLoc
	}
	if now.Location() != nil {
		return now.Location()
	}
	return time.UTC
}

// IsBeforeSalesStartDate checks whether now is strictly before 00:00:00 on salesStartDate.
func IsBeforeSalesStartDate(now time.Time, salesStartDate *time.Time, loc *time.Location) bool {
	if salesStartDate == nil {
		return false
	}
	targetLoc := ResolveSalesDateLocation(salesStartDate, loc, now)
	startOfDay := time.Date(
		salesStartDate.Year(),
		salesStartDate.Month(),
		salesStartDate.Day(),
		0, 0, 0, 0,
		targetLoc,
	)
	return now.In(targetLoc).Before(startOfDay)
}

// IsAfterSalesEndDate checks whether now is at or past 00:00:00 on the day after salesEndDate.
func IsAfterSalesEndDate(now time.Time, salesEndDate *time.Time, loc *time.Location) bool {
	if salesEndDate == nil {
		return false
	}
	targetLoc := ResolveSalesDateLocation(salesEndDate, loc, now)
	exclusiveEnd := time.Date(
		salesEndDate.Year(),
		salesEndDate.Month(),
		salesEndDate.Day()+1,
		0, 0, 0, 0,
		targetLoc,
	)
	return !now.In(targetLoc).Before(exclusiveEnd)
}

// ResolveEventSalesStatus derives the ticket sales window status ("UPCOMING", "OPEN", or "CLOSED")
// using the same APP_TIMEZONE calendar boundaries enforced by ValidateEventForNewPurchase.
func ResolveEventSalesStatus(
	lifecycleStatus string,
	setting *EventSetting,
	now time.Time,
	loc *time.Location,
) string {
	lifecycle := strings.ToUpper(strings.TrimSpace(lifecycleStatus))
	if lifecycle == EventLifecycleCompleted || lifecycle == EventLifecycleCancelled {
		return EventSalesStatusClosed
	}

	if setting != nil {
		if IsBeforeSalesStartDate(now, setting.SalesStartDate, loc) {
			return EventSalesStatusUpcoming
		}
		if IsAfterSalesEndDate(now, setting.SalesEndDate, loc) {
			return EventSalesStatusClosed
		}
	}

	return EventSalesStatusOpen
}

// ValidateEventForNewPurchase verifies that an event is published, has a valid non-concluded
// schedule in loc, and (when setting is provided) is within its configured sales window.
func ValidateEventForNewPurchase(
	event *Event,
	schedule *EventSchedule,
	setting *EventSetting,
	now time.Time,
	loc *time.Location,
) error {
	if event == nil {
		return ErrEventNotFound
	}
	if event.Status != EventStatusPublished {
		return ErrEventNotPublic
	}

	lifecycle, err := ResolveEventLifecycle(event.Status, schedule, now, loc)
	if err != nil {
		return errors.Join(ErrInvalidReservationRequest, err)
	}
	if lifecycle == EventLifecycleCompleted {
		return errors.Join(ErrInvalidReservationRequest, ErrEventCompleted)
	}

	if setting != nil {
		if IsBeforeSalesStartDate(now, setting.SalesStartDate, loc) {
			return errors.Join(ErrInvalidReservationRequest, ErrEventSalesNotStarted)
		}
		if IsAfterSalesEndDate(now, setting.SalesEndDate, loc) {
			return errors.Join(ErrInvalidReservationRequest, ErrEventSalesClosed)
		}
	}

	return nil
}

// ValidateEventPurchaseByRepositories loads the event, schedule, and optional settings and validates
// them against ValidateEventForNewPurchase using the configured timezone location.
func ValidateEventPurchaseByRepositories(
	eventRepo EventRepository,
	scheduleRepo EventScheduleRepository,
	settingRepo EventSettingRepository,
	eventID uuid.UUID,
	now time.Time,
	loc *time.Location,
) error {
	if eventRepo == nil {
		return ErrEventNotFound
	}
	event, err := eventRepo.FindByID(eventID)
	if err != nil {
		return err
	}
	if event.Status != EventStatusPublished {
		return ErrEventNotPublic
	}

	if scheduleRepo == nil {
		return errors.Join(ErrInvalidReservationRequest, ErrMissingEventSchedule)
	}
	schedule, err := scheduleRepo.FindByEventID(eventID)
	if err != nil {
		return errors.Join(ErrInvalidReservationRequest, ErrMissingEventSchedule)
	}

	var setting *EventSetting
	if settingRepo != nil {
		s, stErr := settingRepo.FindByEventID(eventID)
		if stErr != nil && !errors.Is(stErr, ErrEventNotFound) {
			return stErr
		}
		setting = s
	}

	return ValidateEventForNewPurchase(event, schedule, setting, now, loc)
}

func parseClockTime(raw string) (time.Time, error) {
	if t, err := time.Parse("15:04:05", raw); err == nil {
		return t, nil
	}
	return time.Parse("15:04", raw)
}
