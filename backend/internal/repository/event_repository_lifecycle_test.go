package repository

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFindByOrganizerID_LifecycleSQLContractAndTimezoneFormatting(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	// 2026-11-30 19:00:00 UTC == 2026-12-01 00:30:00 IST
	fixedNow := time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC)

	repo := NewEventRepositoryWithLocation(db, slog.Default(), istLoc)
	repo.SetNowFunc(func() time.Time { return fixedNow })

	organizerID := uuid.New()

	t.Run("COMPLETED filter joins event_schedules in count and list queries and uses IST wall clock", func(t *testing.T) {
		*queries = nil
		_, _, err := repo.FindByOrganizerID(organizerID, 1, 10, domain.EventLifecycleCompleted, "")
		require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
		// GORM executes Count then stops or executes count first under DryRun; assert the recorded query.
		require.NotEmpty(t, *queries)

		countSQL := (*queries)[0]
		assert.Contains(t, countSQL, "LEFT JOIN event_schedules AS es ON es.event_id = e.id")
		assert.Contains(t, countSQL, "e.status = 'PUBLISHED'")
		assert.Contains(t, countSQL, "es.end_time > es.start_time")
		assert.Contains(t, countSQL, "2026-12-01 00:30:00")
		assert.NotContains(t, countSQL, "e.status = 'COMPLETED'")
	})

	t.Run("UPCOMING filter checks before start instant", func(t *testing.T) {
		*queries = nil
		_, _, err := repo.FindByOrganizerID(organizerID, 1, 10, domain.EventLifecycleUpcoming, "")
		require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
		require.NotEmpty(t, *queries)

		countSQL := (*queries)[0]
		assert.Contains(t, countSQL, "e.status = 'PUBLISHED'")
		assert.Contains(t, countSQL, "< (")
		assert.Contains(t, countSQL, "2026-12-01 00:30:00")
	})

	t.Run("ONGOING filter checks inclusive start and exclusive end", func(t *testing.T) {
		*queries = nil
		_, _, err := repo.FindByOrganizerID(organizerID, 1, 10, domain.EventLifecycleOngoing, "")
		require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
		require.NotEmpty(t, *queries)

		countSQL := (*queries)[0]
		assert.Contains(t, countSQL, "e.status = 'PUBLISHED'")
		assert.Contains(t, countSQL, ">= (")
		assert.Contains(t, countSQL, "< (")
	})

	t.Run("PUBLISHED filter preserves publication filter", func(t *testing.T) {
		*queries = nil
		_, _, err := repo.FindByOrganizerID(organizerID, 1, 10, domain.EventStatusPublished, "")
		require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
		require.NotEmpty(t, *queries)

		countSQL := (*queries)[0]
		assert.Contains(t, countSQL, "e.status = 'PUBLISHED'")
	})
}

func TestFindPublicEvents_LifecycleSQLContract(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	fixedNow := time.Date(2026, 12, 1, 10, 0, 0, 0, istLoc)

	repo := NewEventRepositoryWithLocation(db, slog.Default(), istLoc)
	repo.SetNowFunc(func() time.Time { return fixedNow })

	_, _, err = repo.FindPublicEvents(domain.PublicEventFilter{Page: 1, Limit: 10})
	require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
	require.NotEmpty(t, *queries)

	sql := (*queries)[0]
	assert.Contains(t, sql, "e.status = 'PUBLISHED'")
	assert.Contains(t, sql, "es.end_time > es.start_time")
	assert.Contains(t, sql, "INTERVAL '1 day'")
	assert.Contains(t, sql, "2026-12-01 10:00:00")
}

