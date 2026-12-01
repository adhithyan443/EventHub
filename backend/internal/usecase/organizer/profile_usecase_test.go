package organizer_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/organizer"
	"github.com/google/uuid"
)

type mockOrganizerRepo struct {
	organizers map[uuid.UUID]*domain.Organizer
	byUserID   map[uuid.UUID]*domain.Organizer
}

func newMockOrganizerRepo() *mockOrganizerRepo {
	return &mockOrganizerRepo{
		organizers: make(map[uuid.UUID]*domain.Organizer),
		byUserID:   make(map[uuid.UUID]*domain.Organizer),
	}
}

func (m *mockOrganizerRepo) Create(o *domain.Organizer) error {
	m.organizers[o.ID] = o
	m.byUserID[o.UserID] = o
	return nil
}

func (m *mockOrganizerRepo) FindByID(id uuid.UUID) (*domain.Organizer, error) {
	o, ok := m.organizers[id]
	if !ok {
		return nil, domain.ErrOrganizerNotFound
	}
	copyO := *o
	return &copyO, nil
}

func (m *mockOrganizerRepo) FindByIDForUpdate(id uuid.UUID) (*domain.Organizer, error) {
	return m.FindByID(id)
}

func (m *mockOrganizerRepo) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	o, ok := m.byUserID[userID]
	if !ok {
		return nil, domain.ErrOrganizerNotFound
	}
	copyO := *o
	return &copyO, nil
}

func (m *mockOrganizerRepo) List(filter domain.AdminOrganizerListFilter) (*domain.AdminOrganizerList, error) {
	return nil, nil
}

type mockProfileRepo struct {
	profiles  map[uuid.UUID]*domain.OrganizerProfile
	updateErr error
}

func newMockProfileRepo() *mockProfileRepo {
	return &mockProfileRepo{
		profiles: make(map[uuid.UUID]*domain.OrganizerProfile),
	}
}

func (m *mockProfileRepo) Create(p *domain.OrganizerProfile) error {
	m.profiles[p.OrganizerID] = p
	return nil
}

func (m *mockProfileRepo) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerProfile, error) {
	p, ok := m.profiles[organizerID]
	if !ok {
		return nil, domain.ErrOrganizerProfileNotFound
	}
	copyP := *p
	return &copyP, nil
}

func (m *mockProfileRepo) Update(p *domain.OrganizerProfile) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.profiles[p.OrganizerID] = p
	return nil
}

type mockAddressRepo struct {
	addresses map[uuid.UUID]*domain.OrganizerAddress
	updateErr error
}

func newMockAddressRepo() *mockAddressRepo {
	return &mockAddressRepo{
		addresses: make(map[uuid.UUID]*domain.OrganizerAddress),
	}
}

func (m *mockAddressRepo) Create(a *domain.OrganizerAddress) error {
	m.addresses[a.OrganizerID] = a
	return nil
}

func (m *mockAddressRepo) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerAddress, error) {
	a, ok := m.addresses[organizerID]
	if !ok {
		return nil, domain.ErrOrganizerAddressNotFound
	}
	copyA := *a
	return &copyA, nil
}

func (m *mockAddressRepo) Update(a *domain.OrganizerAddress) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	m.addresses[a.OrganizerID] = a
	return nil
}

type mockBankAccountRepo struct {
	accounts map[uuid.UUID]*domain.OrganizerBankAccount
}

func newMockBankAccountRepo() *mockBankAccountRepo {
	return &mockBankAccountRepo{
		accounts: make(map[uuid.UUID]*domain.OrganizerBankAccount),
	}
}

func (m *mockBankAccountRepo) Create(b *domain.OrganizerBankAccount) error {
	m.accounts[b.OrganizerID] = b
	return nil
}

func (m *mockBankAccountRepo) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerBankAccount, error) {
	b, ok := m.accounts[organizerID]
	if !ok {
		return nil, domain.ErrOrganizerBankAccountNotFound
	}
	copyB := *b
	return &copyB, nil
}

type mockStorageService struct {
	uploaded  map[string][]byte
	deleted   []string
	uploadErr error
	deleteErr error
}

func newMockStorageService() *mockStorageService {
	return &mockStorageService{
		uploaded: make(map[string][]byte),
		deleted:  make([]string, 0),
	}
}

func (m *mockStorageService) Upload(ctx context.Context, key string, file io.Reader, contentType string) error {
	if m.uploadErr != nil {
		return m.uploadErr
	}
	data, _ := io.ReadAll(file)
	m.uploaded[key] = data
	return nil
}

