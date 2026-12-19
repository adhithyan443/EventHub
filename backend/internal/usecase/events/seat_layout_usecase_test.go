package events

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sort"
	"testing"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	errUniqueColOrder = errors.New("pq: duplicate key value violates unique constraint \"uq_seat_columns_layout_order\"")
	errUniqueColLabel = errors.New("pq: duplicate key value violates unique constraint \"uq_seat_columns_layout_label\"")
)

func intPtr(v int) *int {
	return &v
}

type slTestTxManager struct {
	repos *slTestTxRepos
}

func (m *slTestTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	// Snapshot columns/sections/rows/seats for rollback simulation
	colSnap := make(map[uuid.UUID]domain.SeatColumn, len(m.repos.colRepo.cols))
	for k, v := range m.repos.colRepo.cols {
		colSnap[k] = v
	}
	secSnap := make(map[uuid.UUID]domain.SeatSection, len(m.repos.secRepo.sections))
	for k, v := range m.repos.secRepo.sections {
		secSnap[k] = v
	}
	rowSnap := make(map[uuid.UUID]domain.SeatRow, len(m.repos.rowRepo.rows))
	for k, v := range m.repos.rowRepo.rows {
		rowSnap[k] = v
	}
	seatSnap := make(map[uuid.UUID]domain.Seat, len(m.repos.seatRepo.seats))
	for k, v := range m.repos.seatRepo.seats {
		seatSnap[k] = v
	}

	err := fn(m.repos)
	if err != nil {
		m.repos.colRepo.cols = colSnap
		m.repos.secRepo.sections = secSnap
		m.repos.rowRepo.rows = rowSnap
		m.repos.seatRepo.seats = seatSnap
	}
	return err
}

type slTestTxRepos struct {
	domain.TransactionRepositories
	orgRepo     *slTestOrganizerRepo
	eventRepo   *slTestEventRepo
	settingRepo *slTestSettingRepo
	layoutRepo  *slTestSeatLayoutRepo
	colRepo     *slTestSeatColumnRepo
	secRepo     *slTestSeatSectionRepo
	rowRepo     *slTestSeatRowRepo
	seatRepo    *slTestSeatRepo
}

func (r *slTestTxRepos) OrganizerRepository() domain.OrganizerRepository       { return r.orgRepo }
func (r *slTestTxRepos) EventRepository() domain.EventRepository               { return r.eventRepo }
func (r *slTestTxRepos) EventSettingRepository() domain.EventSettingRepository { return r.settingRepo }
func (r *slTestTxRepos) SeatLayoutRepository() domain.SeatLayoutRepository     { return r.layoutRepo }
func (r *slTestTxRepos) SeatColumnRepository() domain.SeatColumnRepository     { return r.colRepo }
func (r *slTestTxRepos) SeatSectionRepository() domain.SeatSectionRepository   { return r.secRepo }
func (r *slTestTxRepos) SeatRowRepository() domain.SeatRowRepository           { return r.rowRepo }
func (r *slTestTxRepos) SeatRepository() domain.SeatRepository                 { return r.seatRepo }

type slTestOrganizerRepo struct {
	domain.OrganizerRepository
	org *domain.Organizer
}

func (r *slTestOrganizerRepo) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	if r.org != nil && r.org.UserID == userID {
		cp := *r.org
		return &cp, nil
	}
	return nil, domain.ErrOrganizerNotFound
}

type slTestEventRepo struct {
	domain.EventRepository
	ev *domain.Event
}

func (r *slTestEventRepo) FindByIDForUpdate(id uuid.UUID) (*domain.Event, error) {
	if r.ev != nil && r.ev.ID == id {
		cp := *r.ev
		return &cp, nil
	}
	return nil, domain.ErrEventNotFound
}

type slTestSettingRepo struct {
	domain.EventSettingRepository
	setting *domain.EventSetting
}

func (r *slTestSettingRepo) FindByEventID(eventID uuid.UUID) (*domain.EventSetting, error) {
	if r.setting != nil && r.setting.EventID == eventID {
		cp := *r.setting
		return &cp, nil
	}
	return nil, errors.New("setting not found")
}

type slTestSeatLayoutRepo struct {
	domain.SeatLayoutRepository
	layout *domain.SeatLayout
}