func TestAdminEventAndDashboard_LifecycleSQLContract(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	fixedNow := time.Date(2026, 12, 1, 11, 30, 0, 0, istLoc)

	eventRepo := NewEventRepositoryWithLocation(db, slog.Default(), istLoc)
	eventRepo.SetNowFunc(func() time.Time { return fixedNow })

	t.Run("Admin FindAllEvents supports COMPLETED filter with event_schedules join", func(t *testing.T) {
		*queries = nil
		_, _, err := eventRepo.FindAllEvents(domain.AdminEventFilter{
			Page:   1,
			Limit:  10,
			Status: domain.EventLifecycleCompleted,
		})
		require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
		require.NotEmpty(t, *queries)

		countSQL := (*queries)[0]
		assert.Contains(t, countSQL, "LEFT JOIN event_schedules AS es ON es.event_id = e.id")
		assert.Contains(t, countSQL, "e.status = 'PUBLISHED'")
		assert.Contains(t, countSQL, "2026-12-01 11:30:00")
	})

	t.Run("GetAdminStatusCounts calculates publication and lifecycle counts", func(t *testing.T) {
		*queries = nil
		_, err := eventRepo.GetAdminStatusCounts()
		require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
		require.Len(t, *queries, 1)

		sql := (*queries)[0]
		assert.Contains(t, sql, "AS published")
		assert.Contains(t, sql, "AS draft")
		assert.Contains(t, sql, "AS cancelled")
		assert.Contains(t, sql, "AS upcoming")
		assert.Contains(t, sql, "AS ongoing")
		assert.Contains(t, sql, "AS completed")
		assert.Contains(t, sql, "LEFT JOIN event_schedules AS es ON es.event_id = e.id")
	})

	t.Run("AdminDashboard GetPlatformOverview replaces legacy ONGOING status check", func(t *testing.T) {
		*queries = nil
		dashRepo := NewAdminDashboardRepositoryWithLocation(db, slog.Default(), istLoc)
		_, err := dashRepo.GetPlatformOverview(context.Background())
		require.ErrorIs(t, err, gorm.ErrDryRunModeUnsupported)
		require.Len(t, *queries, 1)

		sql := (*queries)[0]
		assert.NotContains(t, sql, "status IN ('PUBLISHED', 'ONGOING')")
		assert.Contains(t, sql, "LEFT JOIN event_schedules AS es ON es.event_id = e.id")
		assert.Contains(t, sql, "e.status = 'PUBLISHED'")
	})
}

