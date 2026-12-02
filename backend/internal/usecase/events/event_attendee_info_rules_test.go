package events

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateEventRulesAndAttendeeInformation(t *testing.T) {
	t.Run("rules validation aligns with 1000 rune limit and rejects invalid UTF-8 / NUL", func(t *testing.T) {
		assert.NoError(t, validateEventRules(""))
		assert.NoError(t, validateEventRules("   \n\t  "))
		assert.NoError(t, validateEventRules(strings.Repeat("a", 1000)))
		assert.NoError(t, validateEventRules("  "+strings.Repeat("é", 1000)+"  "))

		errOver := validateEventRules(strings.Repeat("a", 1001))
		require.ErrorIs(t, errOver, ErrInvalidEventInput)
		assert.Contains(t, errOver.Error(), "1000")

		errNul := validateEventRules("valid\x00rule")
		assert.ErrorIs(t, errNul, ErrInvalidEventInput)

		errUTF8 := validateEventRules(string([]byte{0xff, 0xfe}))
		assert.ErrorIs(t, errUTF8, ErrInvalidEventInput)
	})

	t.Run("attendee information allows empty and long text while rejecting invalid UTF-8 / NUL", func(t *testing.T) {
		assert.NoError(t, validateAttendeeInformation(""))
		assert.NoError(t, validateAttendeeInformation("   "))
		assert.NoError(t, validateAttendeeInformation("Bring photo ID and confirmation QR."))
		assert.NoError(t, validateAttendeeInformation(strings.Repeat("b", 2500)))

		errNul := validateAttendeeInformation("Check-in\x00desk")
		assert.ErrorIs(t, errNul, ErrInvalidEventInput)

		errUTF8 := validateAttendeeInformation(string([]byte{0xff, 0xfe}))
		assert.ErrorIs(t, errUTF8, ErrInvalidEventInput)
	})
}

