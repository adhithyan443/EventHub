package events

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type trackingVenueRepo struct {
	byID          map[uuid.UUID]*domain.Venue
	byPlaceID     map[string]*domain.Venue
	createdVenues []*domain.Venue
	findByIDErr   error
	findPlaceErr  error
	createErr     error
	findIDCalls   int
	findPlaceCalls int
	createCalls   int
}

func newTrackingVenueRepo() *trackingVenueRepo {
	return &trackingVenueRepo{
		byID:      make(map[uuid.UUID]*domain.Venue),
		byPlaceID: make(map[string]*domain.Venue),
	}
}

func (r *trackingVenueRepo) seed(v *domain.Venue) {
	cp := *v
	r.byID[cp.ID] = &cp
	if cp.GooglePlaceID != "" {
		r.byPlaceID[cp.GooglePlaceID] = &cp
	}
}

func (r *trackingVenueRepo) Create(venue *domain.Venue) error {
	r.createCalls++
	if r.createErr != nil {
		return r.createErr
	}
	r.seed(venue)
	cp := *venue
	r.createdVenues = append(r.createdVenues, &cp)
	return nil
}

func (r *trackingVenueRepo) FindByID(id uuid.UUID) (*domain.Venue, error) {
	r.findIDCalls++
	if r.findByIDErr != nil {
		return nil, r.findByIDErr
	}
	v, ok := r.byID[id]
	if !ok {
		return nil, domain.ErrVenueNotFound
	}
	cp := *v
	return &cp, nil
}

func (r *trackingVenueRepo) FindByGooglePlaceID(placeID string) (*domain.Venue, error) {
	r.findPlaceCalls++
	if r.findPlaceErr != nil {
		return nil, r.findPlaceErr
	}
	v, ok := r.byPlaceID[placeID]
	if !ok {
		return nil, domain.ErrVenueNotFound
	}
	cp := *v
	return &cp, nil
}

func validTestVenueInput() VenueInput {
	return VenueInput{
		GooglePlaceID: "ChIJN1t_tDeuEmsRUsoyG83frY4",
		Name:          "  Grand Convention Hall  ",
		Address:       "  123 MG Road  ",
		City:          "  Bengaluru  ",
		State:         "  Karnataka  ",
		Country:       "  India  ",
		PostalCode:    "  560001  ",
		Latitude:      12.9716,
		Longitude:     77.5946,
	}
}

type venueTestTxManager struct {
	repos domain.TransactionRepositories
}

func (m *venueTestTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.repos)
}

type venueTestTxRepos struct {
	domain.TransactionRepositories
	organizerRepo    domain.OrganizerRepository
	eventRepo        domain.EventRepository
	categoryRepo     domain.CategoryRepository
	scheduleRepo     domain.EventScheduleRepository
	settingRepo      domain.EventSettingRepository
	cancellationRepo domain.EventCancellationRepository
	contactRepo      domain.EventContactRepository
	venueRepo        domain.VenueRepository
	ticketTypeRepo   domain.TicketTypeRepository
}

func (m *venueTestTxRepos) OrganizerRepository() domain.OrganizerRepository { return m.organizerRepo }
func (m *venueTestTxRepos) EventRepository() domain.EventRepository         { return m.eventRepo }
func (m *venueTestTxRepos) CategoryRepository() domain.CategoryRepository   { return m.categoryRepo }
func (m *venueTestTxRepos) EventScheduleRepository() domain.EventScheduleRepository {
	return m.scheduleRepo
}
func (m *venueTestTxRepos) EventSettingRepository() domain.EventSettingRepository {
	return m.settingRepo
}
func (m *venueTestTxRepos) EventCancellationRepository() domain.EventCancellationRepository {
	return m.cancellationRepo
}
func (m *venueTestTxRepos) EventContactRepository() domain.EventContactRepository {
	return m.contactRepo
}
func (m *venueTestTxRepos) VenueRepository() domain.VenueRepository           { return m.venueRepo }
func (m *venueTestTxRepos) TicketTypeRepository() domain.TicketTypeRepository { return m.ticketTypeRepo }

type venueTestOrganizerRepo struct {
	domain.OrganizerRepository
	org *domain.Organizer
	err error
}

func (s *venueTestOrganizerRepo) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	return s.org, s.err
}

func (s *venueTestOrganizerRepo) FindByID(id uuid.UUID) (*domain.Organizer, error) {
	return s.org, s.err
}

type venueTestEventRepo struct {
	domain.EventRepository
	event *domain.Event
}

func (r *venueTestEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	return r.event, nil
}

