package ticket

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockTicketUnitRepo struct {
	domain.TicketRepository
	byID          map[uuid.UUID]*domain.Ticket
	byUser        map[uuid.UUID][]domain.Ticket
	findByIDErr   error
	findByUserErr error
}

func newMockTicketUnitRepo() *mockTicketUnitRepo {
	return &mockTicketUnitRepo{
		byID:   make(map[uuid.UUID]*domain.Ticket),
		byUser: make(map[uuid.UUID][]domain.Ticket),
	}
}

func (m *mockTicketUnitRepo) seed(t *domain.Ticket) {
	cp := *t
	m.byID[cp.ID] = &cp
	m.byUser[cp.UserID] = append(m.byUser[cp.UserID], cp)
}

func (m *mockTicketUnitRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Ticket, error) {
	if m.findByIDErr != nil {
		return nil, m.findByIDErr
	}
	t, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrTicketNotFound
	}
	cp := *t
	return &cp, nil
}

func (m *mockTicketUnitRepo) FindByUserID(ctx context.Context, userID uuid.UUID) ([]domain.Ticket, error) {
	if m.findByUserErr != nil {
		return nil, m.findByUserErr
	}
	return m.byUser[userID], nil
}

type mockTicketEventRepo struct {
	domain.EventRepository
	byID map[uuid.UUID]*domain.Event
	err  error
}

func (m *mockTicketEventRepo) FindByID(id uuid.UUID) (*domain.Event, error) {
	if m.err != nil {
		return nil, m.err
	}
	ev, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrEventNotFound
	}
	return ev, nil
}

type mockTicketScheduleRepo struct {
	domain.EventScheduleRepository
	byEventID map[uuid.UUID]*domain.EventSchedule
	err       error
}

func (m *mockTicketScheduleRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSchedule, error) {
	if m.err != nil {
		return nil, m.err
	}
	s, ok := m.byEventID[eventID]
	if !ok {
		return nil, domain.ErrEventNotFound
	}
	return s, nil
}

type mockTicketUserRepo struct {
	domain.UserRepository
	byID map[uuid.UUID]*domain.User
	err  error
}

func (m *mockTicketUserRepo) FindByID(id uuid.UUID) (*domain.User, error) {
	if m.err != nil {
		return nil, m.err
	}
	u, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return u, nil
}

type mockTicketVenueRepo struct {
	domain.VenueRepository
	byID  map[uuid.UUID]*domain.Venue
	err   error
	calls int
}

func (m *mockTicketVenueRepo) FindByID(id uuid.UUID) (*domain.Venue, error) {
	m.calls++
	if m.err != nil {
		return nil, m.err
	}
	v, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrVenueNotFound
	}
	return v, nil
}

type mockTicketUnitTypeRepo struct {
	domain.TicketTypeRepository
	byID map[uuid.UUID]*domain.TicketType
	err  error
}

func (m *mockTicketUnitTypeRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.TicketType, error) {
	if m.err != nil {
		return nil, m.err
	}
	tt, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrTicketTypeNotFound
	}
	return tt, nil
}

type ticketTestEnv struct {
	uc           *TicketUsecase
	ticketRepo   *mockTicketUnitRepo
	eventRepo    *mockTicketEventRepo
	scheduleRepo *mockTicketScheduleRepo
	userRepo     *mockTicketUserRepo
	venueRepo    *mockTicketVenueRepo
	ttRepo       *mockTicketUnitTypeRepo
}

func newTicketTestEnv() *ticketTestEnv {
	ticketRepo := newMockTicketUnitRepo()
	eventRepo := &mockTicketEventRepo{byID: make(map[uuid.UUID]*domain.Event)}
	scheduleRepo := &mockTicketScheduleRepo{byEventID: make(map[uuid.UUID]*domain.EventSchedule)}
	userRepo := &mockTicketUserRepo{byID: make(map[uuid.UUID]*domain.User)}
	venueRepo := &mockTicketVenueRepo{byID: make(map[uuid.UUID]*domain.Venue)}
	ttRepo := &mockTicketUnitTypeRepo{byID: make(map[uuid.UUID]*domain.TicketType)}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	uc := NewTicketUsecase(ticketRepo, eventRepo, scheduleRepo, userRepo, venueRepo, ttRepo, logger)
	return &ticketTestEnv{
		uc:           uc,
		ticketRepo:   ticketRepo,
		eventRepo:    eventRepo,
		scheduleRepo: scheduleRepo,
		userRepo:     userRepo,
		venueRepo:    venueRepo,
		ttRepo:       ttRepo,
	}
}

