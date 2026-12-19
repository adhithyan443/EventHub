package events

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/database"
	"github.com/adhithyan443/EventHub/backend/internal/repository"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateSeatLayout_PostgresIntegration(t *testing.T) {
	testDBURL := os.Getenv("TEST_DATABASE_URL")
	if testDBURL == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping PostgreSQL integration test")
	}

	db, err := database.Connect(testDBURL)
	require.NoError(t, err)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	txMgr := repository.NewTransactionManager(db, logger)
	uc := NewSeatLayoutUsecase(txMgr, logger)

	userID := uuid.New()
	orgID := uuid.New()
	categoryID := uuid.New()
	eventID := uuid.New()

	// Seed minimal user, organizer, category, draft seated event, and initial 8-column layout.
	// Clean up via t.Cleanup regardless of test outcome.
	t.Cleanup(func() {
		db.Exec("DELETE FROM events WHERE id = ?", eventID)
		db.Exec("DELETE FROM categories WHERE id = ?", categoryID)
		db.Exec("DELETE FROM organizers WHERE id = ?", orgID)
		db.Exec("DELETE FROM users WHERE id = ?", userID)
	})

	require.NoError(t, db.Exec(
		`INSERT INTO users (id, email, password_hash, full_name, role, status, email_verified, created_at, updated_at)
		 VALUES (?, ?, 'hash', 'Test Organizer', 'ORGANIZER', 'ACTIVE', true, NOW(), NOW())`,
		userID, "sl-test-"+userID.String()[:8]+"@example.com",
	).Error)

	require.NoError(t, db.Exec(
		`INSERT INTO organizers (id, user_id, business_name, status, created_at, updated_at)
		 VALUES (?, ?, 'Test Org', 'ACTIVE', NOW(), NOW())`,
		orgID, userID,
	).Error)

	require.NoError(t, db.Exec(
		`INSERT INTO categories (id, name, slug, is_active, created_at, updated_at)
		 VALUES (?, ?, ?, true, NOW(), NOW())`,
		categoryID, "Test Cat "+categoryID.String()[:8], "test-cat-"+categoryID.String()[:8],
	).Error)

	require.NoError(t, db.Exec(
		`INSERT INTO events (id, organizer_id, category_id, event_type, title, description, visibility, status, created_at, updated_at)
		 VALUES (?, ?, ?, 'PHYSICAL', 'Test Draft Event', 'Desc', 'PUBLIC', 'DRAFT', NOW(), NOW())`,
		eventID, orgID, categoryID,
	).Error)

	require.NoError(t, db.Exec(
		`INSERT INTO event_settings (id, event_id, seat_layout_type, booking_limit_per_user, sales_start_date, sales_end_date, created_at, updated_at)
		 VALUES (?, ?, 'SEATED', 5, ?, ?, NOW(), NOW())`,
		uuid.New(), eventID, time.Now().Format("2006-01-02"), time.Now().AddDate(0, 0, 7).Format("2006-01-02"),
	).Error)

	// Create initial 8-column layout (A..H, order_index 0..7)
	initialCols := make([]SeatColumnInput, 0, 8)
	for i := 0; i < 8; i++ {
		initialCols = append(initialCols, SeatColumnInput{
			Label:      GenerateDefaultAlphabeticLabel(i),
			OrderIndex: intPtr(i),
		})
	}
	created, err := uc.CreateSeatLayout(CreateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns:    initialCols,
		Sections: []SeatSectionInput{
			{
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows:  []SeatRowInput{{RowName: "A", Seats: 8}},
			},
		},
	})
	require.NoError(t, err)
	require.Len(t, created.Columns, 8)

	// 1. Reorder columns (swap A <-> B) and swap labels under real Postgres UNIQUE constraints
	c0 := created.Columns[0].ID
	c1 := created.Columns[1].ID
	reorderedCols := []UpdateSeatColumnInput{
		{ID: &c1, Label: "A", OrderIndex: intPtr(0)},
		{ID: &c0, Label: "B", OrderIndex: intPtr(1)},
	}
	for i := 2; i < len(created.Columns); i++ {
		cid := created.Columns[i].ID
		reorderedCols = append(reorderedCols, UpdateSeatColumnInput{
			ID:         &cid,
			Label:      created.Columns[i].Label,
			OrderIndex: intPtr(i),
		})
	}

	secID := created.Sections[0].ID
	rowID := created.Rows[0].ID
	updated1, err := uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns:    reorderedCols,
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows:  []UpdateSeatRowInput{{ID: &rowID, RowName: "A", Seats: 8}},
			},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, c1, updated1.Columns[0].ID)
	assert.Equal(t, "A", updated1.Columns[0].Label)
	assert.Equal(t, 0, updated1.Columns[0].OrderIndex)
	assert.Equal(t, c0, updated1.Columns[1].ID)
	assert.Equal(t, "B", updated1.Columns[1].Label)
	assert.Equal(t, 1, updated1.Columns[1].OrderIndex)

	// 2. Insert new column at order_index 0, shifting 0..7 -> 1..8
	shiftedCols := []UpdateSeatColumnInput{
		{ID: nil, Label: "X", OrderIndex: intPtr(0)},
	}
	for i, c := range updated1.Columns {
		cid := c.ID
		shiftedCols = append(shiftedCols, UpdateSeatColumnInput{
			ID:         &cid,
			Label:      c.Label,
			OrderIndex: intPtr(i + 1),
		})
	}
	updated2, err := uc.UpdateSeatLayout(context.Background(), UpdateSeatLayoutInput{
		UserID:     userID,
		EventID:    eventID,
		LayoutName: "Main Hall",
		Columns:    shiftedCols,
		Sections: []UpdateSeatSectionInput{
			{
				ID:    &secID,
				Name:  "VIP",
				Price: decimal.NewFromInt(500),
				Rows:  []UpdateSeatRowInput{{ID: &rowID, RowName: "A", Seats: 9}},
			},
		},
	})
	require.NoError(t, err)
	require.Len(t, updated2.Columns, 9)
	assert.Equal(t, "X", updated2.Columns[0].Label)
	assert.Equal(t, 0, updated2.Columns[0].OrderIndex)
}
