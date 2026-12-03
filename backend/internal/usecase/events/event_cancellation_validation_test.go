package events

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type writableEventRepo struct {
	domain.EventRepository
	event *domain.Event
}

func (r *writableEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	return r.event, nil
}

func (r *writableEventRepo) Update(event *domain.Event) error {
	r.event = event
	return nil
}

type writableScheduleRepo struct {
	domain.EventScheduleRepository
	schedule *domain.EventSchedule
}

func (r *writableScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return r.schedule, nil
}

func (r *writableScheduleRepo) Update(schedule *domain.EventSchedule) error {
	r.schedule = schedule
	return nil
}

type writableSettingRepo struct {
	domain.EventSettingRepository
	setting *domain.EventSetting
}

func (r *writableSettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	return r.setting, nil
}

func (r *writableSettingRepo) Update(setting *domain.EventSetting) error {
	r.setting = setting
	return nil
}

type writableCancellationRepo struct {
	domain.EventCancellationRepository
	cancellation *domain.EventCancellation
}

func (r *writableCancellationRepo) FindByEventID(eventID uuid.UUID) (*domain.EventCancellation, error) {
	return r.cancellation, nil
}

func (r *writableCancellationRepo) Update(c *domain.EventCancellation) error {
	r.cancellation = c
	return nil
}

type writableContactRepo struct {
	domain.EventContactRepository
	contact *domain.EventContact
}

func (r *writableContactRepo) FindByEventID(eventID uuid.UUID) (*domain.EventContact, error) {
	return r.contact, nil
}

func (r *writableContactRepo) DeleteByEventID(eventID uuid.UUID) error {
	r.contact = nil
	return nil
}

type writableCategoryRepo struct {
	domain.CategoryRepository
	cat *domain.Category
}

func (r *writableCategoryRepo) FindByID(id uuid.UUID) (*domain.Category, error) {
	return r.cat, nil
}

func (r *writableCategoryRepo) FindActive() ([]*domain.Category, error) {
	return []*domain.Category{r.cat}, nil
}

type writableTicketTypeRepo struct {
	domain.TicketTypeRepository
	types []*domain.TicketType
}

func (r *writableTicketTypeRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]*domain.TicketType, error) {
	return r.types, nil
}

func (r *writableTicketTypeRepo) Create(ctx context.Context, tt *domain.TicketType) error {
	return nil
}

func (r *writableTicketTypeRepo) Update(ctx context.Context, tt *domain.TicketType) error {
	return nil
}

func (r *writableTicketTypeRepo) Delete(ctx context.Context, id uuid.UUID) error {
	return nil
}

func buildValidCreateEventInput(userID, catID uuid.UUID) CreateEventInput {
	eventDate := time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC)
	salesStart := time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC)
	salesEnd := time.Date(2027, 6, 14, 0, 0, 0, 0, time.UTC)
	return CreateEventInput{
		UserID:            userID,
		CategoryID:        catID,
		EventType:         domain.EventTypeOnline,
		OnlineURL:         "https://example.com/stream",
		Title:             "Refund Validation Event",
		Description:       "Detailed event description",
		BannerReader:      bytes.NewReader([]byte("png")),
		BannerContentType: "image/png",
		BannerSize:        1024,
		EventDate:         eventDate,
		IsAllDay:          true,
		SalesStartDate:    &salesStart,
		SalesEndDate:      &salesEnd,
		SeatLayoutType:    SeatLayoutTypeGeneral,
		TicketTypes: []TicketTypeInput{
			{
				Name:        "Standard Pass",
				Price:       decimal.NewFromInt(250),
				Capacity:    50,
				Description: "General Admission",
			},
		},
		BookingLimitPerUser:       4,
		CancellationAllowed:       true,
		CancellationDeadlineHours: 24,
		RefundPolicy:              domain.RefundPolicyPartial,
		RefundPercentage:          50,
		Visibility:                "PUBLIC",
	}
}

