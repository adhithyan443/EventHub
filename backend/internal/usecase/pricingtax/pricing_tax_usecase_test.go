package pricingtax

import (
	"context"
	"errors"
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

type mockPricingTaxRepo struct {
	configs      map[uuid.UUID]*domain.PricingTaxConfiguration
	timeline     []domain.PricingTaxConfiguration
	latest       *domain.PricingTaxConfiguration
	active       *domain.PricingTaxConfiguration
	history      []domain.PricingTaxConfiguration
	historyTotal int64

	findActiveErr  error
	findByIDErr    error
	findLatestErr  error
	findTimeErr    error
	findHistoryErr error
	createErr      error
	updateErr      error
	lockErr        error

	updated []*domain.PricingTaxConfiguration
	created []*domain.PricingTaxConfiguration
}

func newMockPricingTaxRepo() *mockPricingTaxRepo {
	return &mockPricingTaxRepo{
		configs: make(map[uuid.UUID]*domain.PricingTaxConfiguration),
	}
}

func (m *mockPricingTaxRepo) seedTimeline(cfgs ...domain.PricingTaxConfiguration) {
	m.timeline = cfgs
	for i := range cfgs {
		cp := cfgs[i]
		m.configs[cp.ID] = &cp
		if m.latest == nil || cp.Version > m.latest.Version {
			latestCp := cp
			m.latest = &latestCp
		}
		if m.active == nil && cp.Status == domain.PricingTaxStatusActive {
			activeCp := cp
			m.active = &activeCp
		}
	}
}

func (m *mockPricingTaxRepo) FindActiveAt(ctx context.Context, t time.Time) (*domain.PricingTaxConfiguration, error) {
	if m.findActiveErr != nil {
		return nil, m.findActiveErr
	}
	if m.active == nil {
		return nil, domain.ErrPricingConfigurationUnavailable
	}
	cp := *m.active
	return &cp, nil
}

func (m *mockPricingTaxRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.PricingTaxConfiguration, error) {
	if m.findByIDErr != nil {
		return nil, m.findByIDErr
	}
	c, ok := m.configs[id]
	if !ok {
		return nil, domain.ErrScheduledConfigurationNotFound
	}
	cp := *c
	return &cp, nil
}

func (m *mockPricingTaxRepo) FindLatest(ctx context.Context) (*domain.PricingTaxConfiguration, error) {
	if m.findLatestErr != nil {
		return nil, m.findLatestErr
	}
	if m.latest == nil {
		return nil, domain.ErrPricingConfigurationUnavailable
	}
	cp := *m.latest
	return &cp, nil
}

func (m *mockPricingTaxRepo) FindTimeline(ctx context.Context, asOf time.Time) ([]domain.PricingTaxConfiguration, error) {
	if m.findTimeErr != nil {
		return nil, m.findTimeErr
	}
	out := make([]domain.PricingTaxConfiguration, len(m.timeline))
	copy(out, m.timeline)
	return out, nil
}

func (m *mockPricingTaxRepo) FindHistory(ctx context.Context, page, limit int, asOf time.Time) ([]domain.PricingTaxConfiguration, int64, error) {
	if m.findHistoryErr != nil {
		return nil, 0, m.findHistoryErr
	}
	return m.history, m.historyTotal, nil
}

func (m *mockPricingTaxRepo) Create(ctx context.Context, config *domain.PricingTaxConfiguration) error {
	if m.createErr != nil {
		return m.createErr
	}
	cp := *config
	m.configs[cp.ID] = &cp
	m.created = append(m.created, &cp)
	return nil
}

func (m *mockPricingTaxRepo) Update(ctx context.Context, config *domain.PricingTaxConfiguration) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	cp := *config
	m.configs[cp.ID] = &cp
	m.updated = append(m.updated, &cp)
	return nil
}

func (m *mockPricingTaxRepo) AcquireAdvisoryLock(ctx context.Context) error {
	return m.lockErr
}

type mockPricingTxRepos struct {
	domain.TransactionRepositories
	repo domain.PricingTaxConfigurationRepository
}

