package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/delivery/http/middleware"
	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockAdminReportUsecase struct {
	revenueRes   *domain.AdminRevenueReportResult
	revenueErr   error
	streamItems  []domain.RevenueReportItem
	streamErr    error
	lastFilter   domain.ReportFilter
	bookingRes   *domain.AdminBookingReportResult
	refundRes    *domain.AdminRefundReportResult
	eventPerfRes *domain.EventPerformanceReportResult
}

func (m *mockAdminReportUsecase) GetRevenueReport(ctx context.Context, filter domain.ReportFilter) (*domain.AdminRevenueReportResult, error) {
	m.lastFilter = filter
	return m.revenueRes, m.revenueErr
}

func (m *mockAdminReportUsecase) StreamRevenueReport(ctx context.Context, filter domain.ReportFilter, fn func(domain.RevenueReportItem) error) error {
	m.lastFilter = filter
	if m.streamErr != nil {
		return m.streamErr
	}
	for _, item := range m.streamItems {
		if err := fn(item); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockAdminReportUsecase) GetBookingReport(ctx context.Context, filter domain.ReportFilter) (*domain.AdminBookingReportResult, error) {
	m.lastFilter = filter
	return m.bookingRes, nil
}

func (m *mockAdminReportUsecase) StreamBookingReport(ctx context.Context, filter domain.ReportFilter, fn func(domain.AdminBookingReportItem) error) error {
	m.lastFilter = filter
	return m.streamErr
}

func (m *mockAdminReportUsecase) GetRefundReport(ctx context.Context, filter domain.ReportFilter) (*domain.AdminRefundReportResult, error) {
	m.lastFilter = filter
	return m.refundRes, nil
}

func (m *mockAdminReportUsecase) StreamRefundReport(ctx context.Context, filter domain.ReportFilter, fn func(domain.AdminRefundReportItem) error) error {
	m.lastFilter = filter
	return m.streamErr
}

func (m *mockAdminReportUsecase) GetEventPerformanceReport(ctx context.Context, filter domain.ReportFilter) (*domain.EventPerformanceReportResult, error) {
	m.lastFilter = filter
	return m.eventPerfRes, nil
}

func (m *mockAdminReportUsecase) StreamEventPerformanceReport(ctx context.Context, filter domain.ReportFilter, fn func(domain.EventPerformanceReportItem) error) error {
	m.lastFilter = filter
	return m.streamErr
}

type mockOrganizerReportUsecase struct {
	revenueRes   *domain.OrganizerRevenueReportResult
	revenueErr   error
	eventPerfRes *domain.EventPerformanceReportResult
	bookingRes   *domain.OrganizerBookingReportResult
	attendeeRes  *domain.OrganizerAttendeeReportResult
	lastUserID   uuid.UUID
	lastFilter   domain.ReportFilter
}

func (m *mockOrganizerReportUsecase) GetRevenueReport(ctx context.Context, userID uuid.UUID, filter domain.ReportFilter) (*domain.OrganizerRevenueReportResult, error) {
	m.lastUserID = userID
	m.lastFilter = filter
	return m.revenueRes, m.revenueErr
}

func (m *mockOrganizerReportUsecase) StreamRevenueReport(ctx context.Context, userID uuid.UUID, filter domain.ReportFilter, fn func(domain.RevenueReportItem) error) error {
	m.lastUserID = userID
	m.lastFilter = filter
	return nil
}

func (m *mockOrganizerReportUsecase) GetEventPerformanceReport(ctx context.Context, userID uuid.UUID, filter domain.ReportFilter) (*domain.EventPerformanceReportResult, error) {
	m.lastUserID = userID
	m.lastFilter = filter
	return m.eventPerfRes, nil
}

func (m *mockOrganizerReportUsecase) StreamEventPerformanceReport(ctx context.Context, userID uuid.UUID, filter domain.ReportFilter, fn func(domain.EventPerformanceReportItem) error) error {
	m.lastUserID = userID
	m.lastFilter = filter
	return nil
}

func (m *mockOrganizerReportUsecase) GetBookingReport(ctx context.Context, userID uuid.UUID, filter domain.ReportFilter) (*domain.OrganizerBookingReportResult, error) {
	m.lastUserID = userID
	m.lastFilter = filter
	return m.bookingRes, nil
}

func (m *mockOrganizerReportUsecase) StreamBookingReport(ctx context.Context, userID uuid.UUID, filter domain.ReportFilter, fn func(domain.OrganizerBookingListItem) error) error {
	m.lastUserID = userID
	m.lastFilter = filter
	return nil
}

func (m *mockOrganizerReportUsecase) GetAttendeeReport(ctx context.Context, userID uuid.UUID, filter domain.ReportFilter) (*domain.OrganizerAttendeeReportResult, error) {
	m.lastUserID = userID
	m.lastFilter = filter
	return m.attendeeRes, nil
}

func (m *mockOrganizerReportUsecase) StreamAttendeeReport(ctx context.Context, userID uuid.UUID, filter domain.ReportFilter, fn func(domain.OrganizerAttendeeListItem) error) error {
	m.lastUserID = userID
	m.lastFilter = filter
	return nil
}

func setupReportTestRouter(adminUC domain.AdminReportUsecase, orgUC domain.OrganizerReportUsecase, logBuf *bytes.Buffer, authUserID *uuid.UUID) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.RequestID())
	r.Use(middleware.ErrorHandler(nil))

	var testLog *slog.Logger
	if logBuf != nil {
		testLog = slog.New(slog.NewJSONHandler(logBuf, nil))
	}
	h := NewReportHandler(adminUC, orgUC, testLog)

	admin := r.Group("/api/v1/admin/reports")
	admin.GET("/revenue", h.GetAdminRevenueReport)
	admin.GET("/revenue/export", h.ExportAdminRevenueReport)

	org := r.Group("/api/v1/organizers/reports")
	org.Use(func(c *gin.Context) {
		if authUserID != nil {
			c.Set("user_id", *authUserID)
		}
		c.Next()
	})
	org.GET("/revenue", h.GetOrganizerRevenueReport)
	org.GET("/events", h.GetOrganizerEventPerformanceReport)
	return r
}

