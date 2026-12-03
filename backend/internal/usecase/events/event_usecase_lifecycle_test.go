package events

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetEventDetails_DerivesLifecycleWithoutChangingPublicationStatus(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	nowIST := time.Date(2026, 12, 1, 10, 0, 0, 0, istLoc)

	t.Run("past published event keeps Status PUBLISHED and reports LifecycleStatus COMPLETED", func(t *testing.T) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		repos.scheduleRepo = &stubScheduleRepo{
			schedule: &domain.EventSchedule{
				EventID:   eventID,
				EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
				IsAllDay:  true,
			},
		}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.Default())
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return nowIST })

		details, err := uc.GetEventDetails(context.Background(), userID, eventID)
		require.NoError(t, err)
		require.NotNil(t, details.Event)
		assert.Equal(t, domain.EventStatusPublished, details.Event.Status)
		assert.Equal(t, domain.EventLifecycleCompleted, details.Event.LifecycleStatus)
	})

	t.Run("draft past event keeps Status DRAFT and empty LifecycleStatus", func(t *testing.T) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		repos.eventRepo.(*stubEventRepo).event.Status = domain.EventStatusDraft
		repos.scheduleRepo = &stubScheduleRepo{
			schedule: &domain.EventSchedule{
				EventID:   eventID,
				EventDate: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
				IsAllDay:  true,
			},
		}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.Default())
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return nowIST })

		details, err := uc.GetEventDetails(context.Background(), userID, eventID)
		require.NoError(t, err)
		assert.Equal(t, domain.EventStatusDraft, details.Event.Status)
		assert.Equal(t, "", details.Event.LifecycleStatus)
	})

	t.Run("invalid schedule on published event does not fall back to UPCOMING", func(t *testing.T) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		repos.scheduleRepo = &stubScheduleRepo{
			schedule: &domain.EventSchedule{
				EventID:   eventID,
				EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
				IsAllDay:  false,
			},
		}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.Default())
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return nowIST })

		details, err := uc.GetEventDetails(context.Background(), userID, eventID)
		require.NoError(t, err)
		assert.Equal(t, domain.EventStatusPublished, details.Event.Status)
		assert.Equal(t, "", details.Event.LifecycleStatus)
	})
}

func TestPublishEvent_RejectsConcludedSchedule(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	nowIST := time.Date(2026, 12, 1, 10, 0, 0, 0, istLoc)

	repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
	evt := repos.eventRepo.(*stubEventRepo).event
	evt.Status = domain.EventStatusDraft
	evt.EventType = domain.EventTypeOnline
	evt.OnlineURL = "https://example.com/live"
	evt.Description = "Valid event description"
	evt.BannerURL = "" // ensure BannerURL check rejects unless set, so set BannerURL non-empty:
	evt.BannerURL = "banners/test.png"

	repos.categoryRepo = &stubCategoryRepo{
		cat: &domain.Category{ID: evt.CategoryID, Name: "Tech", Status: domain.CategoryStatusActive},
	}
	repos.scheduleRepo = &stubScheduleRepo{
		schedule: &domain.EventSchedule{
			EventID:   eventID,
			EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		},
	}

	var records []slog.Record
	uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.New(&capturePublishLogHandler{records: &records}))
	uc.SetAppLocation(istLoc)
	uc.SetNowFunc(func() time.Time { return nowIST })

	err = uc.PublishEvent(context.Background(), userID, eventID)
	require.ErrorIs(t, err, ErrEventNotPublishable)
	assert.Contains(t, err.Error(), "concluded")

	var warnMessages []string
	for _, rec := range records {
		if rec.Level == slog.LevelWarn {
			warnMessages = append(warnMessages, rec.Message)
		}
	}
	assert.Equal(t, []string{"event_publish_past_schedule_rejected"}, warnMessages)
}

type capturePublishLogHandler struct {
	records *[]slog.Record
}

func (h *capturePublishLogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *capturePublishLogHandler) Handle(_ context.Context, r slog.Record) error {
	*h.records = append(*h.records, r)
	return nil
}
func (h *capturePublishLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *capturePublishLogHandler) WithGroup(string) slog.Handler      { return h }