func (m *mockPricingTxRepos) PricingTaxConfigurationRepository() domain.PricingTaxConfigurationRepository {
	return m.repo
}

type mockPricingTxManager struct {
	repos *mockPricingTxRepos
	txErr error
}

func (m *mockPricingTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	if m.txErr != nil {
		return m.txErr
	}
	return fn(m.repos)
}

func newPricingTaxTestEnv() (*PricingTaxUsecase, *mockPricingTaxRepo, *mockPricingTxManager) {
	repo := newMockPricingTaxRepo()
	txRepos := &mockPricingTxRepos{repo: repo}
	txMgr := &mockPricingTxManager{repos: txRepos}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	uc := NewPricingTaxUsecase(txMgr, logger)
	return uc, repo, txMgr
}

func ptrStr(s string) *string { return &s }

func TestPricingTaxUsecase_Queries(t *testing.T) {
	ctx := context.Background()

	t.Run("GetActiveConfiguration returns active config or propagates error", func(t *testing.T) {
		uc, repo, _ := newPricingTaxTestEnv()
		_, err := uc.GetActiveConfiguration(ctx)
		assert.ErrorIs(t, err, domain.ErrPricingConfigurationUnavailable)

		activeID := uuid.New()
		repo.seedTimeline(domain.PricingTaxConfiguration{
			ID:     activeID,
			Status: domain.PricingTaxStatusActive,
		})
		got, err := uc.GetActiveConfiguration(ctx, time.Now())
		require.NoError(t, err)
		assert.Equal(t, activeID, got.ID)
	})

	t.Run("GetTimeline and GetHistory return records and propagate errors", func(t *testing.T) {
		uc, repo, _ := newPricingTaxTestEnv()
		repo.seedTimeline(domain.PricingTaxConfiguration{ID: uuid.New(), Version: 1, Status: domain.PricingTaxStatusActive})
		repo.history = repo.timeline
		repo.historyTotal = 1

		tl, err := uc.GetTimeline(ctx)
		require.NoError(t, err)
		assert.Len(t, tl, 1)

		hist, total, err := uc.GetHistory(ctx, 1, 10)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		assert.Len(t, hist, 1)

		repo.findTimeErr = errors.New("timeline db error")
		_, err = uc.GetTimeline(ctx)
		require.Error(t, err)

		repo.findHistoryErr = errors.New("history db error")
		_, _, err = uc.GetHistory(ctx, 1, 10)
		require.Error(t, err)
	})
}