func TestTicketUsecase_GetMyTickets(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	t.Run("nil user ID returns ErrTicketNotFound", func(t *testing.T) {
		env := newTicketTestEnv()
		_, err := env.uc.GetMyTickets(ctx, uuid.Nil)
		assert.ErrorIs(t, err, domain.ErrTicketNotFound)
	})

	t.Run("returns user tickets", func(t *testing.T) {
		env := newTicketTestEnv()
		env.ticketRepo.seed(&domain.Ticket{ID: uuid.New(), UserID: userID, Status: domain.TicketStatusValid})
		list, err := env.uc.GetMyTickets(ctx, userID)
		require.NoError(t, err)
		assert.Len(t, list, 1)
	})

	t.Run("propagates repository error", func(t *testing.T) {
		env := newTicketTestEnv()
		env.ticketRepo.findByUserErr = errors.New("db error")
		_, err := env.uc.GetMyTickets(ctx, userID)
		require.Error(t, err)
	})
}

func TestTicketUsecase_GetMyTicketAndQRData(t *testing.T) {
	ctx := context.Background()
	ownerID := uuid.New()
	otherUserID := uuid.New()
	validTicketID := uuid.New()
	usedTicketID := uuid.New()

	t.Run("GetMyTicket ownership and error cases", func(t *testing.T) {
		tests := []struct {
			name     string
			userID   uuid.UUID
			ticketID uuid.UUID
			repoErr  error
			wantErr  error
		}{
			{
				name:     "nil userID returns ErrTicketNotFound",
				userID:   uuid.Nil,
				ticketID: validTicketID,
				wantErr:  domain.ErrTicketNotFound,
			},
			{
				name:     "nil ticketID returns ErrTicketNotFound",
				userID:   ownerID,
				ticketID: uuid.Nil,
				wantErr:  domain.ErrTicketNotFound,
			},
			{
				name:     "owner retrieves ticket successfully",
				userID:   ownerID,
				ticketID: validTicketID,
			},
			{
				name:     "another user receives ErrTicketNotFound",
				userID:   otherUserID,
				ticketID: validTicketID,
				wantErr:  domain.ErrTicketNotFound,
			},
			{
				name:     "missing ticket returns ErrTicketNotFound",
				userID:   ownerID,
				ticketID: uuid.New(),
				wantErr:  domain.ErrTicketNotFound,
			},
			{
				name:     "unexpected repository error propagates",
				userID:   ownerID,
				ticketID: validTicketID,
				repoErr:  errors.New("db failure"),
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				env := newTicketTestEnv()
				env.ticketRepo.seed(&domain.Ticket{ID: validTicketID, UserID: ownerID, Status: domain.TicketStatusValid})
				env.ticketRepo.findByIDErr = tc.repoErr

				got, err := env.uc.GetMyTicket(ctx, tc.userID, tc.ticketID)
				if tc.wantErr != nil {
					assert.ErrorIs(t, err, tc.wantErr)
					return
				}
				if tc.repoErr != nil {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
				assert.Equal(t, validTicketID, got.ID)
			})
		}
	})

	t.Run("GetTicketQRData status validation", func(t *testing.T) {
		env := newTicketTestEnv()
		env.ticketRepo.seed(&domain.Ticket{ID: validTicketID, UserID: ownerID, Status: domain.TicketStatusValid})
		env.ticketRepo.seed(&domain.Ticket{ID: usedTicketID, UserID: ownerID, Status: domain.TicketStatusUsed})

		got, err := env.uc.GetTicketQRData(ctx, ownerID, validTicketID)
		require.NoError(t, err)
		assert.Equal(t, validTicketID, got.ID)

		_, err = env.uc.GetTicketQRData(ctx, ownerID, usedTicketID)
		assert.ErrorIs(t, err, domain.ErrTicketNotValid)

		_, err = env.uc.GetTicketQRData(ctx, otherUserID, validTicketID)
		assert.ErrorIs(t, err, domain.ErrTicketNotFound)
	})
}