func TestEvaluateCancellationEligibility_RespectsAppTimezoneAndExclusiveEnd(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	uc := NewEventCancellationUsecase(nil, nil, slog.Default())
	uc.SetAppLocation(istLoc)

	event := &domain.Event{
		ID:     uuid.New(),
		Status: domain.EventStatusPublished,
	}
	schedule := &domain.EventSchedule{
		EventID:   event.ID,
		EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		IsAllDay:  true,
	}

	// 2026-11-30 23:59:59 IST -> still ongoing, cancellable
	beforeMidnightIST := time.Date(2026, 11, 30, 23, 59, 59, 0, istLoc)
	okAssessment := uc.evaluateCancellationEligibility(context.Background(), event, schedule, nil, beforeMidnightIST)
	assert.True(t, okAssessment.IsCancellable)

	// 2026-11-30 18:30:00 UTC == 2026-12-01 00:00:00 IST -> concluded at exact midnight IST
	atMidnightIST := time.Date(2026, 11, 30, 18, 30, 0, 0, time.UTC)
	concludedAssessment := uc.evaluateCancellationEligibility(context.Background(), event, schedule, nil, atMidnightIST)
	assert.False(t, concludedAssessment.IsCancellable)
	require.ErrorIs(t, concludedAssessment.FirstBlockingError, domain.ErrPastEventCannotBeCancelled)
}

func TestGetPublicEventDetails_SalesStatusAndExclusiveEndBoundary(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	nyLoc, err := domain.LoadEventLocation("America/New_York")
	require.NoError(t, err)

	salesStart := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	salesEnd := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	eventDate := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

	setupPublicFixture := func() (*mockEventDetailsTxRepos, uuid.UUID) {
		repos, _, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		evt := repos.eventRepo.(*stubEventRepo).event
		evt.Status = domain.EventStatusPublished
		evt.Visibility = "PUBLIC"
		evt.EventType = domain.EventTypeOnline
		evt.OnlineURL = "https://example.com/live"
		evt.BannerURL = ""

		repos.categoryRepo = &stubCategoryRepo{
			cat: &domain.Category{ID: evt.CategoryID, Name: "Music", Status: domain.CategoryStatusActive},
		}
		repos.scheduleRepo = &stubScheduleRepo{
			schedule: &domain.EventSchedule{
				EventID:   eventID,
				EventDate: eventDate,
				IsAllDay:  true,
			},
		}
		repos.settingRepo = &stubSettingRepo{
			setting: &domain.EventSetting{
				EventID:             eventID,
				SeatLayoutType:      SeatLayoutTypeGeneral,
				BookingLimitPerUser: 5,
				SalesStartDate:      &salesStart,
				SalesEndDate:        &salesEnd,
			},
		}
		return repos, eventID
	}

	t.Run("resolves UPCOMING, OPEN, and exclusive-end CLOSED in Asia/Kolkata", func(t *testing.T) {
		repos, eventID := setupPublicFixture()
		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.Default())
		uc.SetAppLocation(istLoc)

		// 1 second before SalesStartDate (2026-12-04 23:59:59 IST)
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 4, 23, 59, 59, 0, istLoc) })
		out, getErr := uc.GetPublicEventDetails(context.Background(), eventID)
		require.NoError(t, getErr)
		assert.Equal(t, domain.EventSalesStatusUpcoming, out.SalesStatus)

		// Exact SalesStartDate start (2026-12-05 00:00:00 IST)
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, istLoc) })
		out, getErr = uc.GetPublicEventDetails(context.Background(), eventID)
		require.NoError(t, getErr)
		assert.Equal(t, domain.EventSalesStatusOpen, out.SalesStatus)

		// Last second of SalesEndDate (2026-12-10 23:59:59 IST) -> still OPEN
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 10, 23, 59, 59, 0, istLoc) })
		out, getErr = uc.GetPublicEventDetails(context.Background(), eventID)
		require.NoError(t, getErr)
		assert.Equal(t, domain.EventSalesStatusOpen, out.SalesStatus)

		// Exact exclusive end instant (2026-12-11 00:00:00 IST) -> CLOSED
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 11, 0, 0, 0, 0, istLoc) })
		out, getErr = uc.GetPublicEventDetails(context.Background(), eventID)
		require.NoError(t, getErr)
		assert.Equal(t, domain.EventSalesStatusClosed, out.SalesStatus)
	})

	t.Run("honors custom configured APP_TIMEZONE at exclusive end boundary", func(t *testing.T) {
		repos, eventID := setupPublicFixture()
		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.Default())
		uc.SetAppLocation(nyLoc)

		// 2026-12-10 18:30:00 UTC == 2026-12-11 00:00:00 IST (already next day in IST) == 2026-12-10 13:30:00 EST -> still OPEN in NY
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 10, 18, 30, 0, 0, time.UTC) })
		out, getErr := uc.GetPublicEventDetails(context.Background(), eventID)
		require.NoError(t, getErr)
		assert.Equal(t, domain.EventSalesStatusOpen, out.SalesStatus)

		// 2026-12-11 05:00:00 UTC == 2026-12-11 00:00:00 EST -> CLOSED at exact NY midnight
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 11, 5, 0, 0, 0, time.UTC) })
		out, getErr = uc.GetPublicEventDetails(context.Background(), eventID)
		require.NoError(t, getErr)
		assert.Equal(t, domain.EventSalesStatusClosed, out.SalesStatus)
	})

	t.Run("returns CLOSED once event completes even when no SalesEndDate is set", func(t *testing.T) {
		repos, eventID := setupPublicFixture()
		repos.settingRepo = &stubSettingRepo{
			setting: &domain.EventSetting{
				EventID:             eventID,
				SeatLayoutType:      SeatLayoutTypeGeneral,
				BookingLimitPerUser: 5,
			},
		}
		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.Default())
		uc.SetAppLocation(istLoc)
		// EventDate is 2026-12-15 all-day -> concluded at 2026-12-16 00:00:00 IST
		uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 16, 0, 0, 0, 0, istLoc) })

		out, getErr := uc.GetPublicEventDetails(context.Background(), eventID)
		require.NoError(t, getErr)
		assert.Equal(t, domain.EventLifecycleCompleted, out.LifecycleStatus)
		assert.Equal(t, domain.EventSalesStatusClosed, out.SalesStatus)
	})
}