func (r *slTestSeatLayoutRepo) Create(layout *domain.SeatLayout) error {
	cp := *layout
	r.layout = &cp
	return nil
}

func (r *slTestSeatLayoutRepo) Update(layout *domain.SeatLayout) error {
	cp := *layout
	r.layout = &cp
	return nil
}

func (r *slTestSeatLayoutRepo) FindByEventID(eventID uuid.UUID) (*domain.SeatLayout, error) {
	if r.layout != nil && r.layout.EventID == eventID {
		cp := *r.layout
		return &cp, nil
	}
	return nil, domain.ErrSeatLayoutNotFound
}

// slTestSeatColumnRepo enforces UNIQUE(seat_layout_id, order_index) and UNIQUE(seat_layout_id, label) per statement.
type slTestSeatColumnRepo struct {
	domain.SeatColumnRepository
	cols map[uuid.UUID]domain.SeatColumn
}

func (r *slTestSeatColumnRepo) checkUnique(col *domain.SeatColumn) error {
	for id, existing := range r.cols {
		if id == col.ID || existing.SeatLayoutID != col.SeatLayoutID {
			continue
		}
		if existing.OrderIndex == col.OrderIndex {
			return errUniqueColOrder
		}
		if existing.Label == col.Label {
			return errUniqueColLabel
		}
	}
	return nil
}

func (r *slTestSeatColumnRepo) Create(column *domain.SeatColumn) error {
	if err := r.checkUnique(column); err != nil {
		return err
	}
	r.cols[column.ID] = *column
	return nil
}

func (r *slTestSeatColumnRepo) Update(column *domain.SeatColumn) error {
	if _, ok := r.cols[column.ID]; !ok {
		return domain.ErrSeatColumnNotFound
	}
	if err := r.checkUnique(column); err != nil {
		return err
	}
	r.cols[column.ID] = *column
	return nil
}

func (r *slTestSeatColumnRepo) Delete(id uuid.UUID) error {
	delete(r.cols, id)
	return nil
}

func (r *slTestSeatColumnRepo) FindBySeatLayoutID(layoutID uuid.UUID) ([]domain.SeatColumn, error) {
	var out []domain.SeatColumn
	for _, c := range r.cols {
		if c.SeatLayoutID == layoutID {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].OrderIndex < out[j].OrderIndex
	})
	return out, nil
}

type slTestSeatSectionRepo struct {
	domain.SeatSectionRepository
	sections map[uuid.UUID]domain.SeatSection
}

func (r *slTestSeatSectionRepo) Create(section *domain.SeatSection) error {
	r.sections[section.ID] = *section
	return nil
}

func (r *slTestSeatSectionRepo) Update(section *domain.SeatSection) error {
	r.sections[section.ID] = *section
	return nil
}

func (r *slTestSeatSectionRepo) Delete(id uuid.UUID) error {
	delete(r.sections, id)
	return nil
}

func (r *slTestSeatSectionRepo) FindBySeatLayoutID(layoutID uuid.UUID) ([]domain.SeatSection, error) {
	var out []domain.SeatSection
	for _, s := range r.sections {
		if s.SeatLayoutID == layoutID {
			out = append(out, s)
		}
	}
	return out, nil
}

type slTestSeatRowRepo struct {
	domain.SeatRowRepository
	rows map[uuid.UUID]domain.SeatRow
}

func (r *slTestSeatRowRepo) Create(row *domain.SeatRow) error {
	r.rows[row.ID] = *row
	return nil
}

func (r *slTestSeatRowRepo) Update(row *domain.SeatRow) error {
	r.rows[row.ID] = *row
	return nil
}

func (r *slTestSeatRowRepo) Delete(id uuid.UUID) error {
	delete(r.rows, id)
	return nil
}

func (r *slTestSeatRowRepo) FindBySectionID(sectionID uuid.UUID) ([]domain.SeatRow, error) {
	var out []domain.SeatRow
	for _, row := range r.rows {
		if row.SectionID == sectionID {
			out = append(out, row)
		}
	}
	return out, nil
}

type slTestSeatRepo struct {
	domain.SeatRepository
	seats map[uuid.UUID]domain.Seat
}

func (r *slTestSeatRepo) Create(seat *domain.Seat) error {
	r.seats[seat.ID] = *seat
	return nil
}

