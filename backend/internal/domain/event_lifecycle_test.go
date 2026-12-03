package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustClock(t *testing.T, clock string) time.Time {
	t.Helper()
	parsed, err := time.Parse("15:04:05", clock)
	require.NoError(t, err)
	return parsed
}

func strPtr(s string) *string {
	return &s
}

func TestLoadEventLocation(t *testing.T) {
	defaultLoc, err := LoadEventLocation("")
	require.NoError(t, err)
	assert.Equal(t, DefaultAppTimezone, defaultLoc.String())

	utcLoc, err := LoadEventLocation("UTC")
	require.NoError(t, err)
	assert.Equal(t, "UTC", utcLoc.String())

	_, err = LoadEventLocation("Invalid/Zone")
	require.ErrorIs(t, err, ErrInvalidAppTimezone)
}

func TestResolveEventLifecycle_DraftAndCancelled(t *testing.T) {
	loc, err := LoadEventLocation(DefaultAppTimezone)
	require.NoError(t, err)

	pastSchedule := &EventSchedule{
		EventDate: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
		StartTime: mustClock(t, "10:00:00"),
		EndTime:   mustClock(t, "18:00:00"),
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, loc)

	// DRAFT never becomes UPCOMING, ONGOING, or COMPLETED regardless of schedule
	lifecycle, err := ResolveEventLifecycle(EventStatusDraft, pastSchedule, now, loc)
	require.NoError(t, err)
	assert.Equal(t, "", lifecycle)

	// DRAFT without schedule still resolves cleanly as empty lifecycle
	lifecycle, err = ResolveEventLifecycle(EventStatusDraft, nil, now, loc)
	require.NoError(t, err)
	assert.Equal(t, "", lifecycle)

	// CANCELLED always resolves to CANCELLED regardless of schedule timing
	lifecycle, err = ResolveEventLifecycle(EventStatusCancelled, pastSchedule, now, loc)
	require.NoError(t, err)
	assert.Equal(t, EventLifecycleCancelled, lifecycle)

	lifecycle, err = ResolveEventLifecycle(EventStatusCancelled, nil, now, loc)
	require.NoError(t, err)
	assert.Equal(t, EventLifecycleCancelled, lifecycle)

	// Unknown publication status returns error
	_, err = ResolveEventLifecycle("UNKNOWN", pastSchedule, now, loc)
	require.ErrorIs(t, err, ErrInvalidEventPublicationStatus)
}

func TestResolveEventLifecycle_TimedBoundaries(t *testing.T) {
	loc, err := LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	schedule := &EventSchedule{
		EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		StartTime: mustClock(t, "10:00:00"),
		EndTime:   mustClock(t, "18:00:00"),
		IsAllDay:  false,
	}

	tests := []struct {
		name      string
		now       time.Time
		expected  string
		concluded bool
	}{
		{
			name:      "1 second before start is UPCOMING",
			now:       time.Date(2026, 11, 30, 9, 59, 59, 0, loc),
			expected:  EventLifecycleUpcoming,
			concluded: false,
		},
		{
			name:      "exact start instant is ONGOING (inclusive start)",
			now:       time.Date(2026, 11, 30, 10, 0, 0, 0, loc),
			expected:  EventLifecycleOngoing,
			concluded: false,
		},
		{
			name:      "middle of event is ONGOING",
			now:       time.Date(2026, 11, 30, 14, 30, 0, 0, loc),
			expected:  EventLifecycleOngoing,
			concluded: false,
		},
		{
			name:      "1 nanosecond before end is ONGOING",
			now:       time.Date(2026, 11, 30, 17, 59, 59, 999999999, loc),
			expected:  EventLifecycleOngoing,
			concluded: false,
		},
		{
			name:      "exact end instant is COMPLETED (exclusive end)",
			now:       time.Date(2026, 11, 30, 18, 0, 0, 0, loc),
			expected:  EventLifecycleCompleted,
			concluded: true,
		},
		{
			name:      "next day is COMPLETED",
			now:       time.Date(2026, 12, 1, 9, 0, 0, 0, loc),
			expected:  EventLifecycleCompleted,
			concluded: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lifecycle, err := ResolveEventLifecycle(EventStatusPublished, schedule, tc.now, loc)
			require.NoError(t, err)
			assert.Equal(t, tc.expected, lifecycle)

			concluded, err := IsEventConcluded(schedule, tc.now, loc)
			require.NoError(t, err)
			assert.Equal(t, tc.concluded, concluded)
		})
	}
}

