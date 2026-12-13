package user

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockAdminUserRepo struct {
	byID       map[uuid.UUID]*domain.User
	listResult *domain.UserList
	listErr    error
	findIDErr  error
	updateErr  error
	lastFilter domain.UserListFilter
}

func newMockAdminUserRepo() *mockAdminUserRepo {
	return &mockAdminUserRepo{
		byID: make(map[uuid.UUID]*domain.User),
	}
}

func (m *mockAdminUserRepo) seed(u *domain.User) {
	cp := *u
	m.byID[cp.ID] = &cp
}

func (m *mockAdminUserRepo) Create(user *domain.User) error {
	m.seed(user)
	return nil
}

func (m *mockAdminUserRepo) FindByID(id uuid.UUID) (*domain.User, error) {
	if m.findIDErr != nil {
		return nil, m.findIDErr
	}
	u, ok := m.byID[id]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

func (m *mockAdminUserRepo) FindByEmail(email string) (*domain.User, error) {
	return nil, domain.ErrUserNotFound
}

func (m *mockAdminUserRepo) FindByPhone(phone string) (*domain.User, error) {
	return nil, domain.ErrUserNotFound
}

func (m *mockAdminUserRepo) Update(user *domain.User) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.seed(user)
	return nil
}

func (m *mockAdminUserRepo) List(filter domain.UserListFilter) (*domain.UserList, error) {
	m.lastFilter = filter
	if m.listErr != nil {
		return nil, m.listErr
	}
	if m.listResult != nil {
		return m.listResult, nil
	}
	return &domain.UserList{
		Users: []*domain.User{},
		Page:  filter.Page,
		Limit: filter.Limit,
	}, nil
}

type mockAdminRefreshTokenRepo struct {
	domain.RefreshTokenRepository
	revokedUserIDs []uuid.UUID
	revokeAllErr   error
}

func (m *mockAdminRefreshTokenRepo) RevokeAllByUserID(userID uuid.UUID) error {
	if m.revokeAllErr != nil {
		return m.revokeAllErr
	}
	m.revokedUserIDs = append(m.revokedUserIDs, userID)
	return nil
}

type mockAdminUserTxRepos struct {
	domain.TransactionRepositories
	userRepo    domain.UserRepository
	refreshRepo domain.RefreshTokenRepository
}

func (m *mockAdminUserTxRepos) UserRepository() domain.UserRepository {
	return m.userRepo
}

func (m *mockAdminUserTxRepos) RefreshTokenRepository() domain.RefreshTokenRepository {
	return m.refreshRepo
}

type mockAdminUserTxManager struct {
	repos *mockAdminUserTxRepos
	txErr error
}

func (m *mockAdminUserTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	if m.txErr != nil {
		return m.txErr
	}
	return fn(m.repos)
}

func newAdminUserTestEnv(withTx bool) (*AdminUserUsecase, *mockAdminUserRepo, *mockAdminRefreshTokenRepo, *mockAdminUserTxManager) {
	userRepo := newMockAdminUserRepo()
	refreshRepo := &mockAdminRefreshTokenRepo{}
	txRepos := &mockAdminUserTxRepos{userRepo: userRepo, refreshRepo: refreshRepo}
	txMgr := &mockAdminUserTxManager{repos: txRepos}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	var tm domain.TransactionManager
	if withTx {
		tm = txMgr
	}
	uc := NewAdminUserUsecase(userRepo, refreshRepo, tm, logger)
	return uc, userRepo, refreshRepo, txMgr
}

func assertAppErrCode(t *testing.T, err error, wantCode string) {
	t.Helper()
	var appErr *appErrors.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, wantCode, appErr.Code)
}