// TestLifecycleSQLAndDomainParity verifies that the SQL boundary specification in
// event_lifecycle_sql.go produces identical classification to domain.ResolveEventLifecycle
// across publication statuses, schedule types, invalid schedules, and timezone boundaries.
func TestLifecycleSQLAndDomainParity(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	mustClock := func(raw string) time.Time {
		parsed, parseErr := time.Parse("15:04:05", raw)
		require.NoError(t, parseErr)
		return parsed
	}

	// Simulate PostgreSQL naive wall-clock comparison used by eventLifecycleCaseSQL.
	evalSQLPredicateInWallClock := func(pubStatus string, sched *domain.EventSchedule, now time.Time, loc *time.Location) string {
		if pubStatus == "CANCELLED" {
			return "CANCELLED"
		}
		if pubStatus == "DRAFT" {
			return ""
		}
		if pubStatus != "PUBLISHED" || sched == nil || sched.EventDate.IsZero() {
			return ""
		}
		validTimed := !sched.IsAllDay && !sched.StartTime.IsZero() && !sched.EndTime.IsZero() &&
			time.Date(2000, 1, 1, sched.EndTime.Hour(), sched.EndTime.Minute(), sched.EndTime.Second(), 0, time.UTC).
				After(time.Date(2000, 1, 1, sched.StartTime.Hour(), sched.StartTime.Minute(), sched.StartTime.Second(), 0, time.UTC))
		if !sched.IsAllDay && !validTimed {
			return ""
		}

		nowWallStr := formatWallClockTimestamp(now, loc)
		nowWallParsed, _ := time.Parse("2006-01-02 15:04:05.000000", nowWallStr)

		y, m, d := sched.EventDate.Date()
		var startWall, endWall time.Time
		if sched.IsAllDay {
			startWall = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
			endWall = time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC)
		} else {
			startWall = time.Date(y, m, d, sched.StartTime.Hour(), sched.StartTime.Minute(), sched.StartTime.Second(), 0, time.UTC)
			endWall = time.Date(y, m, d, sched.EndTime.Hour(), sched.EndTime.Minute(), sched.EndTime.Second(), 0, time.UTC)
		}

		if nowWallParsed.Before(startWall) {
			return "UPCOMING"
		}
		if nowWallParsed.Before(endWall) {
			return "ONGOING"
		}
		return "COMPLETED"
	}

	cases := []struct {
		name      string
		pubStatus string
		schedule  *domain.EventSchedule
		now       time.Time
		expectErr bool
	}{
		{
			name:      "published timed event before start",
			pubStatus: domain.EventStatusPublished,
			schedule: &domain.EventSchedule{
				EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
				StartTime: mustClock("10:00:00"),
				EndTime:   mustClock("18:00:00"),
			},
			now: time.Date(2026, 11, 30, 9, 59, 59, 0, istLoc),
		},
		{
			name:      "published timed event at exact start",
			pubStatus: domain.EventStatusPublished,
			schedule: &domain.EventSchedule{
				EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
				StartTime: mustClock("10:00:00"),
				EndTime:   mustClock("18:00:00"),
			},
			now: time.Date(2026, 11, 30, 10, 0, 0, 0, istLoc),
		},
		{
			name:      "published timed event at exact end",
			pubStatus: domain.EventStatusPublished,
			schedule: &domain.EventSchedule{
				EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
				StartTime: mustClock("10:00:00"),
				EndTime:   mustClock("18:00:00"),
			},
			now: time.Date(2026, 11, 30, 18, 0, 0, 0, istLoc),
		},
		{
			name:      "published all-day event crossed IST midnight from UTC",
			pubStatus: domain.EventStatusPublished,
			schedule: &domain.EventSchedule{
				EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
				IsAllDay:  true,
			},
			now: time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC), // 2026-12-01 00:30:00 IST
		},
		{
			name:      "draft past event stays empty",
			pubStatus: domain.EventStatusDraft,
			schedule: &domain.EventSchedule{
				EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
				IsAllDay:  true,
			},
			now: time.Date(2026, 12, 5, 12, 0, 0, 0, istLoc),
		},
		{
			name:      "cancelled event resolves CANCELLED",
			pubStatus: domain.EventStatusCancelled,
			schedule:  nil,
			now:       time.Date(2026, 12, 5, 12, 0, 0, 0, istLoc),
		},
		{
			name:      "published invalid schedule never falls back to UPCOMING",
			pubStatus: domain.EventStatusPublished,
			schedule: &domain.EventSchedule{
				EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
				StartTime: mustClock("20:00:00"),
				EndTime:   mustClock("02:00:00"),
			},
			now:       time.Date(2026, 12, 1, 12, 0, 0, 0, istLoc),
			expectErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			goResult, goErr := domain.ResolveEventLifecycle(tc.pubStatus, tc.schedule, tc.now, istLoc)
			sqlResult := evalSQLPredicateInWallClock(tc.pubStatus, tc.schedule, tc.now, istLoc)

			if tc.expectErr {
				require.Error(t, goErr)
				assert.Equal(t, "", sqlResult)
			} else {
				require.NoError(t, goErr)
				assert.Equal(t, goResult, sqlResult)
			}
		})
	}
}