func TestResolveEventLifecycle_AllDayBoundaries(t *testing.T) {
	loc, err := LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	schedule := &EventSchedule{
		EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		IsAllDay:  true,
	}

	// 2026-11-29 23:59:59.999999999 IST -> UPCOMING
	beforeStart := time.Date(2026, 11, 29, 23, 59, 59, 999999999, loc)
	lifecycle, err := ResolveEventLifecycle(EventStatusPublished, schedule, beforeStart, loc)
	require.NoError(t, err)
	assert.Equal(t, EventLifecycleUpcoming, lifecycle)

	// 2026-11-30 00:00:00 IST -> ONGOING
	atStart := time.Date(2026, 11, 30, 0, 0, 0, 0, loc)
	lifecycle, err = ResolveEventLifecycle(EventStatusPublished, schedule, atStart, loc)
	require.NoError(t, err)
	assert.Equal(t, EventLifecycleOngoing, lifecycle)

	// 2026-11-30 23:59:59.999999999 IST -> ONGOING
	lastInstant := time.Date(2026, 11, 30, 23, 59, 59, 999999999, loc)
	lifecycle, err = ResolveEventLifecycle(EventStatusPublished, schedule, lastInstant, loc)
	require.NoError(t, err)
	assert.Equal(t, EventLifecycleOngoing, lifecycle)

	// 2026-12-01 00:00:00 IST -> COMPLETED
	nextDayMidnight := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	lifecycle, err = ResolveEventLifecycle(EventStatusPublished, schedule, nextDayMidnight, loc)
	require.NoError(t, err)
	assert.Equal(t, EventLifecycleCompleted, lifecycle)
}

func TestResolveEventLifecycle_TimezoneEvaluation(t *testing.T) {
	istLoc, err := LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	utcLoc, err := LoadEventLocation("UTC")
	require.NoError(t, err)

	// All-day event on 2026-11-30
	schedule := &EventSchedule{
		EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		IsAllDay:  true,
	}

	// Instant: 2026-11-30 19:00:00 UTC == 2026-12-01 00:30:00 IST
	instant := time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC)

	istLifecycle, err := ResolveEventLifecycle(EventStatusPublished, schedule, instant, istLoc)
	require.NoError(t, err)
	assert.Equal(t, EventLifecycleCompleted, istLifecycle)

	utcLifecycle, err := ResolveEventLifecycle(EventStatusPublished, schedule, instant, utcLoc)
	require.NoError(t, err)
	assert.Equal(t, EventLifecycleOngoing, utcLifecycle)
}

func TestResolveEventLifecycle_InvalidAndMissingSchedulesReturnError(t *testing.T) {
	loc, err := LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, loc)

	t.Run("nil schedule", func(t *testing.T) {
		lifecycle, err := ResolveEventLifecycle(EventStatusPublished, nil, now, loc)
		require.ErrorIs(t, err, ErrMissingEventSchedule)
		assert.Empty(t, lifecycle)
	})

	t.Run("nil location", func(t *testing.T) {
		lifecycle, err := ResolveEventLifecycle(EventStatusPublished, &EventSchedule{
			EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		}, now, nil)
		require.ErrorIs(t, err, ErrInvalidAppTimezone)
		assert.Empty(t, lifecycle)
	})

	t.Run("zero event date", func(t *testing.T) {
		lifecycle, err := ResolveEventLifecycle(EventStatusPublished, &EventSchedule{IsAllDay: true}, now, loc)
		require.ErrorIs(t, err, ErrInvalidEventSchedule)
		assert.Empty(t, lifecycle)
	})

	t.Run("timed event missing start_time", func(t *testing.T) {
		lifecycle, err := ResolveEventLifecycle(EventStatusPublished, &EventSchedule{
			EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			EndTime:   mustClock(t, "18:00:00"),
			IsAllDay:  false,
		}, now, loc)
		require.ErrorIs(t, err, ErrInvalidEventSchedule)
		assert.Empty(t, lifecycle)
	})

	t.Run("timed event missing end_time", func(t *testing.T) {
		lifecycle, err := ResolveEventLifecycle(EventStatusPublished, &EventSchedule{
			EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			StartTime: mustClock(t, "10:00:00"),
			IsAllDay:  false,
		}, now, loc)
		require.ErrorIs(t, err, ErrInvalidEventSchedule)
		assert.Empty(t, lifecycle)
	})

	t.Run("timed event with end_time before or equal to start_time (no overnight support)", func(t *testing.T) {
		for _, endClock := range []string{"10:00:00", "02:00:00"} {
			lifecycle, err := ResolveEventLifecycle(EventStatusPublished, &EventSchedule{
				EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
				StartTime: mustClock(t, "20:00:00"),
				EndTime:   mustClock(t, endClock),
				IsAllDay:  false,
			}, now, loc)
			require.ErrorIs(t, err, ErrInvalidEventSchedule)
			assert.Empty(t, lifecycle)
		}
	})
}