func (r *venueTestEventRepo) Update(event *domain.Event) error {
	r.event = event
	return nil
}

type venueTestCategoryRepo struct {
	domain.CategoryRepository
	cat *domain.Category
}

func (r *venueTestCategoryRepo) FindByID(id uuid.UUID) (*domain.Category, error) {
	return r.cat, nil
}

func (r *venueTestCategoryRepo) FindActive() ([]*domain.Category, error) {
	return []*domain.Category{r.cat}, nil
}

type venueTestScheduleRepo struct {
	domain.EventScheduleRepository
	schedule *domain.EventSchedule
}

func (r *venueTestScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	return r.schedule, nil
}

func (r *venueTestScheduleRepo) Update(schedule *domain.EventSchedule) error {
	r.schedule = schedule
	return nil
}

type venueTestSettingRepo struct {
	domain.EventSettingRepository
	setting *domain.EventSetting
}

func (r *venueTestSettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	return r.setting, nil
}

func (r *venueTestSettingRepo) Update(setting *domain.EventSetting) error {
	r.setting = setting
	return nil
}

type venueTestCancellationRepo struct {
	domain.EventCancellationRepository
	cancellation *domain.EventCancellation
}

func (r *venueTestCancellationRepo) FindByEventID(eventID uuid.UUID) (*domain.EventCancellation, error) {
	return r.cancellation, nil
}

func (r *venueTestCancellationRepo) Update(c *domain.EventCancellation) error {
	r.cancellation = c
	return nil
}

type venueTestContactRepo struct {
	domain.EventContactRepository
	contact *domain.EventContact
}

func (r *venueTestContactRepo) FindByEventID(eventID uuid.UUID) (*domain.EventContact, error) {
	return r.contact, nil
}

func (r *venueTestContactRepo) DeleteByEventID(eventID uuid.UUID) error {
	r.contact = nil
	return nil
}

type venueTestTicketTypeRepo struct {
	domain.TicketTypeRepository
	types []*domain.TicketType
}

func (r *venueTestTicketTypeRepo) FindByEventID(ctx context.Context, eventID uuid.UUID) ([]*domain.TicketType, error) {
	return r.types, nil
}

func (r *venueTestTicketTypeRepo) Create(ctx context.Context, tt *domain.TicketType) error {
	return nil
}

func (r *venueTestTicketTypeRepo) Update(ctx context.Context, tt *domain.TicketType) error {
	return nil
}

func (r *venueTestTicketTypeRepo) Delete(ctx context.Context, id uuid.UUID) error {
	return nil
}