func buildValidUpdateEventInput(userID, eventID, catID uuid.UUID) UpdateEventInput {
	eventDate := time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC)
	salesStart := time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC)
	salesEnd := time.Date(2027, 6, 14, 0, 0, 0, 0, time.UTC)
	return UpdateEventInput{
		EventID:                   eventID,
		UserID:                    userID,
		CategoryID:                catID,
		EventType:                 domain.EventTypeOnline,
		OnlineURL:                 "https://example.com/stream",
		Title:                     "Updated Event",
		Description:               "Updated description",
		Visibility:                "PUBLIC",
		EventDate:                 eventDate,
		IsAllDay:                  true,
		SeatLayoutType:            SeatLayoutTypeGeneral,
		BookingLimitPerUser:       4,
		SalesStartDate:            &salesStart,
		SalesEndDate:              &salesEnd,
		CancellationAllowed:       true,
		CancellationDeadlineHours: 24,
		RefundPolicy:              domain.RefundPolicyPartial,
		RefundPercentage:          50,
		TicketTypes: []TicketTypeInput{
			{
				Name:        "Standard Pass",
				Price:       decimal.NewFromInt(250),
				Capacity:    50,
				Description: "General Admission",
			},
		},
	}
}

func TestValidateCancellationSettings_AllPoliciesAndBoundaries(t *testing.T) {
	tests := []struct {
		name           string
		allowed        bool
		deadlineHours  int
		policy         string
		percentage     int
		expectedPolicy string
		expectErr      bool
	}{
		{
			name:           "PARTIAL boundary 1 is valid",
			allowed:        true,
			deadlineHours:  24,
			policy:         domain.RefundPolicyPartial,
			percentage:     1,
			expectedPolicy: domain.RefundPolicyPartial,
		},
		{
			name:           "PARTIAL boundary 99 is valid",
			allowed:        true,
			deadlineHours:  48,
			policy:         domain.RefundPolicyPartial,
			percentage:     99,
			expectedPolicy: domain.RefundPolicyPartial,
		},
		{
			name:          "PARTIAL 0 is rejected",
			allowed:       true,
			deadlineHours: 24,
			policy:        domain.RefundPolicyPartial,
			percentage:    0,
			expectErr:     true,
		},
		{
			name:          "PARTIAL 100 is rejected",
			allowed:       true,
			deadlineHours: 24,
			policy:        domain.RefundPolicyPartial,
			percentage:    100,
			expectErr:     true,
		},
		{
			name:           "FULL 100 is valid",
			allowed:        true,
			deadlineHours:  24,
			policy:         domain.RefundPolicyFull,
			percentage:     100,
			expectedPolicy: domain.RefundPolicyFull,
		},
		{
			name:          "FULL non-100 is rejected",
			allowed:       true,
			deadlineHours: 24,
			policy:        domain.RefundPolicyFull,
			percentage:    80,
			expectErr:     true,
		},
		{
			name:           "NO_REFUND 0 is valid",
			allowed:        true,
			deadlineHours:  24,
			policy:         domain.RefundPolicyNoRefund,
			percentage:     0,
			expectedPolicy: domain.RefundPolicyNoRefund,
		},
		{
			name:          "NO_REFUND non-zero is rejected",
			allowed:       true,
			deadlineHours: 24,
			policy:        domain.RefundPolicyNoRefund,
			percentage:    20,
			expectErr:     true,
		},
		{
			name:           "disabled with NO_REFUND 0h 0% is valid",
			allowed:        false,
			deadlineHours:  0,
			policy:         domain.RefundPolicyNoRefund,
			percentage:     0,
			expectedPolicy: domain.RefundPolicyNoRefund,
		},
		{
			name:           "disabled with empty policy normalizes to NO_REFUND",
			allowed:        false,
			deadlineHours:  0,
			policy:         "",
			percentage:     0,
			expectedPolicy: domain.RefundPolicyNoRefund,
		},
		{
			name:          "disabled with non-zero deadline is rejected",
			allowed:       false,
			deadlineHours: 24,
			policy:        domain.RefundPolicyNoRefund,
			percentage:    0,
			expectErr:     true,
		},
		{
			name:          "disabled with non-zero percentage is rejected",
			allowed:       false,
			deadlineHours: 0,
			policy:        domain.RefundPolicyNoRefund,
			percentage:    80,
			expectErr:     true,
		},
		{
			name:          "disabled with PARTIAL policy is rejected",
			allowed:       false,
			deadlineHours: 0,
			policy:        domain.RefundPolicyPartial,
			percentage:    0,
			expectErr:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validateCancellationSettings(tc.allowed, tc.deadlineHours, tc.policy, tc.percentage)
			if tc.expectErr {
				assert.ErrorIs(t, err, ErrInvalidCancellation)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.expectedPolicy, got)
		})
	}
}

