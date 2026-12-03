package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/delivery/http/handler"
	"github.com/adhithyan443/EventHub/backend/internal/delivery/http/middleware"
	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/token"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/organizer"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type mockOrganizerRepoForHandler struct {
	organizers map[uuid.UUID]*domain.Organizer
	byUserID   map[uuid.UUID]*domain.Organizer
}

func (m *mockOrganizerRepoForHandler) Create(o *domain.Organizer) error {
	m.organizers[o.ID] = o
	m.byUserID[o.UserID] = o
	return nil
}

func (m *mockOrganizerRepoForHandler) FindByID(id uuid.UUID) (*domain.Organizer, error) {
	o, ok := m.organizers[id]
	if !ok {
		return nil, domain.ErrOrganizerNotFound
	}
	return o, nil
}

func (m *mockOrganizerRepoForHandler) FindByIDForUpdate(id uuid.UUID) (*domain.Organizer, error) {
	return m.FindByID(id)
}

func (m *mockOrganizerRepoForHandler) FindByUserID(userID uuid.UUID) (*domain.Organizer, error) {
	o, ok := m.byUserID[userID]
	if !ok {
		return nil, domain.ErrOrganizerNotFound
	}
	return o, nil
}

func (m *mockOrganizerRepoForHandler) List(filter domain.AdminOrganizerListFilter) (*domain.AdminOrganizerList, error) {
	return nil, nil
}

type mockProfileRepoForHandler struct {
	profiles map[uuid.UUID]*domain.OrganizerProfile
}

func (m *mockProfileRepoForHandler) Create(p *domain.OrganizerProfile) error {
	m.profiles[p.OrganizerID] = p
	return nil
}

func (m *mockProfileRepoForHandler) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerProfile, error) {
	p, ok := m.profiles[organizerID]
	if !ok {
		return nil, domain.ErrOrganizerProfileNotFound
	}
	copyP := *p
	return &copyP, nil
}

func (m *mockProfileRepoForHandler) Update(p *domain.OrganizerProfile) error {
	m.profiles[p.OrganizerID] = p
	return nil
}

type mockAddressRepoForHandler struct {
	addresses map[uuid.UUID]*domain.OrganizerAddress
}

func (m *mockAddressRepoForHandler) Create(a *domain.OrganizerAddress) error {
	m.addresses[a.OrganizerID] = a
	return nil
}

func (m *mockAddressRepoForHandler) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerAddress, error) {
	a, ok := m.addresses[organizerID]
	if !ok {
		return nil, domain.ErrOrganizerAddressNotFound
	}
	copyA := *a
	return &copyA, nil
}

func (m *mockAddressRepoForHandler) Update(a *domain.OrganizerAddress) error {
	m.addresses[a.OrganizerID] = a
	return nil
}

type mockBankAccountRepoForHandler struct {
	accounts map[uuid.UUID]*domain.OrganizerBankAccount
}

func (m *mockBankAccountRepoForHandler) Create(b *domain.OrganizerBankAccount) error {
	m.accounts[b.OrganizerID] = b
	return nil
}

func (m *mockBankAccountRepoForHandler) FindByOrganizerID(organizerID uuid.UUID) (*domain.OrganizerBankAccount, error) {
	b, ok := m.accounts[organizerID]
	if !ok {
		return nil, domain.ErrOrganizerBankAccountNotFound
	}
	return b, nil
}

type mockStorageSvcForHandler struct{}

func (m *mockStorageSvcForHandler) Upload(ctx context.Context, key string, file io.Reader, contentType string) error {
	return nil
}

func (m *mockStorageSvcForHandler) GetPresignedURL(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	return "https://s3.example.com/" + key, nil
}

func (m *mockStorageSvcForHandler) Delete(ctx context.Context, key string) error {
	return nil
}

type mockTxReposOrganizer struct {
	domain.TransactionRepositories
	profileRepo *mockProfileRepoForHandler
	addressRepo *mockAddressRepoForHandler
}

func (m *mockTxReposOrganizer) OrganizerProfileRepository() domain.OrganizerProfileRepository {
	return m.profileRepo
}

func (m *mockTxReposOrganizer) OrganizerAddressRepository() domain.OrganizerAddressRepository {
	return m.addressRepo
}

type mockTxMgrOrganizer struct {
	txRepos *mockTxReposOrganizer
}

func (m *mockTxMgrOrganizer) WithinTransaction(fn func(tx domain.TransactionRepositories) error) error {
	return fn(m.txRepos)
}

func setupOrganizerRouter(
	jwtSvc *token.JWTService,
	userRepo *mockUserRepoForHandler,
	orgRepo *mockOrganizerRepoForHandler,
	profRepo *mockProfileRepoForHandler,
	addrRepo *mockAddressRepoForHandler,
	bankRepo *mockBankAccountRepoForHandler,
) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler(slog.Default()))

	txRepos := &mockTxReposOrganizer{
		profileRepo: profRepo,
		addressRepo: addrRepo,
	}
	txMgr := &mockTxMgrOrganizer{txRepos: txRepos}

	uc := organizer.NewProfileUsecase(
		orgRepo,
		profRepo,
		addrRepo,
		bankRepo,
		txMgr,
		&mockStorageSvcForHandler{},
		slog.Default(),
	)
	h := handler.NewOrganizerProfileHandler(uc, slog.Default())

	api := r.Group("/api/v1")
	orgGroup := api.Group("/organizers")
	orgGroup.Use(
		middleware.Auth(jwtSvc),
		middleware.RequireActiveUser(userRepo),
	)
	{
		orgGroup.GET("/profile", h.GetProfile)
		orgGroup.PUT("/profile", h.UpdateProfile)
		orgGroup.POST("/profile/logo", h.UploadLogo)
		orgGroup.DELETE("/profile/logo", h.RemoveLogo)
	}

	return r
}

