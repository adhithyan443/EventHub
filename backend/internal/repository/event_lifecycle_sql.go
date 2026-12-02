package repository

import (
	"fmt"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"gorm.io/gorm"
)

// Shared PostgreSQL event lifecycle SQL predicates matching domain.ResolveEventLifecycle:
// - Publication statuses (DRAFT, PUBLISHED, CANCELLED) remain in events.status.
// - Schedule timestamps (event_date date + start_time/end_time time without time zone) are
//   compared as wall-clock timestamps against now formatted in the injected app timezone.
// - Single-day timed events require start_time IS NOT NULL, end_time IS NOT NULL, and end_time > start_time.
// - All-day events span [event_date 00:00:00, (event_date + 1 day) 00:00:00).
// - Missing or invalid schedules NEVER resolve to UPCOMING, ONGOING, or COMPLETED.

const validEventScheduleConditionSQL = `(
	es.event_date IS NOT NULL AND (
		es.is_all_day = true
		OR (es.start_time IS NOT NULL AND es.end_time IS NOT NULL AND es.end_time > es.start_time)
	)
)`

const eventStartTimestampExprSQL = `(
	CASE
		WHEN es.is_all_day = true THEN es.event_date::timestamp
		ELSE (es.event_date + es.start_time)
	END
)`

const eventEndTimestampExprSQL = `(
	CASE
		WHEN es.is_all_day = true THEN (es.event_date + INTERVAL '1 day')::timestamp
		ELSE (es.event_date + es.end_time)
	END
)`

var eventLifecycleCaseSQL = fmt.Sprintf(`(
	CASE
		WHEN e.status = 'CANCELLED' THEN 'CANCELLED'
		WHEN e.status = 'DRAFT' THEN ''
		WHEN e.status = 'PUBLISHED' AND %s THEN
			CASE
				WHEN CAST(? AS timestamp) < %s THEN 'UPCOMING'
				WHEN CAST(? AS timestamp) < %s THEN 'ONGOING'
				ELSE 'COMPLETED'
			END
		ELSE ''
	END
)`, validEventScheduleConditionSQL, eventStartTimestampExprSQL, eventEndTimestampExprSQL)

var upcomingPublishedEventsConditionSQL = fmt.Sprintf(
	`e.status = 'PUBLISHED' AND %s AND CAST(? AS timestamp) < %s`,
	validEventScheduleConditionSQL,
	eventStartTimestampExprSQL,
)

var ongoingPublishedEventsConditionSQL = fmt.Sprintf(
	`e.status = 'PUBLISHED' AND %s AND CAST(? AS timestamp) >= %s AND CAST(? AS timestamp) < %s`,
	validEventScheduleConditionSQL,
	eventStartTimestampExprSQL,
	eventEndTimestampExprSQL,
)

var completedPublishedEventsConditionSQL = fmt.Sprintf(
	`e.status = 'PUBLISHED' AND %s AND CAST(? AS timestamp) >= %s`,
	validEventScheduleConditionSQL,
	eventEndTimestampExprSQL,
)

var activePublishedEventsConditionSQL = fmt.Sprintf(
	`e.status = 'PUBLISHED' AND %s AND CAST(? AS timestamp) < %s`,
	validEventScheduleConditionSQL,
	eventEndTimestampExprSQL,
)

func formatWallClockTimestamp(now time.Time, loc *time.Location) string {
	if loc == nil {
		loc, _ = domain.LoadEventLocation("")
	}
	return now.In(loc).Format("2006-01-02 15:04:05.000000")
}

func applyEventStatusFilter(query *gorm.DB, status string, now time.Time, loc *time.Location) *gorm.DB {
	normalized := strings.ToUpper(strings.TrimSpace(status))
	if normalized == "" || normalized == "ALL" {
		return query
	}

	nowWall := formatWallClockTimestamp(now, loc)

	switch normalized {
	case domain.EventStatusDraft, domain.EventStatusCancelled, domain.EventStatusPublished:
		return query.Where("e.status = ?", normalized)
	case domain.EventLifecycleUpcoming:
		return query.Where(upcomingPublishedEventsConditionSQL, nowWall)
	case domain.EventLifecycleOngoing:
		return query.Where(ongoingPublishedEventsConditionSQL, nowWall, nowWall)
	case domain.EventLifecycleCompleted:
		return query.Where(completedPublishedEventsConditionSQL, nowWall)
	default:
		return query.Where("e.status = ?", normalized)
	}
}