func TestCreateEvent_ValidatesCancellationPolicies(t *testing.T) {
	uc := NewEventUsecase(nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	userID := uuid.New()
	catID := uuid.New()

	invalidCases := []struct {
		name   string
		mutate func(*CreateEventInput)
	}{
		{
			name: "PARTIAL 0 rejected",
			mutate: func(in *CreateEventInput) {
				in.RefundPolicy = domain.RefundPolicyPartial
				in.RefundPercentage = 0
			},
		},
		{
			name: "PARTIAL 100 rejected",
			mutate: func(in *CreateEventInput) {
				in.RefundPolicy = domain.RefundPolicyPartial
				in.RefundPercentage = 100
			},
		},
		{
			name: "FULL non-100 rejected",
			mutate: func(in *CreateEventInput) {
				in.RefundPolicy = domain.RefundPolicyFull
				in.RefundPercentage = 90
			},
		},
		{
			name: "disabled with PARTIAL rejected",
			mutate: func(in *CreateEventInput) {
				in.CancellationAllowed = false
				in.CancellationDeadlineHours = 0
				in.RefundPolicy = domain.RefundPolicyPartial
				in.RefundPercentage = 0
			},
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			in := buildValidCreateEventInput(userID, catID)
			tc.mutate(&in)
			_, err := uc.CreateEvent(context.Background(), in)
			assert.ErrorIs(t, err, ErrInvalidCancellation)
		})
	}

	for _, validPct := range []int{1, 99} {
		in := buildValidCreateEventInput(userID, catID)
		in.RefundPolicy = domain.RefundPolicyPartial
		in.RefundPercentage = validPct
		require.NoError(t, validateCreateEventInput(in))
	}

	disabledValid := buildValidCreateEventInput(userID, catID)
	disabledValid.CancellationAllowed = false
	disabledValid.CancellationDeadlineHours = 0
	disabledValid.RefundPolicy = domain.RefundPolicyNoRefund
	disabledValid.RefundPercentage = 0
	require.NoError(t, validateCreateEventInput(disabledValid))
}

