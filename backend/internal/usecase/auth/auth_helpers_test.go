package auth

import (
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/token"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type mockUserRepo struct {
	mu          sync.Mutex
	usersByID   map[uuid.UUID]*domain.User
	usersByMail map[string]*domain.User
	usersByTel  map[string]*domain.User

	findByEmailErr error
	findByPhoneErr error
	findByIDErr    error
	createErr      error
	updateErr      error
}

func newMockUserRepo() *mockUserRepo {
	return &mockUserRepo{
		usersByID:   make(map[uuid.UUID]*domain.User),
		usersByMail: make(map[string]*domain.User),
		usersByTel:  make(map[string]*domain.User),
	}
}

func (m *mockUserRepo) seed(u *domain.User) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *u
	m.usersByID[cp.ID] = &cp
	if cp.Email != "" {
		m.usersByMail[cp.Email] = &cp
	}
	if cp.Phone != "" {
		m.usersByTel[cp.Phone] = &cp
	}
}

func (m *mockUserRepo) Create(user *domain.User) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.seed(user)
	return nil
}

func (m *mockUserRepo) FindByID(id uuid.UUID) (*domain.User, error) {
	if m.findByIDErr != nil {
		return nil, m.findByIDErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.usersByID[id]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

func (m *mockUserRepo) FindByEmail(email string) (*domain.User, error) {
	if m.findByEmailErr != nil {
		return nil, m.findByEmailErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.usersByMail[email]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

func (m *mockUserRepo) FindByPhone(phone string) (*domain.User, error) {
	if m.findByPhoneErr != nil {
		return nil, m.findByPhoneErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.usersByTel[phone]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	cp := *u
	return &cp, nil
}

func (m *mockUserRepo) Update(user *domain.User) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.seed(user)
	return nil
}

func (m *mockUserRepo) List(filter domain.UserListFilter) (*domain.UserList, error) {
	return &domain.UserList{}, nil
}

type mockPendingRegistrationRepo struct {
	mu      sync.Mutex
	byEmail map[string]*domain.PendingRegistration
	byID    map[uuid.UUID]*domain.PendingRegistration

	findByEmailErr error
	createErr      error
	updateErr      error
	deleteErr      error
}

func newMockPendingRegistrationRepo() *mockPendingRegistrationRepo {
	return &mockPendingRegistrationRepo{
		byEmail: make(map[string]*domain.PendingRegistration),
		byID:    make(map[uuid.UUID]*domain.PendingRegistration),
	}
}

func (m *mockPendingRegistrationRepo) seed(reg *domain.PendingRegistration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *reg
	m.byEmail[cp.Email] = &cp
	m.byID[cp.ID] = &cp
}

func (m *mockPendingRegistrationRepo) Create(registration *domain.PendingRegistration) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.seed(registration)
	return nil
}

func (m *mockPendingRegistrationRepo) FindByEmail(email string) (*domain.PendingRegistration, error) {
	if m.findByEmailErr != nil {
		return nil, m.findByEmailErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	reg, ok := m.byEmail[email]
	if !ok {
		return nil, domain.ErrPendingRegistrationNotFound
	}
	cp := *reg
	return &cp, nil
}

func (m *mockPendingRegistrationRepo) Update(registration *domain.PendingRegistration) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.seed(registration)
	return nil
}

func (m *mockPendingRegistrationRepo) Delete(id uuid.UUID) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	reg, ok := m.byID[id]
	if ok {
		delete(m.byEmail, reg.Email)
		delete(m.byID, id)
	}
	return nil
}

type mockRefreshTokenRepo struct {
	mu     sync.Mutex
	byHash map[string]*domain.RefreshToken
	byID   map[uuid.UUID]*domain.RefreshToken

	createErr error
	findErr   error
	revokeErr error
}

func newMockRefreshTokenRepo() *mockRefreshTokenRepo {
	return &mockRefreshTokenRepo{
		byHash: make(map[string]*domain.RefreshToken),
		byID:   make(map[uuid.UUID]*domain.RefreshToken),
	}
}

func (m *mockRefreshTokenRepo) Create(t *domain.RefreshToken) error {
	if m.createErr != nil {
		return m.createErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *t
	m.byHash[cp.TokenHash] = &cp
	m.byID[cp.ID] = &cp
	return nil
}

func (m *mockRefreshTokenRepo) FindByTokenHash(hash string) (*domain.RefreshToken, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.byHash[hash]
	if !ok {
		return nil, domain.ErrRefreshTokenNotFound
	}
	cp := *t
	return &cp, nil
}

func (m *mockRefreshTokenRepo) Revoke(id uuid.UUID) error {
	if m.revokeErr != nil {
		return m.revokeErr
	}
	return nil
}

func (m *mockRefreshTokenRepo) RevokeAllByUserID(userID uuid.UUID) error {
	return nil
}

type mockPasswordResetTokenRepo struct {
	createErr error
	findErr   error
	markErr   error
}

func (m *mockPasswordResetTokenRepo) Create(t *domain.PasswordResetToken) error {
	return m.createErr
}

func (m *mockPasswordResetTokenRepo) FindByTokenHash(hash string) (*domain.PasswordResetToken, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	return nil, domain.ErrPasswordResetTokenNotFound
}

func (m *mockPasswordResetTokenRepo) MarkUsed(id uuid.UUID) error {
	return m.markErr
}

type mockEmailChangeRequestRepo struct {
	domain.EmailChangeRequestRepository
	byNewEmail map[string]*domain.EmailChangeRequest
	findErr    error
	deleteErr  error
}

func newMockEmailChangeRequestRepo() *mockEmailChangeRequestRepo {
	return &mockEmailChangeRequestRepo{
		byNewEmail: make(map[string]*domain.EmailChangeRequest),
	}
}

func (m *mockEmailChangeRequestRepo) FindByNewEmail(email string) (*domain.EmailChangeRequest, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	req, ok := m.byNewEmail[email]
	if !ok {
		return nil, domain.ErrEmailChangeRequestNotFound
	}
	cp := *req
	return &cp, nil
}

func (m *mockEmailChangeRequestRepo) DeleteByID(id uuid.UUID) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	for k, v := range m.byNewEmail {
		if v.ID == id {
			delete(m.byNewEmail, k)
		}
	}
	return nil
}

type mockEmailService struct {
	sentOTPs    map[string]string
	sendOTPErr  error
	sendResetErr error
}

func newMockEmailService() *mockEmailService {
	return &mockEmailService{
		sentOTPs: make(map[string]string),
	}
}

func (m *mockEmailService) SendOTP(to string, otp string) error {
	if m.sendOTPErr != nil {
		return m.sendOTPErr
	}
	m.sentOTPs[to] = otp
	return nil
}

func (m *mockEmailService) SendEmailChangeOTP(to string, otp string) error {
	return nil
}

func (m *mockEmailService) SendPasswordResetEmail(to string, resetToken string) error {
	return m.sendResetErr
}

type mockGoogleOAuthService struct{}

func (m *mockGoogleOAuthService) GetAuthURL(state string) string {
	return "https://accounts.google.com/o/oauth2/auth?state=" + state
}

func (m *mockGoogleOAuthService) GetUser(code string) (*domain.GoogleUser, error) {
	return nil, nil
}

type mockTxRepos struct {
	domain.TransactionRepositories
	userRepo        domain.UserRepository
	pendingRepo     domain.PendingRegistrationRepository
	emailChangeRepo domain.EmailChangeRequestRepository
	refreshRepo     domain.RefreshTokenRepository
	resetRepo       domain.PasswordResetTokenRepository
	advisoryLockErr error
}

func (m *mockTxRepos) AcquireEmailAdvisoryLock(email string) error {
	return m.advisoryLockErr
}

func (m *mockTxRepos) UserRepository() domain.UserRepository {
	return m.userRepo
}

func (m *mockTxRepos) PendingRegistrationRepository() domain.PendingRegistrationRepository {
	return m.pendingRepo
}

func (m *mockTxRepos) EmailChangeRequestRepository() domain.EmailChangeRequestRepository {
	return m.emailChangeRepo
}

func (m *mockTxRepos) RefreshTokenRepository() domain.RefreshTokenRepository {
	return m.refreshRepo
}

func (m *mockTxRepos) PasswordResetTokenRepository() domain.PasswordResetTokenRepository {
	return m.resetRepo
}

type mockTxManager struct {
	repos *mockTxRepos
	txErr error
}

func (m *mockTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	if m.txErr != nil {
		return m.txErr
	}
	return fn(m.repos)
}

type authTestEnv struct {
	usecase         *AuthUsecase
	userRepo        *mockUserRepo
	pendingRepo     *mockPendingRegistrationRepo
	refreshRepo     *mockRefreshTokenRepo
	resetRepo       *mockPasswordResetTokenRepo
	emailChangeRepo *mockEmailChangeRequestRepo
	emailSvc        *mockEmailService
	txRepos         *mockTxRepos
	txManager       *mockTxManager
	jwtSvc          *token.JWTService
}

func newAuthTestEnv() *authTestEnv {
	userRepo := newMockUserRepo()
	pendingRepo := newMockPendingRegistrationRepo()
	refreshRepo := newMockRefreshTokenRepo()
	resetRepo := &mockPasswordResetTokenRepo{}
	emailChangeRepo := newMockEmailChangeRequestRepo()
	emailSvc := newMockEmailService()
	jwtSvc := token.NewJWTService("unit-test-jwt-secret")

	txRepos := &mockTxRepos{
		userRepo:        userRepo,
		pendingRepo:     pendingRepo,
		emailChangeRepo: emailChangeRepo,
		refreshRepo:     refreshRepo,
		resetRepo:       resetRepo,
	}
	txManager := &mockTxManager{repos: txRepos}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	uc := NewAuthUsecase(
		userRepo,
		pendingRepo,
		refreshRepo,
		resetRepo,
		jwtSvc,
		txManager,
		emailSvc,
		&mockGoogleOAuthService{},
		logger,
	)

	return &authTestEnv{
		usecase:         uc,
		userRepo:        userRepo,
		pendingRepo:     pendingRepo,
		refreshRepo:     refreshRepo,
		resetRepo:       resetRepo,
		emailChangeRepo: emailChangeRepo,
		emailSvc:        emailSvc,
		txRepos:         txRepos,
		txManager:       txManager,
		jwtSvc:          jwtSvc,
	}
}

func mustHashPassword(t *testing.T, password string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("failed to hash password: %v", err)
	}
	return string(hash)
}