func (m *mockStorageService) GetPresignedURL(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	return "https://s3.example.com/" + key, nil
}

func (m *mockStorageService) Delete(ctx context.Context, key string) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	m.deleted = append(m.deleted, key)
	delete(m.uploaded, key)
	return nil
}

type mockTxRepos struct {
	domain.TransactionRepositories
	profileRepo *mockProfileRepo
	addressRepo *mockAddressRepo
}

func (m *mockTxRepos) OrganizerProfileRepository() domain.OrganizerProfileRepository {
	return m.profileRepo
}

func (m *mockTxRepos) OrganizerAddressRepository() domain.OrganizerAddressRepository {
	return m.addressRepo
}

type mockTxManager struct {
	txRepos *mockTxRepos
	txErr   error
}

func (m *mockTxManager) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	if m.txErr != nil {
		return m.txErr
	}
	return fn(m.txRepos)
}

func setupTest(status string) (
	*organizer.ProfileUsecase,
	uuid.UUID,
	*domain.Organizer,
	*domain.OrganizerProfile,
	*domain.OrganizerAddress,
	*mockProfileRepo,
	*mockAddressRepo,
	*mockStorageService,
) {
	userID := uuid.New()
	organizerID := uuid.New()

	org := &domain.Organizer{
		ID:        organizerID,
		UserID:    userID,
		Status:    status,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	prof := &domain.OrganizerProfile{
		ID:           uuid.New(),
		OrganizerID:  organizerID,
		BusinessName: "Original Tech Events",
		BusinessType: "Company",
		Description:  "Original description with more than 10 characters",
		Phone:        "+919876543210",
		Email:        "biz@example.com",
		Website:      "https://original.com",
		LogoURL:      "organizer-logos/old-logo.png",
		GSTNumber:    "29ABCDE1234F1Z5",
		PANNumber:    "ABCDE1234F",
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	addr := &domain.OrganizerAddress{
		ID:          uuid.New(),
		OrganizerID: organizerID,
		AddressLine: "123 Main St",
		City:        "Bangalore",
		State:       "Karnataka",
		Country:     "India",
		PostalCode:  "560001",
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	bank := &domain.OrganizerBankAccount{
		ID:                     uuid.New(),
		OrganizerID:            organizerID,
		BankName:               "HDFC Bank",
		AccountHolderName:      "Original Tech",
		AccountNumberEncrypted: "enc123",
		AccountNumberLast4:     "4321",
		IFSCCode:               "HDFC0001234",
	}

	orgRepo := newMockOrganizerRepo()
	_ = orgRepo.Create(org)

	profRepo := newMockProfileRepo()
	_ = profRepo.Create(prof)

	addrRepo := newMockAddressRepo()
	_ = addrRepo.Create(addr)

	bankRepo := newMockBankAccountRepo()
	_ = bankRepo.Create(bank)

	storageSvc := newMockStorageService()

	txRepos := &mockTxRepos{
		profileRepo: profRepo,
		addressRepo: addrRepo,
	}
	txMgr := &mockTxManager{txRepos: txRepos}

	uc := organizer.NewProfileUsecase(
		orgRepo,
		profRepo,
		addrRepo,
		bankRepo,
		txMgr,
		storageSvc,
		slog.Default(),
	)

	return uc, userID, org, prof, addr, profRepo, addrRepo, storageSvc
}

func strPtr(s string) *string {
	return &s
}

func TestUpdateProfile_Success(t *testing.T) {
	uc, userID, _, _, _, profRepo, addrRepo, _ := setupTest("ACTIVE")

	input := organizer.UpdateOrganizerProfileInput{
		BusinessName: strPtr("Updated Tech Events"),
		BusinessType: strPtr("Partnership"),
		Description:  strPtr("Updated brand new description for tech events"),
		Phone:        strPtr("+919123456789"),
		Email:        strPtr("contact@updatedtech.com"),
		Website:      strPtr("https://updatedtech.com"),
		AddressLine:  strPtr("456 New Road"),
		City:         strPtr("Mumbai"),
		State:        strPtr("Maharashtra"),
		Country:      strPtr("India"),
		PostalCode:   strPtr("400001"),
	}

	resp, err := uc.UpdateProfile(context.Background(), userID, input)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if resp.BusinessName != "Updated Tech Events" {
		t.Errorf("expected BusinessName 'Updated Tech Events', got %s", resp.BusinessName)
	}
	if resp.BusinessType != "Partnership" {
		t.Errorf("expected BusinessType 'Partnership', got %s", resp.BusinessType)
	}
	if resp.Email != "contact@updatedtech.com" {
		t.Errorf("expected Email 'contact@updatedtech.com', got %s", resp.Email)
	}
	if resp.Address.City != "Mumbai" {
		t.Errorf("expected Address City 'Mumbai', got %s", resp.Address.City)
	}

	// Verify repo state
	updatedProf, _ := profRepo.FindByOrganizerID(uuid.MustParse(resp.OrganizerID))
	if updatedProf.BusinessName != "Updated Tech Events" {
		t.Errorf("expected repo business name to be updated")
	}
	updatedAddr, _ := addrRepo.FindByOrganizerID(uuid.MustParse(resp.OrganizerID))
	if updatedAddr.City != "Mumbai" {
		t.Errorf("expected repo address city to be updated")
	}
}

func TestUpdateProfile_UnauthorizedOrInactive(t *testing.T) {
	t.Run("missing organizer", func(t *testing.T) {
		uc, _, _, _, _, _, _, _ := setupTest("ACTIVE")
		_, err := uc.UpdateProfile(context.Background(), uuid.New(), organizer.UpdateOrganizerProfileInput{
			BusinessName: strPtr("New Name"),
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		var appErr *appErrors.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != 403 {
			t.Errorf("expected 403 forbidden, got: %v", err)
		}
	})

	t.Run("suspended organizer", func(t *testing.T) {
		uc, userID, _, _, _, _, _, _ := setupTest("SUSPENDED")
		_, err := uc.UpdateProfile(context.Background(), userID, organizer.UpdateOrganizerProfileInput{
			BusinessName: strPtr("New Name"),
		})
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		var appErr *appErrors.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != 403 {
			t.Errorf("expected 403 forbidden, got: %v", err)
		}
	})
}

func TestUpdateProfile_Validation(t *testing.T) {
	uc, userID, _, _, _, _, _, _ := setupTest("ACTIVE")

	tests := []struct {
		name  string
		input organizer.UpdateOrganizerProfileInput
	}{
		{"empty input", organizer.UpdateOrganizerProfileInput{}},
		{"business name too short", organizer.UpdateOrganizerProfileInput{BusinessName: strPtr("A")}},
		{"invalid business type", organizer.UpdateOrganizerProfileInput{BusinessType: strPtr("NonProfit")}},
		{"description too short", organizer.UpdateOrganizerProfileInput{Description: strPtr("Short")}},
		{"invalid phone", organizer.UpdateOrganizerProfileInput{Phone: strPtr("123")}},
		{"invalid email", organizer.UpdateOrganizerProfileInput{Email: strPtr("invalid-email")}},
		{"invalid website", organizer.UpdateOrganizerProfileInput{Website: strPtr("htp://bad")}},
		{"empty address line", organizer.UpdateOrganizerProfileInput{AddressLine: strPtr("   ")}},
		{"empty city", organizer.UpdateOrganizerProfileInput{City: strPtr("")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := uc.UpdateProfile(context.Background(), userID, tc.input)
			if err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
			var appErr *appErrors.AppError
			if !errors.As(err, &appErr) || appErr.HTTPStatus != 400 {
				t.Errorf("expected 400 validation error, got: %v", err)
			}
		})
	}
}

func TestUpdateProfile_OmittedFieldsPreserved(t *testing.T) {
	uc, userID, _, prof, addr, _, _, _ := setupTest("ACTIVE")

	// Update only phone and website, omitting all address fields and other business fields
	input := organizer.UpdateOrganizerProfileInput{
		Phone:   strPtr("+919999888877"),
		Website: strPtr(""), // explicitly cleared
	}

	resp, err := uc.UpdateProfile(context.Background(), userID, input)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	// Unchanged fields preserved
	if resp.BusinessName != prof.BusinessName {
		t.Errorf("expected BusinessName %s preserved, got %s", prof.BusinessName, resp.BusinessName)
	}
	if resp.BusinessType != prof.BusinessType {
		t.Errorf("expected BusinessType %s preserved, got %s", prof.BusinessType, resp.BusinessType)
	}
	if resp.Description != prof.Description {
		t.Errorf("expected Description %s preserved, got %s", prof.Description, resp.Description)
	}
	if resp.Address.AddressLine != addr.AddressLine {
		t.Errorf("expected AddressLine %s preserved, got %s", addr.AddressLine, resp.Address.AddressLine)
	}
	// Updated fields reflect changes
	if resp.Phone != "+919999888877" {
		t.Errorf("expected updated phone, got %s", resp.Phone)
	}
	if resp.Website != "" {
		t.Errorf("expected cleared website, got %s", resp.Website)
	}
}

func TestUpdateProfile_TransactionRollback(t *testing.T) {
	uc, userID, _, _, _, _, addrRepo, _ := setupTest("ACTIVE")
	addrRepo.updateErr = errors.New("db error updating address")

	input := organizer.UpdateOrganizerProfileInput{
		BusinessName: strPtr("Name"),
		City:         strPtr("New City"),
	}

	_, err := uc.UpdateProfile(context.Background(), userID, input)
	if err == nil {
		t.Fatal("expected transaction error, got nil")
	}
}

func TestUploadLogo_SuccessAndSafety(t *testing.T) {
	uc, userID, _, _, _, profRepo, _, storageSvc := setupTest("ACTIVE")

	fakeImage := []byte("\xFF\xD8\xFF\xE0fake-jpeg-content")
	reader := bytes.NewReader(fakeImage)

	resp, err := uc.UploadLogo(context.Background(), userID, reader, "image/jpeg", int64(len(fakeImage)))
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if !strings.HasPrefix(resp.LogoURL, "https://s3.example.com/organizer-logos/") {
		t.Errorf("expected presigned logo url, got: %s", resp.LogoURL)
	}

	// Verify old logo was deleted
	if len(storageSvc.deleted) == 0 {
		t.Errorf("expected old logo to be deleted from S3")
	}

	// Verify DB reference updated
	updatedProf, _ := profRepo.FindByOrganizerID(uuid.MustParse(resp.OrganizerID))
	if !strings.HasPrefix(updatedProf.LogoURL, "organizer-logos/") {
		t.Errorf("expected logo_url to be updated in DB")
	}
}

func TestUploadLogo_Validation(t *testing.T) {
	uc, userID, _, _, _, _, _, _ := setupTest("ACTIVE")

	t.Run("file too large", func(t *testing.T) {
		reader := bytes.NewReader([]byte("large file"))
		_, err := uc.UploadLogo(context.Background(), userID, reader, "image/jpeg", 6*1024*1024)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		var appErr *appErrors.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != 400 {
			t.Errorf("expected 400 for file too large, got: %v", err)
		}
	})

	t.Run("invalid content type", func(t *testing.T) {
		reader := bytes.NewReader([]byte("not an image"))
		_, err := uc.UploadLogo(context.Background(), userID, reader, "application/pdf", 100)
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		var appErr *appErrors.AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != 400 {
			t.Errorf("expected 400 for invalid image type, got: %v", err)
		}
	})
}

func TestUploadLogo_DBFailureCleansUpS3(t *testing.T) {
	uc, userID, _, _, _, profRepo, _, storageSvc := setupTest("ACTIVE")
	profRepo.updateErr = errors.New("db error")

	fakeImage := []byte("\xFF\xD8\xFF\xE0fake-jpeg-content")
	reader := bytes.NewReader(fakeImage)

	_, err := uc.UploadLogo(context.Background(), userID, reader, "image/jpeg", int64(len(fakeImage)))
	if err == nil {
		t.Fatal("expected error on DB failure, got nil")
	}

	// Verify newly uploaded key was cleaned up from S3
	if len(storageSvc.deleted) == 0 {
		t.Errorf("expected newly uploaded S3 object to be cleaned up after DB failure")
	}
}

func TestRemoveLogo_Success(t *testing.T) {
	uc, userID, _, _, _, profRepo, _, storageSvc := setupTest("ACTIVE")

	resp, err := uc.RemoveLogo(context.Background(), userID)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if resp.LogoURL != "" {
		t.Errorf("expected empty LogoURL in response, got %s", resp.LogoURL)
	}

	updatedProf, _ := profRepo.FindByOrganizerID(uuid.MustParse(resp.OrganizerID))
	if updatedProf.LogoURL != "" {
		t.Errorf("expected empty LogoURL in DB, got %s", updatedProf.LogoURL)
	}

	if len(storageSvc.deleted) == 0 {
		t.Errorf("expected old logo to be deleted from S3")
	}
}