func TestAdminUserUsecase_ListUsers(t *testing.T) {
	now := time.Now().UTC()
	u1 := &domain.User{
		ID:        uuid.New(),
		FullName:  "Alice Customer",
		Email:     "alice@example.com",
		Phone:     "9876543210",
		Role:      "CUSTOMER",
		Status:    "ACTIVE",
		CreatedAt: now,
	}

	tests := []struct {
		name       string
		page       int
		limit      int
		search     string
		role       string
		status     string
		setup      func(r *mockAdminUserRepo)
		wantErrSub string
		check      func(t *testing.T, r *mockAdminUserRepo, res *AdminUserListResponse)
	}{
		{
			name:   "successful listing with combined normalized filters",
			page:   2,
			limit:  25,
			search: "  alice  ",
			role:   " customer ",
			status: " active ",
			setup: func(r *mockAdminUserRepo) {
				r.listResult = &domain.UserList{
					Users: []*domain.User{u1},
					Total: 1,
					Page:  2,
					Limit: 25,
					RoleCounts: domain.UserRoleCounts{
						Total:      10,
						Customers:  7,
						Organizers: 2,
						Admins:     1,
					},
				}
			},
			check: func(t *testing.T, r *mockAdminUserRepo, res *AdminUserListResponse) {
				assert.Equal(t, "alice", r.lastFilter.Search)
				assert.Equal(t, "CUSTOMER", r.lastFilter.Role)
				assert.Equal(t, "ACTIVE", r.lastFilter.Status)
				require.Len(t, res.Users, 1)
				assert.Equal(t, u1.ID, res.Users[0].ID)
				assert.Equal(t, int64(10), res.RoleCounts.Total)
				assert.Equal(t, int64(7), res.RoleCounts.Customers)
			},
		},
		{
			name:  "empty user list returns empty slice",
			page:  1,
			limit: 10,
			check: func(t *testing.T, _ *mockAdminUserRepo, res *AdminUserListResponse) {
				assert.Empty(t, res.Users)
				assert.Equal(t, int64(0), res.Total)
			},
		},
		{
			name:       "page below minimum fails",
			page:       0,
			limit:      10,
			wantErrSub: "page must be greater than zero",
		},
		{
			name:       "limit below minimum fails",
			page:       1,
			limit:      0,
			wantErrSub: "limit must be between 1 and 100",
		},
		{
			name:       "limit above maximum fails",
			page:       1,
			limit:      101,
			wantErrSub: "limit must be between 1 and 100",
		},
		{
			name:       "invalid role filter fails",
			page:       1,
			limit:      10,
			role:       "SUPERUSER",
			wantErrSub: "invalid role filter",
		},
		{
			name:       "invalid status filter fails",
			page:       1,
			limit:      10,
			status:     "SUSPENDED",
			wantErrSub: "invalid status filter",
		},
		{
			name:  "repository error returns sanitized error",
			page:  1,
			limit: 10,
			setup: func(r *mockAdminUserRepo) {
				r.listErr = errors.New("postgres timeout")
			},
			wantErrSub: "failed to retrieve users",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			uc, repo, _, _ := newAdminUserTestEnv(true)
			if tc.setup != nil {
				tc.setup(repo)
			}

			res, err := uc.ListUsers(tc.page, tc.limit, tc.search, tc.role, tc.status)
			if tc.wantErrSub != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErrSub)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, res)
			if tc.check != nil {
				tc.check(t, repo, res)
			}
		})
	}
}

func TestAdminUserUsecase_GetUser(t *testing.T) {
	uc, repo, _, _ := newAdminUserTestEnv(true)
	uid := uuid.New()
	repo.seed(&domain.User{
		ID:       uid,
		FullName: "Bob Organizer",
		Email:    "bob@example.com",
		Role:     "ORGANIZER",
		Status:   "ACTIVE",
	})

	t.Run("returns user details when found", func(t *testing.T) {
		got, err := uc.GetUser(uid)
		require.NoError(t, err)
		assert.Equal(t, uid, got.ID)
		assert.Equal(t, "Bob Organizer", got.FullName)
		assert.Equal(t, "ORGANIZER", got.Role)
	})

	t.Run("returns NOT_FOUND when user does not exist", func(t *testing.T) {
		_, err := uc.GetUser(uuid.New())
		assertAppErrCode(t, err, "NOT_FOUND")
	})

	t.Run("returns INTERNAL_SERVER_ERROR on repository failure", func(t *testing.T) {
		repo.findIDErr = errors.New("db down")
		_, err := uc.GetUser(uid)
		assertAppErrCode(t, err, "INTERNAL_SERVER_ERROR")
	})
}