func TestEventListQueries_SelectSQLAndParamOrder(t *testing.T) {
	db, queries := openSQLRecordingDryRunDB(t)
	if db == nil {
		return
	}

	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	// 2026-11-30 19:00:00 UTC == 2026-12-01 00:30:00 IST
	fixedNow := time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC)
	nowWall := formatWallClockTimestamp(fixedNow, istLoc)

	repo := NewEventRepositoryWithLocation(db, slog.Default(), istLoc)
	repo.SetNowFunc(func() time.Time { return fixedNow })

	t.Run("FindByOrganizerID list query places SELECT lifecycle params before WHERE/LIMIT/OFFSET", func(t *testing.T) {
		*queries = nil
		organizerID := uuid.New()
		var events []*domain.OrganizerEvent

		tx := repo.buildOrganizerEventsListQuery(
			organizerID,
			2,
			15,
			domain.EventLifecycleUpcoming,
			"Summit",
			fixedNow,
			istLoc,
			nowWall,
		).Scan(&events)
		require.ErrorIs(t, tx.Error, gorm.ErrDryRunModeUnsupported)
		require.Len(t, *queries, 1)

		sql := (*queries)[0]
		assert.Contains(t, sql, "AS lifecycle_status")
		assert.Contains(t, sql, "LEFT JOIN event_schedules AS es ON es.event_id = e.id")
		assert.Contains(t, sql, "LOWER(e.title) LIKE")
		assert.Contains(t, sql, "ORDER BY e.created_at DESC")
		assert.Contains(t, sql, "LIMIT 15")
		assert.Contains(t, sql, "OFFSET 15")

		// Vars: [nowWall (SELECT upcoming), nowWall (SELECT ongoing), organizerID, nowWall (WHERE UPCOMING), "%summit%", limit/offset...]
		require.GreaterOrEqual(t, len(tx.Statement.Vars), 5)
		assert.Equal(t, nowWall, tx.Statement.Vars[0])
		assert.Equal(t, nowWall, tx.Statement.Vars[1])
		assert.Equal(t, organizerID, tx.Statement.Vars[2])
		assert.Equal(t, nowWall, tx.Statement.Vars[3])
		assert.Equal(t, "%summit%", tx.Statement.Vars[4])
	})

	t.Run("FindPublicEvents isolates Count session from SELECT list query", func(t *testing.T) {
		*queries = nil
		filter := domain.PublicEventFilter{
			Page:    2,
			Limit:   12,
			Keyword: "Music",
			City:    "Kochi",
		}

		baseQuery := repo.buildPublicEventsBaseQuery(filter, nowWall)

		var total int64
		countTx := baseQuery.Session(&gorm.Session{}).Count(&total)
		require.NoError(t, countTx.Error)
		require.Len(t, *queries, 1)
		assert.Contains(t, (*queries)[0], "SELECT count(*)")
		assert.NotContains(t, (*queries)[0], "AS lifecycle_status")

		var events []*domain.PublicEvent
		listTx := repo.buildPublicEventsListQuery(baseQuery.Session(&gorm.Session{}), filter, nowWall).Scan(&events)
		require.ErrorIs(t, listTx.Error, gorm.ErrDryRunModeUnsupported)
		require.Len(t, *queries, 2)

		selectSQL := (*queries)[1]
		assert.Contains(t, selectSQL, "AS lifecycle_status")
		assert.Contains(t, selectSQL, "AS starting_price")
		assert.Contains(t, selectSQL, "e.visibility = 'PUBLIC'")
		assert.Contains(t, selectSQL, "LIMIT 12")
		assert.Contains(t, selectSQL, "OFFSET 12")
		assert.NotContains(t, selectSQL, "count(*)")

		// SELECT vars (nowWall, nowWall) come before baseQuery WHERE vars ("PUBLIC", nowWall, keyword..., city...)
		require.GreaterOrEqual(t, len(listTx.Statement.Vars), 4)
		assert.Equal(t, nowWall, listTx.Statement.Vars[0])
		assert.Equal(t, nowWall, listTx.Statement.Vars[1])
		assert.Equal(t, "PUBLIC", listTx.Statement.Vars[2])
		assert.Equal(t, nowWall, listTx.Statement.Vars[3])
	})

	t.Run("FindAllEvents list query places SELECT lifecycle params before WHERE/ORDER/LIMIT", func(t *testing.T) {
		*queries = nil
		var events []*domain.AdminEventListItem

		tx := repo.buildAdminEventsListQuery(
			domain.AdminEventFilter{
				Page:      1,
				Limit:     20,
				Status:    domain.EventLifecycleCompleted,
				EventType: "ONLINE",
				Search:    "Tech",
			},
			fixedNow,
			istLoc,
			nowWall,
		).Scan(&events)
		require.ErrorIs(t, tx.Error, gorm.ErrDryRunModeUnsupported)
		require.Len(t, *queries, 1)

		sql := (*queries)[0]
		assert.Contains(t, sql, "AS lifecycle_status")
		assert.Contains(t, sql, "LEFT JOIN event_schedules AS es ON es.event_id = e.id")
		assert.Contains(t, sql, "e.status = 'PUBLISHED'")
		assert.Contains(t, sql, "e.event_type = 'ONLINE'")
		assert.Contains(t, sql, "ORDER BY e.created_at DESC")
		assert.Contains(t, sql, "LIMIT 20")

		require.GreaterOrEqual(t, len(tx.Statement.Vars), 5)
		assert.Equal(t, nowWall, tx.Statement.Vars[0])
		assert.Equal(t, nowWall, tx.Statement.Vars[1])
		assert.Equal(t, nowWall, tx.Statement.Vars[2])
		assert.Equal(t, "ONLINE", tx.Statement.Vars[3])
		assert.Equal(t, "%tech%", tx.Statement.Vars[4])
	})
}