func TestPricingTaxUsecase_PublishImmediate(t *testing.T) {
	ctx := context.Background()
	adminID := uuid.New()

	validReq := func() PublishRequest {
		return PublishRequest{
			ExpectedBaseVersion:      1,
			PlatformFeeEnabled:       true,
			PlatformFeePercent:       decimal.NewFromInt(5),
			TaxEnabled:               true,
			TaxPercent:               decimal.NewFromInt(18),
			TaxBasis:                 domain.TaxBasisPlatformFeeOnly,
			TaxRulesValidated:        true,
			TaxLegalSignoffReference: ptrStr("LEGAL-2026-01"),
			FreeTicketExempt:         true,
			ChangeReason:             "Q4 fee adjustment",
			AdminUserID:              adminID,
		}
	}

	t.Run("validation errors", func(t *testing.T) {
		tests := []struct {
			name    string
			mutate  func(*PublishRequest)
			wantErr error
		}{
			{
				name:    "negative platform fee percent",
				mutate:  func(r *PublishRequest) { r.PlatformFeePercent = decimal.NewFromInt(-1) },
				wantErr: domain.ErrInvalidPricingConfiguration,
			},
			{
				name:    "platform fee percent over 100",
				mutate:  func(r *PublishRequest) { r.PlatformFeePercent = decimal.NewFromInt(101) },
				wantErr: domain.ErrInvalidPricingConfiguration,
			},
			{
				name:    "negative tax percent",
				mutate:  func(r *PublishRequest) { r.TaxPercent = decimal.RequireFromString("-0.5") },
				wantErr: domain.ErrInvalidPricingConfiguration,
			},
			{
				name:    "tax enabled without validation returns ErrTaxBasisUnvalidated",
				mutate:  func(r *PublishRequest) { r.TaxRulesValidated = false },
				wantErr: domain.ErrTaxBasisUnvalidated,
			},
			{
				name:    "tax enabled without legal signoff reference returns ErrTaxBasisUnvalidated",
				mutate:  func(r *PublishRequest) { r.TaxLegalSignoffReference = ptrStr("  ") },
				wantErr: domain.ErrTaxBasisUnvalidated,
			},
			{
				name:    "tax enabled with unsupported basis returns ErrTaxBasisUnvalidated",
				mutate:  func(r *PublishRequest) { r.TaxBasis = "INVALID_BASIS" },
				wantErr: domain.ErrTaxBasisUnvalidated,
			},
			{
				name:    "empty change reason returns ErrInvalidPricingConfiguration",
				mutate:  func(r *PublishRequest) { r.ChangeReason = "  " },
				wantErr: domain.ErrInvalidPricingConfiguration,
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				uc, _, _ := newPricingTaxTestEnv()
				req := validReq()
				tc.mutate(&req)
				_, err := uc.PublishImmediate(ctx, req)
				require.ErrorIs(t, err, tc.wantErr)
			})
		}
	})

	t.Run("concurrent modification returns ErrConcurrentConfigurationModification", func(t *testing.T) {
		uc, repo, _ := newPricingTaxTestEnv()
		repo.seedTimeline(domain.PricingTaxConfiguration{
			ID:            uuid.New(),
			Version:       2,
			Status:        domain.PricingTaxStatusActive,
			EffectiveFrom: time.Now().UTC().Add(-time.Hour),
		})

		_, err := uc.PublishImmediate(ctx, validReq())
		require.ErrorIs(t, err, domain.ErrConcurrentConfigurationModification)
	})

	t.Run("preserves future schedule by bounding new active EffectiveTo", func(t *testing.T) {
		uc, repo, _ := newPricingTaxTestEnv()
		now := time.Now().UTC()
		futureStart := now.Add(24 * time.Hour)
		repo.seedTimeline(
			domain.PricingTaxConfiguration{
				ID:            uuid.New(),
				Version:       1,
				Status:        domain.PricingTaxStatusActive,
				EffectiveFrom: now.Add(-2 * time.Hour),
				EffectiveTo:   &futureStart,
			},
			domain.PricingTaxConfiguration{
				ID:            uuid.New(),
				Version:       2,
				Status:        domain.PricingTaxStatusScheduled,
				EffectiveFrom: futureStart,
			},
		)

		req := validReq()
		req.ExpectedBaseVersion = 2
		req.ReplaceFutureSchedules = false

		created, err := uc.PublishImmediate(ctx, req)
		require.NoError(t, err)
		assert.Equal(t, 3, created.Version)
		assert.Equal(t, domain.PricingTaxStatusActive, created.Status)
		require.NotNil(t, created.EffectiveTo)
		assert.True(t, created.EffectiveTo.Equal(futureStart))
		assert.Len(t, repo.updated, 1)
		assert.Equal(t, domain.PricingTaxStatusSuperseded, repo.updated[0].Status)
	})

	t.Run("replaces future schedules when ReplaceFutureSchedules is true", func(t *testing.T) {
		uc, repo, _ := newPricingTaxTestEnv()
		now := time.Now().UTC()
		futureStart := now.Add(24 * time.Hour)
		repo.seedTimeline(
			domain.PricingTaxConfiguration{
				ID:            uuid.New(),
				Version:       1,
				Status:        domain.PricingTaxStatusActive,
				EffectiveFrom: now.Add(-2 * time.Hour),
				EffectiveTo:   &futureStart,
			},
			domain.PricingTaxConfiguration{
				ID:            uuid.New(),
				Version:       2,
				Status:        domain.PricingTaxStatusScheduled,
				EffectiveFrom: futureStart,
			},
		)

		req := validReq()
		req.ExpectedBaseVersion = 2
		req.ReplaceFutureSchedules = true

		created, err := uc.PublishImmediate(ctx, req)
		require.NoError(t, err)
		assert.Equal(t, 3, created.Version)
		assert.Nil(t, created.EffectiveTo)
		require.Len(t, repo.updated, 2)
		assert.Equal(t, domain.PricingTaxStatusCancelled, repo.updated[0].Status)
		assert.Equal(t, domain.PricingTaxStatusSuperseded, repo.updated[1].Status)
	})
}