func buildVenueTestCreateEventInput(userID, catID uuid.UUID) CreateEventInput {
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

func buildVenueTestUpdateEventInput(userID, eventID, catID uuid.UUID) UpdateEventInput {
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

func newVenueTestUsecase(
	t *testing.T,
	userID, orgID, eventID, catID uuid.UUID,
	venueRepo domain.VenueRepository,
) (*EventUsecase, *venueTestEventRepo) {
	t.Helper()

	evRepo := &venueTestEventRepo{
		event: &domain.Event{
			ID:          eventID,
			OrganizerID: orgID,
			CategoryID:  catID,
			EventType:   domain.EventTypeOnline,
			OnlineURL:   "https://example.com/stream",
			Title:       "Original Title",
			Description: "Original Desc",
			BannerURL:   "banners/test.png",
			Status:      domain.EventStatusDraft,
			Visibility:  "PUBLIC",
		},
	}

	istLoc, err := domain.LoadEventLocation("Asia/Kolkata")
	require.NoError(t, err)

	repos := &venueTestTxRepos{
		organizerRepo: &venueTestOrganizerRepo{
			org: &domain.Organizer{ID: orgID, UserID: userID, Status: "ACTIVE"},
		},
		eventRepo: evRepo,
		categoryRepo: &venueTestCategoryRepo{
			cat: &domain.Category{ID: catID, Name: "Tech", Status: domain.CategoryStatusActive},
		},
		scheduleRepo: &venueTestScheduleRepo{
			schedule: &domain.EventSchedule{
				ID:        uuid.New(),
				EventID:   eventID,
				EventDate: time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC),
				IsAllDay:  true,
			},
		},
		settingRepo: &venueTestSettingRepo{
			setting: &domain.EventSetting{
				ID:                  uuid.New(),
				EventID:             eventID,
				SeatLayoutType:      SeatLayoutTypeGeneral,
				BookingLimitPerUser: 4,
			},
		},
		cancellationRepo: &venueTestCancellationRepo{
			cancellation: &domain.EventCancellation{
				ID:                        uuid.New(),
				EventID:                   eventID,
				CancellationAllowed:       true,
				CancellationDeadlineHours: 24,
				RefundPolicy:              domain.RefundPolicyPartial,
				RefundPercentage:          50,
			},
		},
		contactRepo: &venueTestContactRepo{},
		venueRepo:   venueRepo,
		ticketTypeRepo: &venueTestTicketTypeRepo{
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

	uc := NewEventUsecase(&venueTestTxManager{repos: repos}, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	uc.SetAppLocation(istLoc)
	return uc, evRepo
}

func TestEventUsecase_VenueValidation(t *testing.T) {
	userID := uuid.New()
	catID := uuid.New()

	tests := []struct {
		name      string
		mutate    func(*CreateEventInput)
		wantError string
	}{
		{
			name: "physical event with valid venue passes validation",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
			},
		},
		{
			name: "hybrid event with valid venue and online url passes validation",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypeHybrid
				in.OnlineURL = "https://example.com/live"
				in.Venue = validTestVenueInput()
			},
		},
		{
			name: "online event rejects venue input",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypeOnline
				in.OnlineURL = "https://example.com/live"
				in.Venue = validTestVenueInput()
			},
			wantError: "online event cannot have venue",
		},
		{
			name: "physical event rejects online url",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = "https://example.com/live"
				in.Venue = validTestVenueInput()
			},
			wantError: "physical event cannot have online url",
		},
		{
			name: "missing google place id",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.GooglePlaceID = "   "
			},
			wantError: "google place id is required",
		},
		{
			name: "missing venue name",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.Name = ""
			},
			wantError: "venue name is required",
		},
		{
			name: "missing venue address",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.Address = ""
			},
			wantError: "venue address is required",
		},
		{
			name: "missing venue city",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.City = ""
			},
			wantError: "venue city is required",
		},
		{
			name: "missing venue state",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.State = ""
			},
			wantError: "venue state is required",
		},
		{
			name: "missing venue country",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.Country = ""
			},
			wantError: "venue country is required",
		},
		{
			name: "latitude out of range",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.Latitude = 91
			},
			wantError: "invalid venue latitude",
		},
		{
			name: "latitude NaN",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.Latitude = math.NaN()
			},
			wantError: "invalid venue latitude",
		},
		{
			name: "longitude out of range",
			mutate: func(in *CreateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
				in.Venue.Longitude = -181
			},
			wantError: "invalid venue longitude",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := buildVenueTestCreateEventInput(userID, catID)
			tc.mutate(&in)

			err := validateCreateEventInput(in)
			typeErr := validateEventType(in)
			if tc.wantError == "" {
				assert.NoError(t, err)
				assert.NoError(t, typeErr)
				return
			}
			require.ErrorIs(t, err, ErrInvalidEventInput)
			require.Error(t, typeErr)
			assert.Contains(t, typeErr.Error(), tc.wantError)
		})
	}
}