func (r *slTestSeatRepo) Update(seat *domain.Seat) error {
	r.seats[seat.ID] = *seat
	return nil
}

func (r *slTestSeatRepo) Delete(id uuid.UUID) error {
	delete(r.seats, id)
	return nil
}

func (r *slTestSeatRepo) DeleteByRowID(rowID uuid.UUID) error {
	for id, s := range r.seats {
		if s.RowID == rowID {
			delete(r.seats, id)
		}
	}
	return nil
}

func (r *slTestSeatRepo) FindByRowID(rowID uuid.UUID) ([]domain.Seat, error) {
	var out []domain.Seat
	for _, s := range r.seats {
		if s.RowID == rowID {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SeatNumber < out[j].SeatNumber
	})
	return out, nil
}

func (r *slTestSeatRepo) FindByColumnID(ctx context.Context, columnID uuid.UUID) ([]domain.Seat, error) {
	var out []domain.Seat
	for _, s := range r.seats {
		if s.ColumnID != nil && *s.ColumnID == columnID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (r *slTestSeatRepo) CountBookedByLayoutID(layoutID uuid.UUID) (int64, error) {
	return 0, nil
}

func (r *slTestSeatRepo) CountBookedOrReservedByColumnID(ctx context.Context, columnID uuid.UUID) (int64, error) {
	return 0, nil
}

func (r *slTestSeatRepo) CountBookedOrReservedBySeatIDs(ctx context.Context, seatIDs []uuid.UUID) (int64, error) {
	return 0, nil
}

func newSeatLayoutTestFixture() (*SeatLayoutUsecase, *slTestTxRepos, uuid.UUID, uuid.UUID, uuid.UUID) {
	userID := uuid.New()
	orgID := uuid.New()
	eventID := uuid.New()
	layoutID := uuid.New()

	repos := &slTestTxRepos{
		orgRepo: &slTestOrganizerRepo{
			org: &domain.Organizer{ID: orgID, UserID: userID, Status: "ACTIVE"},
		},
		eventRepo: &slTestEventRepo{
			ev: &domain.Event{
				ID:          eventID,
				OrganizerID: orgID,
				Status:      domain.EventStatusDraft,
				EventType:   domain.EventTypePhysical,
			},
		},
		settingRepo: &slTestSettingRepo{
			setting: &domain.EventSetting{
				EventID:        eventID,
				SeatLayoutType: SeatLayoutTypeSeated,
			},
		},
		layoutRepo: &slTestSeatLayoutRepo{
			layout: &domain.SeatLayout{
				ID:         layoutID,
				EventID:    eventID,
				LayoutName: "Main Hall",
			},
		},
		colRepo:  &slTestSeatColumnRepo{cols: make(map[uuid.UUID]domain.SeatColumn)},
		secRepo:  &slTestSeatSectionRepo{sections: make(map[uuid.UUID]domain.SeatSection)},
		rowRepo:  &slTestSeatRowRepo{rows: make(map[uuid.UUID]domain.SeatRow)},
		seatRepo: &slTestSeatRepo{seats: make(map[uuid.UUID]domain.Seat)},
	}

	txMgr := &slTestTxManager{repos: repos}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	uc := NewSeatLayoutUsecase(txMgr, logger)

	return uc, repos, userID, eventID, layoutID
}

func seedEightColumnDraftLayout(repos *slTestTxRepos, layoutID uuid.UUID) ([]domain.SeatColumn, uuid.UUID, uuid.UUID) {
	cols := make([]domain.SeatColumn, 0, 8)
	for i := 0; i < 8; i++ {
		c := domain.SeatColumn{
			ID:           uuid.New(),
			SeatLayoutID: layoutID,
			Label:        GenerateDefaultAlphabeticLabel(i),
			OrderIndex:   i,
		}
		repos.colRepo.cols[c.ID] = c
		cols = append(cols, c)
	}

	secID := uuid.New()
	repos.secRepo.sections[secID] = domain.SeatSection{
		ID:           secID,
		SeatLayoutID: layoutID,
		Name:         "VIP",
		Price:        decimal.NewFromInt(500),
	}

	rowID := uuid.New()
	repos.rowRepo.rows[rowID] = domain.SeatRow{
		ID:        rowID,
		SectionID: secID,
		RowName:   "A",
	}

	for i := 0; i < 8; i++ {
		colID := cols[i].ID
		s := domain.Seat{
			ID:         uuid.New(),
			RowID:      rowID,
			ColumnID:   &colID,
			GridCol:    i,
			SeatNumber: i + 1,
			Status:     domain.SeatStatusAvailable,
		}
		repos.seatRepo.seats[s.ID] = s
	}

	return cols, secID, rowID
}

func TestUpdateSeatLayout_PreservesZeroBasedOrderIndex(t *testing.T) {
	uc, repos, userID, eventID, layoutID := newSeatLayoutTestFixture()
	cols, secID, rowID := seedEightColumnDraftLayout(repos, layoutID)

	colInputs := make([]UpdateSeatColumnInput, 0, len(cols))
	seatInputs := make([]UpdateSeatItemInput, 0, len(cols))
	for i, c := range cols {
		colID := c.ID
		colInputs = append(colInputs, UpdateSeatColumnInput{
			ID:         &colID,
			Label:      c.Label,
			OrderIndex: intPtr(i),
		})
		seatInputs = append(seatInputs, UpdateSeatItemInput{
			ColumnID:   &colID,
			GridCol:    i,
			SeatNumber: i + 1,
			Status:     domain.SeatStatusAvailable,
		})
	}

	out, err := uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall Updated",
		Columns:    colInputs,
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(600),
				Rows: []UpdateSeatRowInput{
					{
						ID:        &rowID,
						RowName:   "A",
						Seats:     8,
						SeatItems: seatInputs,
					},
				},
			},
		},
	})

	require.NoError(t, err)
	require.Len(t, out.Columns, 8)
	for i, c := range out.Columns {
		assert.Equal(t, i, c.OrderIndex)
		assert.Equal(t, GenerateDefaultAlphabeticLabel(i), c.Label)
	}
}