func TestUpdateEvent_ValidatesAndPersistsCancellationPolicies(t *testing.T) {
	userID := uuid.New()
	orgID := uuid.New()
	eventID := uuid.New()
	catID := uuid.New()
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	newFixture := func() (*EventUsecase, *writableCancellationRepo) {
		cancelRepo := &writableCancellationRepo{
			cancellation: &domain.EventCancellation{
				ID:                        uuid.New(),
				EventID:                   eventID,
				CancellationAllowed:       true,
				CancellationDeadlineHours: 24,
				RefundPolicy:              domain.RefundPolicyPartial,
				RefundPercentage:          80,
			},
		}
		repos := &mockEventDetailsTxRepos{
			organizerRepo: &stubOrganizerRepo{
				org: &domain.Organizer{ID: orgID, UserID: userID, Status: "ACTIVE"},
			},
			eventRepo: &writableEventRepo{
				event: &domain.Event{
					ID:          eventID,
					OrganizerID: orgID,
					CategoryID:  catID,
					EventType:   domain.EventTypeOnline,
					OnlineURL:   "https://example.com/stream",
					Title:       "Draft Event",
					Description: "Initial desc",
					BannerURL:   "banners/test.png",
					Status:      domain.EventStatusDraft,
					Visibility:  "PUBLIC",
				},
			},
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
			cancellationRepo: cancelRepo,
			contactRepo:      &writableContactRepo{},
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
		return uc, cancelRepo
	}

	t.Run("rejects PARTIAL 100 and 0 without mutating repository", func(t *testing.T) {
		uc, cancelRepo := newFixture()
		for _, badPct := range []int{0, 100} {
			in := buildValidUpdateEventInput(userID, eventID, catID)
			in.RefundPolicy = domain.RefundPolicyPartial
			in.RefundPercentage = badPct
			_, err := uc.UpdateEvent(context.Background(), in)
			assert.ErrorIs(t, err, ErrInvalidCancellation)
			assert.Equal(t, 80, cancelRepo.cancellation.RefundPercentage)
		}
	})

	t.Run("persists FULL=100, PARTIAL=1..99, NO_REFUND=0, and disabled normalization", func(t *testing.T) {
		uc, cancelRepo := newFixture()

		// FULL 100
		fullIn := buildValidUpdateEventInput(userID, eventID, catID)
		fullIn.RefundPolicy = domain.RefundPolicyFull
		fullIn.RefundPercentage = 100
		out, err := uc.UpdateEvent(context.Background(), fullIn)
		require.NoError(t, err)
		assert.Equal(t, domain.RefundPolicyFull, out.Cancellation.RefundPolicy)
		assert.Equal(t, 100, cancelRepo.cancellation.RefundPercentage)

		// PARTIAL 1 & 99
		for _, pct := range []int{1, 99} {
			partialIn := buildValidUpdateEventInput(userID, eventID, catID)
			partialIn.RefundPolicy = domain.RefundPolicyPartial
			partialIn.RefundPercentage = pct
			out, err = uc.UpdateEvent(context.Background(), partialIn)
			require.NoError(t, err)
			assert.Equal(t, domain.RefundPolicyPartial, out.Cancellation.RefundPolicy)
			assert.Equal(t, pct, cancelRepo.cancellation.RefundPercentage)
		}

		// Disabled normalizes empty RefundPolicy to NO_REFUND with 0 deadline and 0%
		disabledIn := buildValidUpdateEventInput(userID, eventID, catID)
		disabledIn.CancellationAllowed = false
		disabledIn.CancellationDeadlineHours = 0
		disabledIn.RefundPolicy = ""
		disabledIn.RefundPercentage = 0
		out, err = uc.UpdateEvent(context.Background(), disabledIn)
		require.NoError(t, err)
		assert.False(t, out.Cancellation.CancellationAllowed)
		assert.Equal(t, 0, out.Cancellation.CancellationDeadlineHours)
		assert.Equal(t, domain.RefundPolicyNoRefund, out.Cancellation.RefundPolicy)
		assert.Equal(t, 0, out.Cancellation.RefundPercentage)
	})
}

func TestPublishEvent_EnforcesAuthoritativeCancellationValidation(t *testing.T) {
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)
	nowIST := time.Date(2027, 5, 10, 10, 0, 0, 0, istLoc)

	makePublishFixture := func(cancellation *domain.EventCancellation) (*EventUsecase, uuid.UUID, uuid.UUID, *[]slog.Record) {
		repos, userID, eventID := newBaseEventDetailsFixture(SeatLayoutTypeGeneral)
		evt := repos.eventRepo.(*stubEventRepo).event
		evt.Status = domain.EventStatusDraft
		evt.EventType = domain.EventTypeOnline
		evt.OnlineURL = "https://example.com/live"
		evt.Description = "Publishable description"
		evt.BannerURL = "banners/test.png"

		repos.eventRepo = &writableEventRepo{event: evt}
		repos.categoryRepo = &stubCategoryRepo{
			cat: &domain.Category{ID: evt.CategoryID, Name: "Tech", Status: domain.CategoryStatusActive},
		}
		repos.scheduleRepo = &stubScheduleRepo{
			schedule: &domain.EventSchedule{
				EventID:   eventID,
				EventDate: time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC),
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
		repos.ticketTypeRepo = &stubTicketTypeRepo{
			types: []*domain.TicketType{
				{
					ID:                uuid.New(),
					EventID:           eventID,
					Name:              "Standard",
					Price:             decimal.NewFromInt(100),
					TotalQuantity:     25,
					AvailableQuantity: 25,
				},
			},
		}
		repos.cancellationRepo = &stubCancellationRepo{cancellation: cancellation}

		var records []slog.Record
		uc := NewEventUsecase(&mockEventDetailsTxManager{repos: repos}, nil, slog.New(&capturePublishLogHandler{records: &records}))
		uc.SetAppLocation(istLoc)
		uc.SetNowFunc(func() time.Time { return nowIST })
		return uc, userID, eventID, &records
	}

	t.Run("rejects PARTIAL 100 on publish and logs warn once", func(t *testing.T) {
		uc, userID, eventID, records := makePublishFixture(&domain.EventCancellation{
			CancellationAllowed:       true,
			CancellationDeadlineHours: 24,
			RefundPolicy:              domain.RefundPolicyPartial,
			RefundPercentage:          100,
		})
		err := uc.PublishEvent(context.Background(), userID, eventID)
		require.ErrorIs(t, err, ErrEventNotPublishable)
		assert.Contains(t, err.Error(), "invalid cancellation settings")
		var warnMessages []string
		for _, rec := range *records {
			if rec.Level == slog.LevelWarn {
				warnMessages = append(warnMessages, rec.Message)
			}
		}
		assert.Equal(t, []string{"event_publish_cancellation_invalid"}, warnMessages)
	})

	t.Run("allows valid FULL=100, PARTIAL=1..99, NO_REFUND=0, and disabled cancellation", func(t *testing.T) {
		validConfigs := []*domain.EventCancellation{
			{CancellationAllowed: true, CancellationDeadlineHours: 24, RefundPolicy: domain.RefundPolicyFull, RefundPercentage: 100},
			{CancellationAllowed: true, CancellationDeadlineHours: 48, RefundPolicy: domain.RefundPolicyPartial, RefundPercentage: 1},
			{CancellationAllowed: true, CancellationDeadlineHours: 48, RefundPolicy: domain.RefundPolicyPartial, RefundPercentage: 99},
			{CancellationAllowed: true, CancellationDeadlineHours: 24, RefundPolicy: domain.RefundPolicyNoRefund, RefundPercentage: 0},
			{CancellationAllowed: false, CancellationDeadlineHours: 0, RefundPolicy: domain.RefundPolicyNoRefund, RefundPercentage: 0},
		}
		for _, cfg := range validConfigs {
			uc, userID, eventID, _ := makePublishFixture(cfg)
			require.NoError(t, uc.PublishEvent(context.Background(), userID, eventID))
		}
	})
}

type adminStubProfileRepo struct {
	domain.OrganizerProfileRepository
}

func (r *adminStubProfileRepo) FindByOrganizerID(orgID uuid.UUID) (*domain.OrganizerProfile, error) {
	return nil, domain.ErrEventNotFound
}

type adminStubUserRepo struct {
	domain.UserRepository
}

func (r *adminStubUserRepo) FindByID(id uuid.UUID) (*domain.User, error) {
	return nil, domain.ErrEventNotFound
}

type adminStubSeatReservationRepo struct {
	domain.SeatReservationRepository
}

func (r *adminStubSeatReservationRepo) CountActiveByEventID(ctx context.Context, eventID uuid.UUID, now time.Time) (int64, error) {
	return 0, nil
}

type adminTxRepos struct {
	*mockEventDetailsTxRepos
	profileRepo         domain.OrganizerProfileRepository
	userRepo            domain.UserRepository
	seatReservationRepo domain.SeatReservationRepository
}

func (r *adminTxRepos) OrganizerProfileRepository() domain.OrganizerProfileRepository {
	return r.profileRepo
}

func (r *adminTxRepos) UserRepository() domain.UserRepository {
	return r.userRepo
}

func (r *adminTxRepos) SeatReservationRepository() domain.SeatReservationRepository {
	return r.seatReservationRepo
}

func TestAdminUpdateEvent_CancellationValidationAndAtomicity(t *testing.T) {
	adminID := uuid.New()
	userID := uuid.New()
	orgID := uuid.New()
	eventID := uuid.New()
	catID := uuid.New()
	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	newAdminFixture := func(initialCancel *domain.EventCancellation) (*AdminEventUsecase, *writableEventRepo, *writableCancellationRepo) {
		evRepo := &writableEventRepo{
			event: &domain.Event{
				ID:          eventID,
				OrganizerID: orgID,
				CategoryID:  catID,
				EventType:   domain.EventTypeOnline,
				OnlineURL:   "https://example.com/stream",
				Title:       "Original Admin Draft",
				Description: "Original desc",
				BannerURL:   "banners/test.png",
				Status:      domain.EventStatusDraft,
				Visibility:  "PUBLIC",
			},
		}
		cancelRepo := &writableCancellationRepo{cancellation: initialCancel}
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
			cancellationRepo: cancelRepo,
			contactRepo:      &writableContactRepo{},
			ticketTypeRepo:   &writableTicketTypeRepo{},
			bookingRepo:      &stubEventBookingRepo{},
		}
		repos := &adminTxRepos{
			mockEventDetailsTxRepos: base,
			profileRepo:             &adminStubProfileRepo{},
			userRepo:                &adminStubUserRepo{},
			seatReservationRepo:     &adminStubSeatReservationRepo{},
		}
		uc := NewAdminEventUsecase(&mockEventDetailsTxManager{repos: repos}, evRepo, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		uc.SetAppLocation(istLoc)
		return uc, evRepo, cancelRepo
	}

	boolPtr := func(b bool) *bool { return &b }
	intPtr := func(i int) *int { return &i }

	t.Run("accepts valid PARTIAL (1..99), FULL (100), NO_REFUND (0), and disabled normalization", func(t *testing.T) {
		uc, _, cancelRepo := newAdminFixture(&domain.EventCancellation{
			ID:                        uuid.New(),
			EventID:                   eventID,
			CancellationAllowed:       true,
			CancellationDeadlineHours: 24,
			RefundPolicy:              domain.RefundPolicyPartial,
			RefundPercentage:          50,
		})

		// FULL = 100
		details, err := uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
			EventID:                   eventID,
			CancellationAllowed:       boolPtr(true),
			CancellationDeadlineHours: intPtr(48),
			RefundPolicy:              domain.RefundPolicyFull,
			RefundPercentage:          intPtr(100),
		})
		require.NoError(t, err)
		assert.Equal(t, domain.RefundPolicyFull, details.Cancellation.RefundPolicy)
		assert.Equal(t, 100, cancelRepo.cancellation.RefundPercentage)

		// PARTIAL boundary 1 and 99
		for _, pct := range []int{1, 99} {
			details, err = uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
				EventID:                   eventID,
				CancellationAllowed:       boolPtr(true),
				CancellationDeadlineHours: intPtr(24),
				RefundPolicy:              domain.RefundPolicyPartial,
				RefundPercentage:          intPtr(pct),
			})
			require.NoError(t, err)
			assert.Equal(t, domain.RefundPolicyPartial, details.Cancellation.RefundPolicy)
			assert.Equal(t, pct, cancelRepo.cancellation.RefundPercentage)
		}

		// NO_REFUND = 0
		details, err = uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
			EventID:                   eventID,
			CancellationAllowed:       boolPtr(true),
			CancellationDeadlineHours: intPtr(24),
			RefundPolicy:              domain.RefundPolicyNoRefund,
			RefundPercentage:          intPtr(0),
		})
		require.NoError(t, err)
		assert.Equal(t, domain.RefundPolicyNoRefund, details.Cancellation.RefundPolicy)
		assert.Equal(t, 0, cancelRepo.cancellation.RefundPercentage)

		// Turning cancellation off normalizes to NO_REFUND, 0h, 0%
		details, err = uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
			EventID:             eventID,
			CancellationAllowed: boolPtr(false),
		})
		require.NoError(t, err)
		assert.False(t, details.Cancellation.CancellationAllowed)
		assert.Equal(t, 0, details.Cancellation.CancellationDeadlineHours)
		assert.Equal(t, domain.RefundPolicyNoRefund, details.Cancellation.RefundPolicy)
		assert.Equal(t, 0, details.Cancellation.RefundPercentage)
	})

	t.Run("rejects invalid combinations without mutating event title or cancellation", func(t *testing.T) {
		invalidInputs := []struct {
			name  string
			input domain.AdminUpdateEventInput
		}{
			{
				name: "PARTIAL 0 rejected",
				input: domain.AdminUpdateEventInput{
					EventID:                   eventID,
					Title:                     "Should Not Persist",
					CancellationAllowed:       boolPtr(true),
					CancellationDeadlineHours: intPtr(24),
					RefundPolicy:              domain.RefundPolicyPartial,
					RefundPercentage:          intPtr(0),
				},
			},
			{
				name: "PARTIAL 100 rejected",
				input: domain.AdminUpdateEventInput{
					EventID:                   eventID,
					Title:                     "Should Not Persist",
					CancellationAllowed:       boolPtr(true),
					CancellationDeadlineHours: intPtr(24),
					RefundPolicy:              domain.RefundPolicyPartial,
					RefundPercentage:          intPtr(100),
				},
			},
			{
				name: "FULL non-100 rejected",
				input: domain.AdminUpdateEventInput{
					EventID:                   eventID,
					Title:                     "Should Not Persist",
					CancellationAllowed:       boolPtr(true),
					CancellationDeadlineHours: intPtr(24),
					RefundPolicy:              domain.RefundPolicyFull,
					RefundPercentage:          intPtr(80),
				},
			},
			{
				name: "NO_REFUND non-zero rejected",
				input: domain.AdminUpdateEventInput{
					EventID:                   eventID,
					Title:                     "Should Not Persist",
					CancellationAllowed:       boolPtr(true),
					CancellationDeadlineHours: intPtr(24),
					RefundPolicy:              domain.RefundPolicyNoRefund,
					RefundPercentage:          intPtr(25),
				},
			},
			{
				name: "disabled with PARTIAL policy rejected",
				input: domain.AdminUpdateEventInput{
					EventID:             eventID,
					Title:               "Should Not Persist",
					CancellationAllowed: boolPtr(false),
					RefundPolicy:        domain.RefundPolicyPartial,
				},
			},
			{
				name: "disabled with non-zero percentage rejected",
				input: domain.AdminUpdateEventInput{
					EventID:             eventID,
					Title:               "Should Not Persist",
					CancellationAllowed: boolPtr(false),
					RefundPercentage:    intPtr(50),
				},
			},
			{
				name: "disabled with non-zero deadline rejected",
				input: domain.AdminUpdateEventInput{
					EventID:                   eventID,
					Title:                     "Should Not Persist",
					CancellationAllowed:       boolPtr(false),
					CancellationDeadlineHours: intPtr(24),
				},
			},
		}

		for _, tc := range invalidInputs {
			t.Run(tc.name, func(t *testing.T) {
				uc, evRepo, cancelRepo := newAdminFixture(&domain.EventCancellation{
					ID:                        uuid.New(),
					EventID:                   eventID,
					CancellationAllowed:       true,
					CancellationDeadlineHours: 24,
					RefundPolicy:              domain.RefundPolicyPartial,
					RefundPercentage:          50,
				})
				_, err := uc.UpdateEvent(context.Background(), adminID, tc.input)
				assert.ErrorIs(t, err, ErrInvalidCancellation)
				assert.Equal(t, "Original Admin Draft", evRepo.event.Title)
				assert.Equal(t, domain.RefundPolicyPartial, cancelRepo.cancellation.RefundPolicy)
				assert.Equal(t, 50, cancelRepo.cancellation.RefundPercentage)
				assert.True(t, cancelRepo.cancellation.CancellationAllowed)
			})
		}
	})

	t.Run("updating unrelated draft metadata does not overwrite existing cancellation", func(t *testing.T) {
		uc, evRepo, cancelRepo := newAdminFixture(&domain.EventCancellation{
			ID:                        uuid.New(),
			EventID:                   eventID,
			CancellationAllowed:       false,
			CancellationDeadlineHours: 0,
			RefundPolicy:              domain.RefundPolicyNoRefund,
			RefundPercentage:          0,
		})
		details, err := uc.UpdateEvent(context.Background(), adminID, domain.AdminUpdateEventInput{
			EventID: eventID,
			Title:   "Updated Title Only",
		})
		require.NoError(t, err)
		assert.Equal(t, "Updated Title Only", evRepo.event.Title)
		assert.False(t, details.Cancellation.CancellationAllowed)
		assert.Equal(t, domain.RefundPolicyNoRefund, cancelRepo.cancellation.RefundPolicy)
		assert.Equal(t, 0, cancelRepo.cancellation.RefundPercentage)
	})
}