func TestEventUsecase_VenueResolution(t *testing.T) {
	userID := uuid.New()
	orgID := uuid.New()
	eventID := uuid.New()
	catID := uuid.New()
	existingVenueID := uuid.New()

	tests := []struct {
		name               string
		setupRepo          func(r *trackingVenueRepo)
		mutateInput        func(in *UpdateEventInput)
		wantErr            error
		wantVenueID        *uuid.UUID
		wantCreateCalls    int
		wantFindPlaceCalls int
		wantFindIDCalls    int
		checkCreated       func(t *testing.T, created []*domain.Venue, ev *domain.Event)
	}{
		{
			name: "physical event with new venue creates trimmed venue and attaches VenueID",
			mutateInput: func(in *UpdateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
			},
			wantCreateCalls:    1,
			wantFindPlaceCalls: 1,
			checkCreated: func(t *testing.T, created []*domain.Venue, ev *domain.Event) {
				require.Len(t, created, 1)
				assert.Equal(t, "Grand Convention Hall", created[0].Name)
				assert.Equal(t, "123 MG Road", created[0].Address)
				assert.Equal(t, "Bengaluru", created[0].City)
				assert.Equal(t, "Karnataka", created[0].State)
				assert.Equal(t, "India", created[0].Country)
				assert.Equal(t, "560001", created[0].PostalCode)
				require.NotNil(t, ev.VenueID)
				assert.Equal(t, created[0].ID, *ev.VenueID)
			},
		},
		{
			name: "physical event reuses existing venue by GooglePlaceID without creating duplicate",
			setupRepo: func(r *trackingVenueRepo) {
				r.seed(&domain.Venue{
					ID:            existingVenueID,
					GooglePlaceID: "ChIJN1t_tDeuEmsRUsoyG83frY4",
					Name:          "Existing Venue",
				})
			},
			mutateInput: func(in *UpdateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
			},
			wantVenueID:        &existingVenueID,
			wantCreateCalls:    0,
			wantFindPlaceCalls: 1,
		},
		{
			name: "hybrid event creates new venue and keeps online URL",
			mutateInput: func(in *UpdateEventInput) {
				in.EventType = domain.EventTypeHybrid
				in.OnlineURL = "https://example.com/hybrid-stream"
				in.Venue = validTestVenueInput()
			},
			wantCreateCalls:    1,
			wantFindPlaceCalls: 1,
			checkCreated: func(t *testing.T, created []*domain.Venue, ev *domain.Event) {
				require.Len(t, created, 1)
				require.NotNil(t, ev.VenueID)
				assert.Equal(t, created[0].ID, *ev.VenueID)
				assert.Equal(t, "https://example.com/hybrid-stream", ev.OnlineURL)
			},
		},
		{
			name: "physical event with existing VenueID looks up by ID",
			setupRepo: func(r *trackingVenueRepo) {
				r.seed(&domain.Venue{
					ID:   existingVenueID,
					Name: "Venue By ID",
				})
			},
			mutateInput: func(in *UpdateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.VenueID = &existingVenueID
				in.Venue = VenueInput{}
			},
			wantVenueID:     &existingVenueID,
			wantCreateCalls: 0,
			wantFindIDCalls: 1,
		},
		{
			name: "physical event with unknown VenueID returns ErrVenueNotFound",
			mutateInput: func(in *UpdateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				missingID := uuid.New()
				in.VenueID = &missingID
				in.Venue = VenueInput{}
			},
			wantErr:         domain.ErrVenueNotFound,
			wantFindIDCalls: 1,
		},
		{
			name: "online event skips venue lookup and creation",
			mutateInput: func(in *UpdateEventInput) {
				in.EventType = domain.EventTypeOnline
				in.OnlineURL = "https://example.com/online"
				in.VenueID = nil
				in.Venue = VenueInput{}
			},
			wantVenueID:        nil,
			wantCreateCalls:    0,
			wantFindPlaceCalls: 0,
			wantFindIDCalls:    0,
		},
		{
			name: "venue lookup by GooglePlaceID error aborts update",
			setupRepo: func(r *trackingVenueRepo) {
				r.findPlaceErr = errors.New("venue db timeout")
			},
			mutateInput: func(in *UpdateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
			},
			wantErr:            errors.New("venue db timeout"),
			wantFindPlaceCalls: 1,
			wantCreateCalls:    0,
		},
		{
			name: "venue creation error aborts update",
			setupRepo: func(r *trackingVenueRepo) {
				r.createErr = errors.New("venue insert failed")
			},
			mutateInput: func(in *UpdateEventInput) {
				in.EventType = domain.EventTypePhysical
				in.OnlineURL = ""
				in.Venue = validTestVenueInput()
			},
			wantErr:            errors.New("venue insert failed"),
			wantFindPlaceCalls: 1,
			wantCreateCalls:    1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			venueRepo := newTrackingVenueRepo()
			if tc.setupRepo != nil {
				tc.setupRepo(venueRepo)
			}

			uc, evRepo := newVenueTestUsecase(t, userID, orgID, eventID, catID, venueRepo)
			in := buildVenueTestUpdateEventInput(userID, eventID, catID)
			tc.mutateInput(&in)

			out, err := uc.UpdateEvent(context.Background(), in)
			if tc.wantErr != nil {
				require.Error(t, err)
				if errors.Is(tc.wantErr, domain.ErrVenueNotFound) {
					assert.ErrorIs(t, err, domain.ErrVenueNotFound)
				} else {
					assert.Contains(t, err.Error(), tc.wantErr.Error())
				}
			} else {
				require.NoError(t, err)
				require.NotNil(t, out)
				if tc.wantVenueID != nil {
					require.NotNil(t, evRepo.event.VenueID)
					assert.Equal(t, *tc.wantVenueID, *evRepo.event.VenueID)
				} else if tc.checkCreated == nil {
					assert.Nil(t, evRepo.event.VenueID)
				}
			}

			assert.Equal(t, tc.wantCreateCalls, venueRepo.createCalls)
			assert.Equal(t, tc.wantFindPlaceCalls, venueRepo.findPlaceCalls)
			assert.Equal(t, tc.wantFindIDCalls, venueRepo.findIDCalls)

			if tc.checkCreated != nil {
				tc.checkCreated(t, venueRepo.createdVenues, evRepo.event)
			}
		})
	}
}