func TestReportHandler_AdminRevenueAndCSVFormulaSanitization(t *testing.T) {
	now := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	orgID := uuid.New()
	adminUC := &mockAdminReportUsecase{
		revenueRes: &domain.AdminRevenueReportResult{
			Summary: domain.AdminRevenueReportSummary{
				GrossCapturedAmount: decimal.RequireFromString("1000.00"),
				Currency:            "INR",
			},
			Transactions: []domain.RevenueReportItem{},
			TotalRecords: 1,
			Page:         2,
			Limit:        25,
			TotalPages:   1,
		},
		streamItems: []domain.RevenueReportItem{
			{
				PaymentID:     "pay-1",
				BookingNumber: "BK-1",
				EventTitle:    " =CMD('calc')",
				OrganizerName: "+SUM(A1:A2)",
				CustomerName:  "=HYPERLINK(\"http://evil\")",
				CustomerEmail: "user@example.com",
				Amount:        decimal.RequireFromString("1000.00"),
				Status:        domain.PaymentStatusSuccess,
				Method:        domain.PaymentMethodUPI,
				Provider:      domain.PaymentProviderRazorpay,
				CreatedAt:     now,
			},
		},
	}

	var logBuf bytes.Buffer
	router := setupReportTestRouter(adminUC, &mockOrganizerReportUsecase{}, &logBuf, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/revenue?startDate=2026-12-01&endDate=2026-12-02&organizerId="+orgID.String()+"&page=2&limit=25", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, true, body["success"])
	require.NotNil(t, adminUC.lastFilter.OrganizerID)
	assert.Equal(t, orgID, *adminUC.lastFilter.OrganizerID)
	assert.Equal(t, 2, adminUC.lastFilter.Page)
	assert.Equal(t, 25, adminUC.lastFilter.Limit)

	exportReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/revenue/export", nil)
	exportReq.Header.Set("X-Request-ID", "csv-req-99")
	exportW := httptest.NewRecorder()
	router.ServeHTTP(exportW, exportReq)

	require.Equal(t, http.StatusOK, exportW.Code)
	assert.Contains(t, exportW.Header().Get("Content-Type"), "text/csv")
	assert.Contains(t, exportW.Header().Get("Content-Disposition"), "admin-revenue-report-")
	csvText := exportW.Body.String()
	assert.True(t, len(csvText) > 3)
	assert.Contains(t, csvText, "' =CMD('calc')")
	assert.Contains(t, csvText, "'+SUM(A1:A2)")
	assert.Contains(t, csvText, "'=HYPERLINK")
	respReqID := exportW.Header().Get("X-Request-ID")
	require.NotEmpty(t, respReqID)
	assert.Contains(t, logBuf.String(), `"request_id":"`+respReqID+`"`)
}

func TestReportHandler_OrganizerScopeIgnoresOrganizerIdParamAndMapsErrors(t *testing.T) {
	userID := uuid.New()
	spoofOrgID := uuid.New()
	orgUC := &mockOrganizerReportUsecase{
		revenueErr: domain.ErrUnauthorizedReportAccess,
		eventPerfRes: &domain.EventPerformanceReportResult{
			Summary: domain.EventPerformanceReportSummary{Currency: "INR"},
			Events:  []domain.EventPerformanceReportItem{},
		},
	}

	router := setupReportTestRouter(&mockAdminReportUsecase{}, orgUC, nil, &userID)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/organizers/reports/events?organizerId="+spoofOrgID.String(), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, userID, orgUC.lastUserID)
	assert.Nil(t, orgUC.lastFilter.OrganizerID)

	forbiddenReq := httptest.NewRequest(http.MethodGet, "/api/v1/organizers/reports/revenue", nil)
	forbiddenW := httptest.NewRecorder()
	router.ServeHTTP(forbiddenW, forbiddenReq)
	require.Equal(t, http.StatusForbidden, forbiddenW.Code)
}

func TestReportHandler_RejectsMalformedParameters(t *testing.T) {
	router := setupReportTestRouter(&mockAdminReportUsecase{}, &mockOrganizerReportUsecase{}, nil, nil)

	badUUIDReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/revenue?eventId=not-a-uuid", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, badUUIDReq)
	require.Equal(t, http.StatusBadRequest, w.Code)

	badDateReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/revenue?startDate=bad-date", nil)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, badDateReq)
	require.Equal(t, http.StatusBadRequest, w2.Code)
}

func TestReportHandler_CalendarDateParsingUsesAppTimezone(t *testing.T) {
	istLoc, err := domain.LoadEventLocation(domain.DefaultAppTimezone)
	require.NoError(t, err)

	adminUC := &mockAdminReportUsecase{
		eventPerfRes: &domain.EventPerformanceReportResult{
			Summary: domain.EventPerformanceReportSummary{Currency: "INR"},
			Events:  []domain.EventPerformanceReportItem{},
		},
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler(nil))
	h := NewReportHandler(adminUC, &mockOrganizerReportUsecase{}, nil)
	h.SetAppLocation(istLoc)
	r.GET("/api/v1/admin/reports/events", h.GetAdminEventPerformanceReport)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/events?startDate=2026-12-03&endDate=2026-12-03", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	require.NotNil(t, adminUC.lastFilter.StartDate)
	require.NotNil(t, adminUC.lastFilter.EndDate)
	assert.Equal(t, "2026-12-03", adminUC.lastFilter.StartDate.In(istLoc).Format("2006-01-02"))
	assert.Equal(t, "2026-12-03", adminUC.lastFilter.EndDate.In(istLoc).Format("2006-01-02"))
	assert.Equal(t, time.Date(2026, 12, 2, 18, 30, 0, 0, time.UTC), adminUC.lastFilter.StartDate.UTC())
	assert.Equal(t, time.Date(2026, 12, 3, 18, 29, 59, 999_999_999, time.UTC), adminUC.lastFilter.EndDate.UTC())

	// Explicit RFC3339 instant must still be preserved verbatim in UTC.
	rfcReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/events?startDate=2026-12-03T00:00:00Z&endDate=2026-12-03T12:00:00Z", nil)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, rfcReq)
	require.Equal(t, http.StatusOK, w2.Code)
	assert.Equal(t, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), adminUC.lastFilter.StartDate.UTC())
	assert.Equal(t, time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC), adminUC.lastFilter.EndDate.UTC())
}