func TestOrganizerEvent_RulesAndAttendeeInfoValidationAndPersistence(t *testing.T) {
	userID := uuid.New()
	orgID := uuid.New()
	eventID := uuid.New()
	catID := uuid.New()

	t.Run("CreateEvent rejects rules > 1000 and NUL attendee info before persistence", func(t *testing.T) {
		uc := NewEventUsecase(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))

		overRules := buildValidCreateEventInput(userID, catID)
		overRules.Rules = strings.Repeat("r", 1001)
		_, err := uc.CreateEvent(context.Background(), overRules)
		assert.ErrorIs(t, err, ErrInvalidEventInput)

		badInfo := buildValidCreateEventInput(userID, catID)
		badInfo.AttendeeInformation = "Gate\x00A"
		_, err = uc.CreateEvent(context.Background(), badInfo)
		assert.ErrorIs(t, err, ErrInvalidEventInput)

		valid := buildValidCreateEventInput(userID, catID)
		valid.Rules = strings.Repeat("r", 1000)
		valid.AttendeeInformation = "Doors open at 9:00 AM"
		assert.NoError(t, validateCreateEventInput(valid))
	})

	t.Run("UpdateEvent persists trimmed Rules and AttendeeInformation and supports empty values", func(t *testing.T) {
		evRepo := &writableEventRepo{
			event: &domain.Event{
				ID:                  eventID,
				OrganizerID:         orgID,
				CategoryID:          catID,
				EventType:           domain.EventTypeOnline,
				OnlineURL:           "https://example.com/stream",
				Title:               "Original Title",
				Description:         "Original Desc",
				BannerURL:           "banners/test.png",
				Rules:               "Old Rules",
				AttendeeInformation: "Old Info",
				Status:              domain.EventStatusDraft,
				Visibility:          "PUBLIC",
			},
		}
		istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
		require.NoError(t, err)

		repos := &mockEventDetailsTxRepos{
			organizerRepo: &stubOrganizerRepo{
				org: &domain.Organizer{ID: orgID, UserID: userID, Status: "ACTIVE"},
			},
			eventRepo: evRepo,
			categoryRepo: &writableCategoryRepo{
				cat: &domain.Category{ID: catID, Name: "Tech", Status: domain.CategoryStatusActive},
			},
			scheduleRepo: &writableScheduleRepo{
				schedule: &domain.EventSchedule{
					ID:        uuid.New(),
					EventID:   eventID,
					EventDate: time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			settingRepo: &writableSettingRepo{
				setting: &domain.EventSetting{
					ID:                  uuid.New(),
					EventID:             eventID,
					SeatLayoutType:      SeatLayoutTypeGeneral,
					BookingLimitPerUser: 4,
				},
			},
			cancellationRepo: &writableCancellationRepo{
				cancellation: &domain.EventCancellation{
					ID:                        uuid.New(),
					EventID:                   eventID,
					CancellationAllowed:       true,
					CancellationDeadlineHours: 24,
					RefundPolicy:              domain.RefundPolicyPartial,
					RefundPercentage:          50,
				},
			},
			contactRepo: &writableContactRepo{},
			ticketTypeRepo: &writableTicketTypeRepo{
				types: []*domain.TicketType{
					{
						ID:                uuid.New(),
						EventID:           eventID,
						Name:              "Standard",
						Price:             decimal.NewFromInt(250),
						TotalQuantity:     50,
						AvailableQuantity: 50,
					},
				},
			},
		}

		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		uc.SetAppLocation(istLoc)

		// Invalid over-limit rules do not mutate event
		badIn := buildValidUpdateEventInput(userID, eventID, catID)
		badIn.Rules = strings.Repeat("x", 1001)
		_, err = uc.UpdateEvent(context.Background(), badIn)
		assert.ErrorIs(t, err, ErrInvalidEventInput)
		assert.Equal(t, "Old Rules", evRepo.event.Rules)
		assert.Equal(t, "Old Info", evRepo.event.AttendeeInformation)

		// Valid update trims and stores both fields
		goodIn := buildValidUpdateEventInput(userID, eventID, catID)
		goodIn.Rules = "  Carry government ID.  "
		goodIn.AttendeeInformation = "  Enter via North Gate.  "
		out, err := uc.UpdateEvent(context.Background(), goodIn)
		require.NoError(t, err)
		assert.Equal(t, "Carry government ID.", out.Event.Rules)
		assert.Equal(t, "Enter via North Gate.", out.Event.AttendeeInformation)

		// Clearing both fields stores empty strings cleanly
		clearIn := buildValidUpdateEventInput(userID, eventID, catID)
		clearIn.Rules = "   "
		clearIn.AttendeeInformation = "   "
		out, err = uc.UpdateEvent(context.Background(), clearIn)
		require.NoError(t, err)
		assert.Equal(t, "", out.Event.Rules)
		assert.Equal(t, "", out.Event.AttendeeInformation)
	})
}

func TestAdminUpdateEvent_AttendeeInfoAndRulesValidationAndPreservation(t *testing.T) {
	adminID := uuid.New()
	userID := uuid.New()
	orgID := uuid.New()
	eventID := uuid.New()
	catID := uuid.New()
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	strPtr := func(s string) *string { return &s }

	newAdminEventFixture := func(status string) (*AdminEventUsecase, *writableEventRepo) {
		evRepo := &writableEventRepo{
			event: &domain.Event{
				ID:                  eventID,
				OrganizerID:         orgID,
				CategoryID:          catID,
				EventType:           domain.EventTypeOnline,
				OnlineURL:           "https://example.com/stream",
				Title:               "Original Title",
				Description:         "Original Desc",
				BannerURL:           "banners/test.png",
				Rules:               "Saved Rules",
				AttendeeInformation: "Saved Attendee Info",
				Status:              status,
				Visibility:          "PUBLIC",
			},
		}
		base := &mockEventDetailsTxRepos{
			organizerRepo: &stubOrganizerRepo{
				org: &domain.Organizer{ID: orgID, UserID: userID, Status: "ACTIVE"},
			},
			eventRepo: evRepo,
			categoryRepo: &writableCategoryRepo{
				cat: &domain.Category{ID: catID, Name: "Tech", Status: domain.CategoryStatusActive},
			},
			scheduleRepo: &writableScheduleRepo{
				schedule: &domain.EventSchedule{
					ID:        uuid.New(),
					EventID:   eventID,
					EventDate: time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC),
					IsAllDay:  true,
				},
			},
			settingRepo: &writableSettingRepo{
				setting: &domain.EventSetting{
					ID:                  uuid.New(),
					EventID:             eventID,
					SeatLayoutType:      SeatLayoutTypeGeneral,
					BookingLimitPerUser: 4,
				},
			},
			cancellationRepo: &writableCancellationRepo{
				cancellation: &domain.EventCancellation{
					ID:                        uuid.New(),
					EventID:                   eventID,
					CancellationAllowed:       false,
					CancellationDeadlineHours: 0,
					RefundPolicy:              domain.RefundPolicyNoRefund,
					RefundPercentage:          0,
				},
			},
			contactRepo:    &writableContactRepo{},
			ticketTypeRepo: &writableTicketTypeRepo{},
			bookingRepo:    &stubEventBookingRepo{},
		}
		repos := &adminTxRepos{
			mockEventDetailsTxRepos: base,
			profileRepo:             &adminStubProfileRepo{},
			userRepo:                &adminStubUserRepo{},
			seatReservationRepo:     &adminStubSeatReservationRepo{},
		}
		uc := NewAdminEventUsecase(&mockEventDetailsTxManager{repos: repos}, evRepo, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		uc.SetAppLocation(istLoc)
		return uc, evRepo
	}

	for _, status := range []string{domain.EventStatusDraft, domain.EventStatusPublished} {
		t.Run("preserves attendee_information and rules on unrelated "+status+" update", func(t *testing.T) {
			uc, evRepo := newAdminEventFixture(status)
			details, err := uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
				EventID: eventID,
				Title:   "Renamed Event",
			})
			require.NoError(t, err)
			assert.Equal(t, "Renamed Event", evRepo.event.Title)
			assert.Equal(t, "Saved Rules", details.Event.Rules)
			assert.Equal(t, "Saved Attendee Info", details.Event.AttendeeInformation)
		})

		t.Run("updates trimmed attendee_information and rules on "+status+" event", func(t *testing.T) {
			uc, _ := newAdminEventFixture(status)
			details, err := uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
				EventID:             eventID,
				Rules:               strPtr("  Updated Rules  "),
				AttendeeInformation: strPtr("  Updated Arrival Info  "),
			})
			require.NoError(t, err)
			assert.Equal(t, "Updated Rules", details.Event.Rules)
			assert.Equal(t, "Updated Arrival Info", details.Event.AttendeeInformation)
		})

		t.Run("rejects invalid rules and attendee_information on "+status+" without mutating title", func(t *testing.T) {
			uc, evRepo := newAdminEventFixture(status)
			_, err := uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
				EventID: eventID,
				Title:   "Should Not Persist",
				Rules:   strPtr(strings.Repeat("r", 1001)),
			})
			assert.ErrorIs(t, err, ErrInvalidEventInput)
			assert.Equal(t, "Original Title", evRepo.event.Title)
			assert.Equal(t, "Saved Rules", evRepo.event.Rules)

			_, err = uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
				EventID:             eventID,
				Title:               "Should Not Persist",
				AttendeeInformation: strPtr("Invalid\x00Info"),
			})
			assert.ErrorIs(t, err, ErrInvalidEventInput)
			assert.Equal(t, "Original Title", evRepo.event.Title)
			assert.Equal(t, "Saved Attendee Info", evRepo.event.AttendeeInformation)
		})
	}
}