func TestTicketUsecase_GetTicketPDFData(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	ticketID := uuid.New()
	eventID := uuid.New()
	venueID := uuid.New()
	ttID := uuid.New()

	t.Run("physical event assembles full PDF metadata", func(t *testing.T) {
		env := newTicketTestEnv()
		env.ticketRepo.seed(&domain.Ticket{
			ID:              ticketID,
			UserID:          userID,
			EventID:         eventID,
			TicketTypeID:    &ttID,
			Status:          domain.TicketStatusValid,
			AdmissionNumber: 42,
			TicketCode:      "TKT-42",
		})
		env.eventRepo.byID[eventID] = &domain.Event{
			ID:        eventID,
			Title:     "  Go Conference 2026  ",
			EventType: domain.EventTypePhysical,
			VenueID:   &venueID,
		}
		env.userRepo.byID[userID] = &domain.User{
			ID:       userID,
			FullName: "  Adhithyan  ",
		}
		env.scheduleRepo.byEventID[eventID] = &domain.EventSchedule{
			EventID:   eventID,
			EventDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
			StartTime: time.Date(0, 1, 1, 18, 30, 0, 0, time.UTC),
		}
		env.venueRepo.byID[venueID] = &domain.Venue{
			ID:         venueID,
			Name:       "  Convention Center  ",
			Address:    "  MG Road ",
			City:       " Bengaluru ",
			State:      " Karnataka ",
			PostalCode: " 560001 ",
		}
		env.ttRepo.byID[ttID] = &domain.TicketType{ID: ttID, Name: " VIP Pass "}

		data, err := env.uc.GetTicketPDFData(ctx, userID, ticketID)
		require.NoError(t, err)
		assert.Equal(t, "Go Conference 2026", data.EventName)
		assert.Equal(t, "VIP Pass", data.TicketType)
		assert.Equal(t, "42", data.AdmissionNo)
		assert.Equal(t, "Adhithyan", data.CustomerName)
		assert.Equal(t, "Convention Center", data.VenueName)
		assert.Equal(t, "MG Road, Bengaluru, Karnataka, 560001", data.VenueAddress)
		assert.Equal(t, 18, data.EventDate.Hour())
		assert.Equal(t, 30, data.EventDate.Minute())
	})

	t.Run("online event skips venue lookup and uses defaults for missing optional records", func(t *testing.T) {
		env := newTicketTestEnv()
		env.ticketRepo.seed(&domain.Ticket{
			ID:         ticketID,
			UserID:     userID,
			EventID:    eventID,
			Status:     domain.TicketStatusValid,
			TicketCode: "CODE-99",
		})
		env.eventRepo.byID[eventID] = &domain.Event{
			ID:        eventID,
			Title:     "",
			EventType: domain.EventTypeOnline,
			VenueID:   &venueID,
		}

		data, err := env.uc.GetTicketPDFData(ctx, userID, ticketID)
		require.NoError(t, err)
		assert.Equal(t, 0, env.venueRepo.calls)
		assert.Equal(t, "EventHub Event", data.EventName)
		assert.Equal(t, "General Admission", data.TicketType)
		assert.Equal(t, "CODE-99", data.AdmissionNo)
		assert.Equal(t, "Valued Customer", data.CustomerName)
		assert.Empty(t, data.VenueName)
	})

	t.Run("error propagation for invalid status, missing event, and repo failures", func(t *testing.T) {
		env := newTicketTestEnv()
		env.ticketRepo.seed(&domain.Ticket{ID: ticketID, UserID: userID, EventID: eventID, Status: domain.TicketStatusCancelled})
		_, err := env.uc.GetTicketPDFData(ctx, userID, ticketID)
		assert.ErrorIs(t, err, domain.ErrTicketNotValid)

		env = newTicketTestEnv()
		env.ticketRepo.seed(&domain.Ticket{ID: ticketID, UserID: userID, EventID: eventID, Status: domain.TicketStatusValid})
		_, err = env.uc.GetTicketPDFData(ctx, userID, ticketID)
		assert.ErrorIs(t, err, domain.ErrEventNotFound)

		env.eventRepo.byID[eventID] = &domain.Event{ID: eventID, EventType: domain.EventTypePhysical, VenueID: &venueID}
		env.venueRepo.err = errors.New("venue db error")
		_, err = env.uc.GetTicketPDFData(ctx, userID, ticketID)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "venue db error")
	})
}