func TestUpdateSeatLayout_ReorderAndSwapLabelsWithoutUniqueViolation(t *testing.T) {
	uc, repos, userID, eventID, layoutID := newSeatLayoutTestFixture()
	cols, secID, rowID := seedEightColumnDraftLayout(repos, layoutID)

	// Swap column 0 (A) and column 1 (B), and swap their labels
	col0ID := cols[0].ID
	col1ID := cols[1].ID

	colInputs := []UpdateSeatColumnInput{
		{ID: &col1ID, Label: "A", OrderIndex: intPtr(0)},
		{ID: &col0ID, Label: "B", OrderIndex: intPtr(1)},
	}
	for i := 2; i < len(cols); i++ {
		cID := cols[i].ID
		colInputs = append(colInputs, UpdateSeatColumnInput{
			ID:         &cID,
			Label:      cols[i].Label,
			OrderIndex: intPtr(i),
		})
	}

	out, err := uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns:    colInputs,
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows: []UpdateSeatRowInput{
					{ID: &rowID, RowName: "A", Seats: 8},
				},
			},
		},
	})

	require.NoError(t, err)
	require.Len(t, out.Columns, 8)
	assert.Equal(t, col1ID, out.Columns[0].ID)
	assert.Equal(t, "A", out.Columns[0].Label)
	assert.Equal(t, 0, out.Columns[0].OrderIndex)
	assert.Equal(t, col0ID, out.Columns[1].ID)
	assert.Equal(t, "B", out.Columns[1].Label)
	assert.Equal(t, 1, out.Columns[1].OrderIndex)
}