func TestGetPublicEventDetails_HidesOnlineURLForOnlineAndHybrid(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	for _, eventType := range []string{domain.EventTypeOnline, domain.EventTypeHybrid} {
		t.Run("hides online_url publicly for "+eventType, func(t *testing.T) {
			repos, _, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
			evt := repos.eventRepo.(*stubEventRepo).event
			evt.Status = domain.EventStatusPublished
			evt.Visibility = "PUBLIC"
			evt.EventType = eventType
			evt.OnlineURL = "https://meet.example.com/secret-stream-room"
			evt.BannerURL = ""
			if eventType == domain.EventTypeOnline {
				evt.VenueID = nil
			}
			repos.categoryRepo = &stubCategoryRepo{
				cat: &domain.Category{ID: evt.CategoryID, Name: "Music", Status: domain.CategoryStatusActive},
			}
			repos.scheduleRepo = &stubScheduleRepo{
				schedule: &domain.EventSchedule{
					EventID:   eventID,
					EventDate: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			}
			repos.settingRepo = &stubSettingRepo{
				setting: &domain.EventSetting{
					EventID:             eventID,
					SeatLayoutType:      SeatLayoutTypeGeneral,
					BookingLimitPerUser: 5,
				},
			}

			uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.Default())
			uc.SetAppLocation(istLoc)
			uc.SetNowFunc(func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, istLoc) })

			out, getErr := uc.GetPublicEventDetails(context.Background(), eventID)
			require.NoError(t, getErr)
			assert.Equal(t, eventType, out.EventType)
			assert.Empty(t, out.OnlineURL, "public event details must never leak raw online_url prior to booking")
		})
	}
}

func TestGetEventDetails_OrganizerRetainsOnlineURLAccess(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	for _, eventType := range []string{domain.EventTypeOnline, domain.EventTypeHybrid} {
		t.Run("organizer retains online_url for own "+eventType+" event", func(t *testing.T) {
			repos, ownerUserID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
			evt := repos.eventRepo.(*stubEventRepo).event
			evt.EventType = eventType
			evt.OnlineURL = "https://meet.example.com/organizer-stage"
			evt.BannerURL = ""
			if eventType == domain.EventTypeOnline {
				evt.VenueID = nil
			}
			repos.ticketTypeRepo = &stubTicketTypeRepo{
				types: []*domain.TicketType{
					{ID: uuid.New(), EventID: eventID, Name: "Pass", Price: decimal.NewFromInt(100), TotalQuantity: 10, AvailableQuantity: 10},
				},
			}
			repos.bookingRepo = &stubEventBookingRepo{tierSold: map[uuid.UUID]int{}}

			uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.Default())
			uc.SetAppLocation(istLoc)

			out, getErr := uc.GetEventDetails(context.Background(), ownerUserID, eventID)
			require.NoError(t, getErr)
			require.NotNil(t, out.Event)
			assert.Equal(t, eventType, out.Event.EventType)
			assert.Equal(t, "https://meet.example.com/organizer-stage", out.Event.OnlineURL)

			// A different organizer who does not own the event cannot access organizer event details
			otherOrganizer := &domain.Organizer{
				ID:     uuid.New(),
				UserID: uuid.New(),
				Status: "APPROVED",
			}
			repos.organizerRepo = &stubOrganizerRepo{org: otherOrganizer}
			_, deniedErr := uc.GetEventDetails(context.Background(), otherOrganizer.UserID, eventID)
			require.Error(t, deniedErr)
		})
	}
}