func TestScheduleFromTimeStrings(t *testing.T) {
	date := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

	sched, err := ScheduleFromTimeStrings(date, strPtr("09:30:00"), strPtr("17:45"), false)
	require.NoError(t, err)
	assert.Equal(t, 9, sched.StartTime.Hour())
	assert.Equal(t, 30, sched.StartTime.Minute())
	assert.Equal(t, 17, sched.EndTime.Hour())
	assert.Equal(t, 45, sched.EndTime.Minute())

	_, err = ScheduleFromTimeStrings(date, strPtr("bad-time"), strPtr("17:45:00"), false)
	require.ErrorIs(t, err, ErrInvalidEventSchedule)

	_, err = ScheduleFromTimeStrings(time.Time{}, nil, nil, true)
	require.ErrorIs(t, err, ErrInvalidEventSchedule)
}

func TestResolveEventSalesStatus_BoundariesAndTimezones(t *testing.T) {
	istLoc, err := LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	utcLoc, err := LoadEventLocation("UTC")
	require.NoError(t, err)
	nyLoc, err := LoadEventLocation("America/New_York")
	require.NoError(t, err)

	salesStart := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	salesEnd := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	setting := &EventSetting{
		SalesStartDate: &salesStart,
		SalesEndDate:   &salesEnd,
	}

	t.Run("exact start and exclusive end boundaries in Asia/Kolkata", func(t *testing.T) {
		beforeStart := time.Date(2026, 12, 4, 23, 59, 59, 999999999, istLoc)
		assert.Equal(t, EventSalesStatusUpcoming, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, beforeStart, istLoc))

		atStart := time.Date(2026, 12, 5, 0, 0, 0, 0, istLoc)
		assert.Equal(t, EventSalesStatusOpen, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, atStart, istLoc))

		beforeEnd := time.Date(2026, 12, 10, 23, 59, 59, 999999999, istLoc)
		assert.Equal(t, EventSalesStatusOpen, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, beforeEnd, istLoc))

		atExclusiveEnd := time.Date(2026, 12, 11, 0, 0, 0, 0, istLoc)
		assert.Equal(t, EventSalesStatusClosed, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, atExclusiveEnd, istLoc))
	})

	t.Run("respects configured APP_TIMEZONE across timezone offsets", func(t *testing.T) {
		// 2026-12-10 18:30:00 UTC == 2026-12-11 00:00:00 IST (CLOSED in IST, OPEN in UTC & New York)
		instant := time.Date(2026, 12, 10, 18, 30, 0, 0, utcLoc)
		assert.Equal(t, EventSalesStatusClosed, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, instant, istLoc))
		assert.Equal(t, EventSalesStatusOpen, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, instant, utcLoc))
		assert.Equal(t, EventSalesStatusOpen, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, instant, nyLoc))

		// 2026-12-11 04:59:59 UTC == 2026-12-10 23:59:59 EST -> OPEN in America/New_York
		nyBeforeEnd := time.Date(2026, 12, 11, 4, 59, 59, 0, utcLoc)
		assert.Equal(t, EventSalesStatusOpen, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, nyBeforeEnd, nyLoc))

		// 2026-12-11 05:00:00 UTC == 2026-12-11 00:00:00 EST -> exclusive end reached, CLOSED in America/New_York
		nyAtEnd := time.Date(2026, 12, 11, 5, 0, 0, 0, utcLoc)
		assert.Equal(t, EventSalesStatusClosed, ResolveEventSalesStatus(EventLifecycleUpcoming, setting, nyAtEnd, nyLoc))
	})

	t.Run("completed or cancelled lifecycle forces CLOSED even without SalesEndDate", func(t *testing.T) {
		openWindow := &EventSetting{}
		now := time.Date(2026, 12, 6, 12, 0, 0, 0, istLoc)

		assert.Equal(t, EventSalesStatusClosed, ResolveEventSalesStatus(EventLifecycleCompleted, openWindow, now, istLoc))
		assert.Equal(t, EventSalesStatusClosed, ResolveEventSalesStatus(EventLifecycleCancelled, openWindow, now, istLoc))
		assert.Equal(t, EventSalesStatusOpen, ResolveEventSalesStatus(EventLifecycleOngoing, nil, now, istLoc))
	})
}
