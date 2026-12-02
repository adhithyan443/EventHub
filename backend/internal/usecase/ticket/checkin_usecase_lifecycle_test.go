package ticket

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckIn_LifecycleRules(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	mustClock := func(clock string) time.Time {
		parsed, parseErr := time.Parse("15:04:05", clock)
		require.NoError(t, parseErr)
		return parsed
	}

	nowIST := time.Date(2026, 12, 1, 14, 0, 0, 0, istLoc)
	bookingRef := "EVH-LIFE001"

	seedValidTicket := func(repos *mockTxRepos, eventID uuid.UUID) (uuid.UUID, uuid.UUID) {
		ticketID := uuid.New()
		bookingID := uuid.New()
		custID := uuid.New()

		repos.users[custID] = &domain.User{
			ID:       custID,
			FullName: "Jane Attendee",
			Email:    "jane@example.com",
			Phone:    "9999999999",
		}
		repos.bookings[bookingID] = &domain.Booking{
			ID:            bookingID,
			UserID:        custID,
			EventID:       eventID,
			BookingNumber: bookingRef,
			Status:        domain.BookingStatusConfirmed,
		}
		repos.tickets[ticketID] = &domain.Ticket{
			ID:         ticketID,
			TicketCode: "TCK-LIFE",
			BookingID:  bookingID,
			EventID:    eventID,
			Status:     domain.TicketStatusValid,
			Price:      decimal.NewFromInt(250),
		}
		return ticketID, bookingID
	}

	t.Run("allows check-in for UPCOMING and ONGOING published events", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			schedule *domain.EventSchedule
		}{
			{
				name: "UPCOMING published event",
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("16:00:00"),
					EndTime:   mustClock("20:00:00"),
					IsAllDay:  false,
				},
			},
			{
				name: "ONGOING published event",
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("10:00:00"),
					EndTime:   mustClock("18:00:00"),
					IsAllDay:  false,
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				uc, repos, qrSvc, userID, _, eventID := setupTestContext(t)
				uc.SetAppLocation(istLoc)
				uc.SetNowFunc(func() time.Time { return nowIST })
				repos.schedules[eventID] = tc.schedule

				ticketID, _ := seedValidTicket(repos, eventID)
				payload, genErr := qrSvc.GeneratePayload(ticketID)
				require.NoError(t, genErr)

				lookup, err := uc.LookupManualBooking(context.Background(), userID, eventID, bookingRef)
				require.NoError(t, err)
				assert.True(t, lookup.IsEligible)

				res, err := uc.CheckIn(context.Background(), userID, eventID, payload)
				require.NoError(t, err)
				assert.Equal(t, CheckInTypeIndividual, res.Type)
				assert.Equal(t, 1, res.TotalCount)
				require.NotNil(t, res.Ticket)
				assert.Equal(t, domain.TicketStatusUsed, res.Ticket.Status)
			})
		}
	})

	t.Run("blocks check-in and manual lookup/confirm for DRAFT, CANCELLED, COMPLETED, and invalid schedules", func(t *testing.T) {
		cases := []struct {
			name     string
			status   string
			schedule *domain.EventSchedule
		}{
			{
				name:   "DRAFT event",
				status: domain.EventStatusDraft,
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			{
				name:   "CANCELLED event",
				status: domain.EventStatusCancelled,
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			{
				name:   "COMPLETED event (all-day previous day)",
				status: domain.EventStatusPublished,
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			{
				name:   "COMPLETED timed event at exact end boundary",
				status: domain.EventStatusPublished,
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("10:00:00"),
					EndTime:   mustClock("14:00:00"),
					IsAllDay:  false,
				},
			},
			{
				name:     "PUBLISHED missing schedule",
				status:   domain.EventStatusPublished,
				schedule: nil,
			},
			{
				name:   "PUBLISHED invalid schedule (end before start)",
				status: domain.EventStatusPublished,
				schedule: &domain.EventSchedule{
					EventDate: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
					StartTime: mustClock("20:00:00"),
					EndTime:   mustClock("02:00:00"),
					IsAllDay:  false,
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				uc, repos, qrSvc, userID, _, eventID := setupTestContext(t)
				uc.SetAppLocation(istLoc)
				uc.SetNowFunc(func() time.Time { return nowIST })

				repos.events[eventID].Status = tc.status
				if tc.schedule == nil {
					delete(repos.schedules, eventID)
				} else {
					repos.schedules[eventID] = tc.schedule
				}

				ticketID, _ := seedValidTicket(repos, eventID)
				payload, genErr := qrSvc.GeneratePayload(ticketID)
				require.NoError(t, genErr)

				_, checkInErr := uc.CheckIn(context.Background(), userID, eventID, payload)
				require.Error(t, checkInErr)
				assert.True(t, errors.Is(checkInErr, ErrEventCheckInNotAllowed), "got %v", checkInErr)

				_, lookupErr := uc.LookupManualBooking(context.Background(), userID, eventID, bookingRef)
				require.Error(t, lookupErr)
				assert.True(t, errors.Is(lookupErr, ErrEventCheckInNotAllowed), "got %v", lookupErr)

				_, confirmErr := uc.ConfirmManualBooking(context.Background(), userID, eventID, bookingRef)
				require.Error(t, confirmErr)
				assert.True(t, errors.Is(confirmErr, ErrEventCheckInNotAllowed), "got %v", confirmErr)
			})
		}
	})

	t.Run("logs expected check-in rejections once at WARN and never at ERROR", func(t *testing.T) {
		var records []slog.Record
		logger := slog.New(&captureLogHandler{records: &records})

		uc, repos, qrSvc, userID, _, eventID := setupTestContext(t)
		uc.logger = logger
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return nowIST })

		repos.events[eventID].Status = domain.EventStatusPublished
		repos.schedules[eventID] = &domain.EventSchedule{
			EventDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
			IsAllDay:  true,
		}

		ticketID, _ := seedValidTicket(repos, eventID)
		payload, genErr := qrSvc.GeneratePayload(ticketID)
		require.NoError(t, genErr)

		_, checkInErr := uc.CheckIn(context.Background(), userID, eventID, payload)
		require.ErrorIs(t, checkInErr, ErrEventCheckInNotAllowed)
		assert.Len(t, records, 1)
		assert.Equal(t, slog.LevelWarn, records[0].Level)

		records = nil
		_, lookupErr := uc.LookupManualBooking(context.Background(), userID, eventID, bookingRef)
		require.ErrorIs(t, lookupErr, ErrEventCheckInNotAllowed)
		assert.Len(t, records, 1)
		assert.Equal(t, slog.LevelWarn, records[0].Level)

		records = nil
		_, confirmErr := uc.ConfirmManualBooking(context.Background(), userID, eventID, bookingRef)
		require.ErrorIs(t, confirmErr, ErrEventCheckInNotAllowed)
		assert.Len(t, records, 1)
		assert.Equal(t, slog.LevelWarn, records[0].Level)
	})
}

type captureLogHandler struct {
	records *[]slog.Record
}

func (h *captureLogHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureLogHandler) Handle(_ context.Context, r slog.Record) error {
	*h.records = append(*h.records, r)
	return nil
}
func (h *captureLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureLogHandler) WithGroup(string) slog.Handler      { return h }