func TestPricingTaxUsecase_ScheduleAndCancel(t *testing.T) {
	ctx := context.Background()
	adminID := uuid.New()

	t.Run("ScheduleFuture rejects non-future EffectiveFrom", func(t *testing.T) {
		uc, _, _ := newPricingTaxTestEnv()
		_, err := uc.ScheduleFuture(ctx, ScheduleRequest{
			EffectiveFrom: time.Now().UTC().Add(-1 * time.Minute),
			ChangeReason:  "Past date",
		})
		require.ErrorIs(t, err, domain.ErrInvalidEffectiveDate)
	})

	t.Run("ScheduleFuture caps spanning predecessor and creates SCHEDULED config", func(t *testing.T) {
		uc, repo, _ := newPricingTaxTestEnv()
		now := time.Now().UTC()
		repo.seedTimeline(domain.PricingTaxConfiguration{
			ID:            uuid.New(),
			Version:       1,
			Status:        domain.PricingTaxStatusActive,
			EffectiveFrom: now.Add(-1 * time.Hour),
		})

		targetStart := now.Add(48 * time.Hour)
		created, err := uc.ScheduleFuture(ctx, ScheduleRequest{
			ExpectedBaseVersion: 1,
			PlatformFeeEnabled:  true,
			PlatformFeePercent:  decimal.NewFromInt(4),
			TaxEnabled:          false,
			EffectiveFrom:       targetStart,
			ChangeReason:        "Holiday promo rate",
			AdminUserID:         adminID,
		})
		require.NoError(t, err)
		assert.Equal(t, 2, created.Version)
		assert.Equal(t, domain.PricingTaxStatusScheduled, created.Status)
		require.Len(t, repo.updated, 1)
		require.NotNil(t, repo.updated[0].EffectiveTo)
		assert.True(t, repo.updated[0].EffectiveTo.Equal(targetStart))
	})

	t.Run("CancelScheduled restores predecessor EffectiveTo and marks target CANCELLED", func(t *testing.T) {
		uc, repo, _ := newPricingTaxTestEnv()
		now := time.Now().UTC()
		schedStart := now.Add(24 * time.Hour)
		schedEnd := now.Add(72 * time.Hour)
		predID := uuid.New()
		schedID := uuid.New()

		repo.seedTimeline(
			domain.PricingTaxConfiguration{
				ID:            predID,
				Version:       1,
				Status:        domain.PricingTaxStatusActive,
				EffectiveFrom: now.Add(-1 * time.Hour),
				EffectiveTo:   &schedStart,
			},
			domain.PricingTaxConfiguration{
				ID:            schedID,
				Version:       2,
				Status:        domain.PricingTaxStatusScheduled,
				EffectiveFrom: schedStart,
				EffectiveTo:   &schedEnd,
			},
		)

		err := uc.CancelScheduled(ctx, schedID, adminID, "No longer needed", 2)
		require.NoError(t, err)
		require.Len(t, repo.updated, 2)
		assert.True(t, repo.updated[0].EffectiveTo.Equal(schedEnd))
		assert.Equal(t, domain.PricingTaxStatusCancelled, repo.updated[1].Status)
	})

	t.Run("CancelScheduled rejects cancelling an active configuration", func(t *testing.T) {
		uc, repo, _ := newPricingTaxTestEnv()
		now := time.Now().UTC()
		activeID := uuid.New()
		repo.seedTimeline(domain.PricingTaxConfiguration{
			ID:            activeID,
			Version:       1,
			Status:        domain.PricingTaxStatusActive,
			EffectiveFrom: now.Add(-1 * time.Hour),
		})

		err := uc.CancelScheduled(ctx, activeID, adminID, "Try cancel active", 1)
		require.ErrorIs(t, err, domain.ErrCannotCancelActiveConfiguration)
	})
}