func TestAdminUserUsecase_BlockAndUnblockUser(t *testing.T) {
	adminID := uuid.New()

	t.Run("BlockUser scenarios", func(t *testing.T) {
		tests := []struct {
			name        string
			withTx      bool
			setup       func(repo *mockAdminUserRepo, rt *mockAdminRefreshTokenRepo, txMgr *mockAdminUserTxManager) uuid.UUID
			wantErrCode string
			check       func(t *testing.T, repo *mockAdminUserRepo, rt *mockAdminRefreshTokenRepo, targetID uuid.UUID, res *AdminUserStatusResponse)
		}{
			{
				name:   "blocks active customer within transaction and revokes refresh tokens",
				withTx: true,
				setup: func(repo *mockAdminUserRepo, _ *mockAdminRefreshTokenRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "CUSTOMER", Status: "ACTIVE"})
					return id
				},
				check: func(t *testing.T, repo *mockAdminUserRepo, rt *mockAdminRefreshTokenRepo, targetID uuid.UUID, res *AdminUserStatusResponse) {
					assert.Equal(t, "BLOCKED", res.Status)
					assert.Equal(t, "BLOCKED", repo.byID[targetID].Status)
					assert.Equal(t, []uuid.UUID{targetID}, rt.revokedUserIDs)
				},
			},
			{
				name:   "blocks active customer without transaction manager",
				withTx: false,
				setup: func(repo *mockAdminUserRepo, _ *mockAdminRefreshTokenRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "CUSTOMER", Status: "ACTIVE"})
					return id
				},
				check: func(t *testing.T, repo *mockAdminUserRepo, rt *mockAdminRefreshTokenRepo, targetID uuid.UUID, res *AdminUserStatusResponse) {
					assert.Equal(t, "BLOCKED", res.Status)
					assert.Equal(t, []uuid.UUID{targetID}, rt.revokedUserIDs)
				},
			},
			{
				name:   "cannot block own admin account",
				withTx: true,
				setup: func(_ *mockAdminUserRepo, _ *mockAdminRefreshTokenRepo, _ *mockAdminUserTxManager) uuid.UUID {
					return adminID
				},
				wantErrCode: "VALIDATION_ERROR",
			},
			{
				name:   "target user not found returns NOT_FOUND",
				withTx: true,
				setup: func(_ *mockAdminUserRepo, _ *mockAdminRefreshTokenRepo, _ *mockAdminUserTxManager) uuid.UUID {
					return uuid.New()
				},
				wantErrCode: "NOT_FOUND",
			},
			{
				name:   "cannot block another admin account",
				withTx: true,
				setup: func(repo *mockAdminUserRepo, _ *mockAdminRefreshTokenRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "ADMIN", Status: "ACTIVE"})
					return id
				},
				wantErrCode: "VALIDATION_ERROR",
			},
			{
				name:   "already blocked user returns CONFLICT",
				withTx: true,
				setup: func(repo *mockAdminUserRepo, _ *mockAdminRefreshTokenRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "CUSTOMER", Status: "BLOCKED"})
					return id
				},
				wantErrCode: "CONFLICT",
			},
			{
				name:   "token revocation failure inside transaction rolls back/errors",
				withTx: true,
				setup: func(repo *mockAdminUserRepo, rt *mockAdminRefreshTokenRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "CUSTOMER", Status: "ACTIVE"})
					rt.revokeAllErr = errors.New("revoke failed")
					return id
				},
				wantErrCode: "INTERNAL_SERVER_ERROR",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				uc, repo, rt, txMgr := newAdminUserTestEnv(tc.withTx)
				targetID := tc.setup(repo, rt, txMgr)

				res, err := uc.BlockUser(adminID, targetID, "Policy violation")
				if tc.wantErrCode != "" {
					assertAppErrCode(t, err, tc.wantErrCode)
					return
				}
				require.NoError(t, err)
				if tc.check != nil {
					tc.check(t, repo, rt, targetID, res)
				}
			})
		}
	})

	t.Run("UnblockUser scenarios", func(t *testing.T) {
		tests := []struct {
			name        string
			withTx      bool
			setup       func(repo *mockAdminUserRepo, txMgr *mockAdminUserTxManager) uuid.UUID
			wantErrCode string
		}{
			{
				name:   "unblocks blocked user within transaction",
				withTx: true,
				setup: func(repo *mockAdminUserRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "CUSTOMER", Status: "BLOCKED"})
					return id
				},
			},
			{
				name:   "unblocks blocked user without transaction manager",
				withTx: false,
				setup: func(repo *mockAdminUserRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "CUSTOMER", Status: "BLOCKED"})
					return id
				},
			},
			{
				name:   "user not found returns NOT_FOUND",
				withTx: true,
				setup: func(_ *mockAdminUserRepo, _ *mockAdminUserTxManager) uuid.UUID {
					return uuid.New()
				},
				wantErrCode: "NOT_FOUND",
			},
			{
				name:   "already active user returns CONFLICT",
				withTx: true,
				setup: func(repo *mockAdminUserRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "CUSTOMER", Status: "ACTIVE"})
					return id
				},
				wantErrCode: "CONFLICT",
			},
			{
				name:   "update error returns INTERNAL_SERVER_ERROR",
				withTx: true,
				setup: func(repo *mockAdminUserRepo, _ *mockAdminUserTxManager) uuid.UUID {
					id := uuid.New()
					repo.seed(&domain.User{ID: id, Role: "CUSTOMER", Status: "BLOCKED"})
					repo.updateErr = errors.New("update failed")
					return id
				},
				wantErrCode: "INTERNAL_SERVER_ERROR",
			},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				uc, repo, _, txMgr := newAdminUserTestEnv(tc.withTx)
				targetID := tc.setup(repo, txMgr)

				res, err := uc.UnblockUser(adminID, targetID)
				if tc.wantErrCode != "" {
					assertAppErrCode(t, err, tc.wantErrCode)
					return
				}
				require.NoError(t, err)
				assert.Equal(t, "ACTIVE", res.Status)
				assert.Equal(t, "ACTIVE", repo.byID[targetID].Status)
			})
		}
	})
}