func TestOrganizerProfileHandler_HTTP(t *testing.T) {
	jwtSvc := token.NewJWTService("a-very-long-test-secret-at-least-32-bytes")
	userID := uuid.New()
	organizerID := uuid.New()

	user := &domain.User{
		ID:        userID,
		FullName:  "Test Organizer",
		Email:     "organizer@example.com",
		Role:      "ORGANIZER",
		Status:    "ACTIVE",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	org := &domain.Organizer{
		ID:        organizerID,
		UserID:    userID,
		Status:    "ACTIVE",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	prof := &domain.OrganizerProfile{
		ID:           uuid.New(),
		OrganizerID:  organizerID,
		BusinessName: "Summit Events",
		BusinessType: "Company",
		Description:  "Original description for summit events",
		Phone:        "+919876543210",
		Email:        "biz@example.com",
		Website:      "https://summit.com",
		LogoURL:      "organizer-logos/initial.png",
		GSTNumber:    "29ABCDE1234F1Z5",
		PANNumber:    "ABCDE1234F",
	}

	addr := &domain.OrganizerAddress{
		ID:          uuid.New(),
		OrganizerID: organizerID,
		AddressLine: "100 MG Road",
		City:        "Bangalore",
		State:       "Karnataka",
		Country:     "India",
		PostalCode:  "560001",
	}

	userRepo := &mockUserRepoForHandler{users: map[uuid.UUID]*domain.User{userID: user}}
	orgRepo := &mockOrganizerRepoForHandler{
		organizers: map[uuid.UUID]*domain.Organizer{organizerID: org},
		byUserID:   map[uuid.UUID]*domain.Organizer{userID: org},
	}
	profRepo := &mockProfileRepoForHandler{profiles: map[uuid.UUID]*domain.OrganizerProfile{organizerID: prof}}
	addrRepo := &mockAddressRepoForHandler{addresses: map[uuid.UUID]*domain.OrganizerAddress{organizerID: addr}}
	bankRepo := &mockBankAccountRepoForHandler{accounts: make(map[uuid.UUID]*domain.OrganizerBankAccount)}

	r := setupOrganizerRouter(jwtSvc, userRepo, orgRepo, profRepo, addrRepo, bankRepo)

	tokenStr, _ := jwtSvc.GenerateAccessToken(userID, "ORGANIZER")

	t.Run("GET /profile - Unauthorized without token", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizers/profile", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
		}
	})

	t.Run("GET /profile - Success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/organizers/profile", nil)
		req.Header.Set("Authorization", "Bearer "+tokenStr)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var body map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body["success"] != true {
			t.Errorf("expected success true")
		}
	})

	t.Run("PUT /profile - Validation failure", func(t *testing.T) {
		invalidJSON := `{"business_name": "A"}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/organizers/profile", bytes.NewBufferString(invalidJSON))
		req.Header.Set("Authorization", "Bearer "+tokenStr)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("expected 400 Bad Request for short name, got %d", rec.Code)
		}
	})

	t.Run("PUT /profile - Success", func(t *testing.T) {
		validJSON := `{
			"business_name": "Summit Global Events",
			"phone": "+919876543299",
			"city": "Hyderabad"
		}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/organizers/profile", bytes.NewBufferString(validJSON))
		req.Header.Set("Authorization", "Bearer "+tokenStr)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var body struct {
			Success bool `json:"success"`
			Data    struct {
				BusinessName string `json:"business_name"`
				Phone        string `json:"phone"`
				Address      struct {
					City string `json:"city"`
				} `json:"address"`
			} `json:"data"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if !body.Success {
			t.Errorf("expected success true")
		}
		if body.Data.BusinessName != "Summit Global Events" {
			t.Errorf("expected updated name, got %s", body.Data.BusinessName)
		}
		if body.Data.Address.City != "Hyderabad" {
			t.Errorf("expected updated city Hyderabad, got %s", body.Data.Address.City)
		}
	})

	t.Run("POST /profile/logo - Missing file part", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizers/profile/logo", bytes.NewBufferString("not multipart"))
		req.Header.Set("Authorization", "Bearer "+tokenStr)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("expected 400 for missing logo part, got %d", rec.Code)
		}
	})

	t.Run("POST /profile/logo - Success", func(t *testing.T) {
		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		part, _ := writer.CreateFormFile("logo", "test.jpg")
		// JPEG signature
		_, _ = part.Write([]byte("\xFF\xD8\xFF\xE0fake-image-bytes"))
		_ = writer.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/v1/organizers/profile/logo", body)
		req.Header.Set("Authorization", "Bearer "+tokenStr)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for logo upload, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("DELETE /profile/logo - Success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/organizers/profile/logo", nil)
		req.Header.Set("Authorization", "Bearer "+tokenStr)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for logo delete, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}