func TestUpdateSeatLayout_InsertColumnAtZeroAndRegenerate(t *testing.T) {
	uc, repos, userID, eventID, layoutID := newSeatLayoutTestFixture()
	cols, secID, rowID := seedEightColumnDraftLayout(repos, layoutID)

	// Insert new column "X" at order_index 0, shifting existing 8 columns to 1..8
	colInputs := []UpdateSeatColumnInput{
		{ID: nil, Label: "X", OrderIndex: intPtr(0)},
	}
	for i, c := range cols {
		cID := c.ID
		colInputs = append(colInputs, UpdateSeatColumnInput{
			ID:         &cID,
			Label:      c.Label,
			OrderIndex: intPtr(i + 1),
		})
	}

	out, err := uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns:    colInputs,
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows: []UpdateSeatRowInput{
					{ID: &rowID, RowName: "A", Seats: 9},
				},
			},
		},
	})

	require.NoError(t, err)
	require.Len(t, out.Columns, 9)
	assert.Equal(t, "X", out.Columns[0].Label)
	assert.Equal(t, 0, out.Columns[0].OrderIndex)
	assert.Equal(t, "A", out.Columns[1].Label)
	assert.Equal(t, 1, out.Columns[1].OrderIndex)

	// Now regenerate columns completely (nil IDs)
	regenCols := make([]UpdateSeatColumnInput, 0, 4)
	regenSeats := make([]UpdateSeatItemInput, 0, 4)
	for i := 0; i < 4; i++ {
		regenCols = append(regenCols, UpdateSeatColumnInput{
			ID:         nil,
			Label:      GenerateDefaultAlphabeticLabel(i),
			OrderIndex: intPtr(i),
		})
		regenSeats = append(regenSeats, UpdateSeatItemInput{
			GridCol:    i,
			SeatNumber: i + 1,
			Status:     domain.SeatStatusAvailable,
		})
	}

	out2, err := uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns:    regenCols,
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows: []UpdateSeatRowInput{
					{ID: &rowID, RowName: "A", Seats: 4, SeatItems: regenSeats},
				},
			},
		},
	})

	require.NoError(t, err)
	require.Len(t, out2.Columns, 4)
	require.Len(t, out2.Seats, 4)
	for i, s := range out2.Seats {
		require.NotNil(t, s.ColumnID)
		assert.Equal(t, out2.Columns[i].ID, *s.ColumnID)
	}
}

func TestUpdateSeatLayout_OrderIndexMissingVsExplicitZeroConflict(t *testing.T) {
	uc, repos, userID, eventID, layoutID := newSeatLayoutTestFixture()
	cols, secID, rowID := seedEightColumnDraftLayout(repos, layoutID)

	// Col 0 has nil OrderIndex (resolves to 0), Col 1 has explicit 0 -> must fail ErrSeatColumnDuplicateOrder
	c0ID := cols[0].ID
	c1ID := cols[1].ID
	_, err := uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns: []UpdateSeatColumnInput{
			{ID: &c0ID, Label: "A", OrderIndex: nil},
			{ID: &c1ID, Label: "B", OrderIndex: intPtr(0)},
		},
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows: []UpdateSeatRowInput{
					{ID: &rowID, RowName: "A", Seats: 2},
				},
			},
		},
	})

	require.ErrorIs(t, err, ErrSeatColumnDuplicateOrder)
}

func TestUpdateSeatLayout_InvalidSeatColumnIDAndUnknownColumnIDRollback(t *testing.T) {
	uc, repos, userID, eventID, layoutID := newSeatLayoutTestFixture()
	cols, secID, rowID := seedEightColumnDraftLayout(repos, layoutID)

	// 1. Unknown column ID in Columns -> ErrSeatLayoutDuplicateID
	unknownColID := uuid.New()
	_, err := uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns: []UpdateSeatColumnInput{
			{ID: &unknownColID, Label: "A", OrderIndex: intPtr(0)},
		},
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows: []UpdateSeatRowInput{
					{ID: &rowID, RowName: "A", Seats: 1},
				},
			},
		},
	})
	require.ErrorIs(t, err, ErrSeatLayoutDuplicateID)
	assert.Len(t, repos.colRepo.cols, 8, "rollback should preserve original 8 columns")

	// 2. Seat item referencing a ColumnID not in the layout -> ErrInvalidSeatColumn + rollback
	c0ID := cols[0].ID
	_, err = uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns: []UpdateSeatColumnInput{
			{ID: &c0ID, Label: "A", OrderIndex: intPtr(0)},
		},
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows: []UpdateSeatRowInput{
					{
						ID:      &rowID,
						RowName: "A",
						Seats:   1,
						SeatItems: []UpdateSeatItemInput{
							{ColumnID: &unknownColID, GridCol: 0, SeatNumber: 1, Status: domain.SeatStatusAvailable},
						},
					},
				},
			},
		},
	})
	require.ErrorIs(t, err, ErrInvalidSeatColumn)
	assert.Len(t, repos.colRepo.cols, 8, "rollback should preserve original 8 columns")
}
