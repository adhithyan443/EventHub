package events

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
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
