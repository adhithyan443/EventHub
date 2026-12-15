package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/delivery/http/handler"
	"github.com/adhithyan443/EventHub/backend/internal/delivery/http/middleware"
	"github.com/adhithyan443/EventHub/backend/internal/domain"
	"github.com/adhithyan443/EventHub/backend/internal/token"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func setupRouter(
	logger *slog.Logger,
	frontendURL string,
	authHandler *handler.AuthHandler,
	organizerApplicationHandler *handler.OrganizerApplicationHandler,
	organizerProfileHandler *handler.OrganizerProfileHandler,
	organizerPaymentHandler *handler.OrganizerPaymentHandler,
	organizerSettlementHandler *handler.OrganizerSettlementHandler,
	organizerBookingHandler *handler.OrganizerBookingHandler,
	categoryHandler *handler.CategoryHandler,
	eventHandler *handler.EventHandler,
	seatLayoutHandler *handler.SeatLayoutHandler,
	reservationHandler *handler.ReservationHandler,
	checkoutHandler *handler.CheckoutHandler,
	bookingHandler *handler.BookingHandler,
	paymentHandler *handler.PaymentHandler,
	ticketHandler *handler.TicketHandler,
	adminPricingTaxHandler *handler.AdminPricingTaxHandler,
	adminUserHandler *handler.AdminUserHandler,
	adminOrganizerHandler *handler.AdminOrganizerHandler,
	adminEventHandler *handler.AdminEventHandler,
	adminPaymentHandler *handler.AdminPaymentHandler,
	adminSettlementHandler *handler.AdminSettlementHandler,
	adminDashboardHandler *handler.AdminDashboardHandler,
	adminLedgerHandler *handler.AdminLedgerHandler,
	adminBookingHandler *handler.AdminBookingHandler,
	adminSystemHandler *handler.AdminSystemHandler,
	reportHandler *handler.ReportHandler,
	profileHandler *handler.ProfileHandler,
	checkInHandler *handler.TicketCheckInHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
) (*gin.Engine, error) {
	origins, err := allowedOrigins(frontendURL)
	if err != nil {
		return nil, err
	}

	router := gin.New()

	// Global middleware.
	router.Use(

		cors.New(cors.Config{
			AllowOrigins: origins,
			AllowMethods: []string{
				http.MethodGet,
				http.MethodPost,
				http.MethodPut,
				http.MethodPatch,
				http.MethodDelete,
				http.MethodOptions,
			},
			AllowHeaders: []string{
				"Origin",
				"Content-Type",
				"Accept",
				"Authorization",
			},
			AllowCredentials: true,
		}),
		middleware.RequestID(),
		middleware.Logger(logger),
		middleware.Recovery(logger),
		middleware.ErrorHandler(logger),
	)

	registerHealthRoutes(router)
	registerAuthRoutes(router, authHandler, jwtService, logger)

	registerOrganizerRoutes(
		router,
		organizerApplicationHandler,
		organizerProfileHandler,
		organizerPaymentHandler,
		organizerSettlementHandler,
		organizerBookingHandler,
		reportHandler,
		eventHandler,
		seatLayoutHandler,
		checkInHandler,
		jwtService,
		userRepo,
	)

	registerAdminRoutes(
		router,
		organizerApplicationHandler,
		adminPricingTaxHandler,
		adminUserHandler,
		adminOrganizerHandler,
		adminEventHandler,
		adminPaymentHandler,
		adminSettlementHandler,
		adminDashboardHandler,
		adminLedgerHandler,
		adminBookingHandler,
		adminSystemHandler,
		reportHandler,
		categoryHandler,
		jwtService,
		userRepo,
	)
	registerCategoryRoutes(router, categoryHandler)
	registerPublicPricingRoutes(router, adminPricingTaxHandler)
	registerPublicEventRoutes(router, eventHandler, seatLayoutHandler)
	registerReservationRoutes(router, reservationHandler, jwtService, userRepo)
	registerCheckoutRoutes(router, checkoutHandler, jwtService, userRepo)
	registerBookingRoutes(router, bookingHandler, jwtService, userRepo)
	registerPaymentRoutes(router, paymentHandler, jwtService, userRepo)
	registerTicketRoutes(router, ticketHandler, jwtService, userRepo)
	registerProfileRoutes(router, profileHandler, jwtService, userRepo, logger)

	return router, nil
}

// allowedOrigins validates FRONTEND_URL and returns exact-match CORS origins.
// Wildcards and malformed origins are rejected instead of falling back.
func allowedOrigins(frontendURL string) ([]string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(frontendURL), "/")
	if trimmed == "" {
		return nil, fmt.Errorf("invalid FRONTEND_URL: origin cannot be empty")
	}
	if strings.Contains(trimmed, "*") {
		return nil, fmt.Errorf("invalid FRONTEND_URL %q: wildcard origins are not allowed", frontendURL)
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid FRONTEND_URL %q: %w", frontendURL, err)
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("invalid FRONTEND_URL %q: scheme must be http or https", frontendURL)
	}
	if parsed.Hostname() == "" {
		return nil, fmt.Errorf("invalid FRONTEND_URL %q: hostname is required", frontendURL)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, fmt.Errorf("invalid FRONTEND_URL %q: must be an origin without path, query, or userinfo", frontendURL)
	}

	return []string{scheme + "://" + parsed.Host}, nil
}

func registerHealthRoutes(router *gin.Engine) {
	healthHandler := func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{
			"status": "ok",
		})
	}
	router.GET("/health", healthHandler)
	router.GET("/api/v1/health", healthHandler)
}

func registerAuthRoutes(
	router *gin.Engine,
	authHandler *handler.AuthHandler,
	jwtService *token.JWTService,
	logger *slog.Logger,
) {
	rateLimiter := middleware.NewRateLimiter(
		5,
		time.Minute,
		logger,
	)

	api := router.Group("/api/v1")
	auth := api.Group("/auth")

	// Public authentication endpoints.
	auth.POST(
		"/register",
		rateLimiter.Middleware(),
		authHandler.Register,
	)

	auth.POST(
		"/verify-otp",
		rateLimiter.Middleware(),
		authHandler.VerifyOTP,
	)

	auth.POST(
		"/resend-otp",
		rateLimiter.Middleware(),
		authHandler.ResendOTP,
	)

	auth.POST(
		"/login",
		rateLimiter.Middleware(),
		authHandler.Login,
	)

	auth.POST(
		"/forgot-password",
		rateLimiter.Middleware(),
		authHandler.ForgotPassword,
	)

	auth.POST(
		"/reset-password",
		authHandler.ResetPassword,
	)

	auth.GET(
		"/google",
		authHandler.GoogleLogin,
	)

	auth.GET(
		"/google/callback",
		authHandler.GoogleCallback,
	)

	// Token endpoints.
	auth.POST(
		"/refresh-token",
		authHandler.RefreshToken,
	)

	auth.POST(
		"/logout",
		middleware.Auth(jwtService),
		authHandler.Logout,
	)

	// Authenticated user endpoint.
	auth.GET(
		"/me",
		middleware.Auth(jwtService),
		authHandler.Me,
	)
}

func registerOrganizerRoutes(
	router *gin.Engine,
	organizerApplicationHandler *handler.OrganizerApplicationHandler,
	organizerProfileHandler *handler.OrganizerProfileHandler,
	organizerPaymentHandler *handler.OrganizerPaymentHandler,
	organizerSettlementHandler *handler.OrganizerSettlementHandler,
	organizerBookingHandler *handler.OrganizerBookingHandler,
	reportHandler *handler.ReportHandler,
	eventHandler *handler.EventHandler,
	seatLayoutHandler *handler.SeatLayoutHandler,
	checkInHandler *handler.TicketCheckInHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
) {
	api := router.Group("/api/v1")

	organizer := api.Group("/organizers")
	organizer.Use(
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
		// middleware.RequireRole("ORGANIZER"),
	)

	// Customer organizer-application endpoints.
	organizer.POST(
		"/apply",
		organizerApplicationHandler.SubmitApplication,
	)

	organizer.GET(
		"/application",
		organizerApplicationHandler.GetMyApplication,
	)

	organizer.GET(
		"/profile",
		organizerProfileHandler.GetProfile,
	)

	organizer.PUT(
		"/profile",
		organizerProfileHandler.UpdateProfile,
	)

	organizer.POST(
		"/profile/logo",
		organizerProfileHandler.UploadLogo,
	)

	organizer.DELETE(
		"/profile/logo",
		organizerProfileHandler.RemoveLogo,
	)

	// Organizer payment endpoints (protected by role ORGANIZER).
	if organizerPaymentHandler != nil {
		payments := organizer.Group("/payments")
		payments.Use(middleware.RequireRole("ORGANIZER"))
		{
			payments.GET("/overview", organizerPaymentHandler.GetPaymentOverview)
			payments.GET("/summary-by-event", organizerPaymentHandler.GetEventPaymentSummaries)
			payments.GET("", organizerPaymentHandler.ListPayments)
		}
	}

	// Organizer settlement endpoints (protected by role ORGANIZER).
	if organizerSettlementHandler != nil {
		settlements := organizer.Group("/settlements")
		settlements.Use(middleware.RequireRole("ORGANIZER"))
		{
			settlements.GET("/balance", organizerSettlementHandler.GetBalance)
			settlements.POST("", organizerSettlementHandler.RequestSettlement)
			settlements.GET("", organizerSettlementHandler.ListSettlements)
			settlements.GET("/:id", organizerSettlementHandler.GetSettlement)
		}
	}

	// Organizer booking & attendee endpoints (protected by role ORGANIZER).
	if organizerBookingHandler != nil {
		bookings := organizer.Group("/bookings")
		bookings.Use(middleware.RequireRole("ORGANIZER"))
		{
			bookings.GET("/stats", organizerBookingHandler.GetBookingStats)
			bookings.GET("", organizerBookingHandler.ListBookings)
			bookings.GET("/:id", organizerBookingHandler.GetBookingDetail)
		}

		attendees := organizer.Group("/attendees")
		attendees.Use(middleware.RequireRole("ORGANIZER"))
		{
			attendees.GET("/stats", organizerBookingHandler.GetAttendeeStats)
			attendees.GET("/export", organizerBookingHandler.ExportAttendees)
			attendees.GET("", organizerBookingHandler.ListAttendees)
		}
	}

	// Organizer reporting & CSV export endpoints (protected by role ORGANIZER).
	if reportHandler != nil {
		reports := organizer.Group("/reports")
		reports.Use(middleware.RequireRole("ORGANIZER"))
		{
			reports.GET("/revenue", reportHandler.GetOrganizerRevenueReport)
			reports.GET("/revenue/export", reportHandler.ExportOrganizerRevenueReport)
			reports.GET("/events", reportHandler.GetOrganizerEventPerformanceReport)
			reports.GET("/events/export", reportHandler.ExportOrganizerEventPerformanceReport)
			reports.GET("/bookings", reportHandler.GetOrganizerBookingReport)
			reports.GET("/bookings/export", reportHandler.ExportOrganizerBookingReport)
			reports.GET("/attendees", reportHandler.GetOrganizerAttendeeReport)
			reports.GET("/attendees/export", reportHandler.ExportOrganizerAttendeeReport)
		}
	}

	// Ticket check-in endpoint (protected by role ORGANIZER).
	if checkInHandler != nil {
		eventCheckIn := organizer.Group("/events")
		eventCheckIn.Use(middleware.RequireRole("ORGANIZER"))

		eventCheckIn.POST(
			"/:eventId/check-in",
			checkInHandler.CheckIn,
		)
		eventCheckIn.POST(
			"/:eventId/check-in/manual/lookup",
			checkInHandler.LookupManualBooking,
		)
		eventCheckIn.POST(
			"/:eventId/check-in/manual/confirm",
			checkInHandler.ConfirmManualBooking,
		)
	}
	// Organizer event endpoints.
	organizer.POST(
		"/events",
		eventHandler.CreateEvent,
	)

	organizer.POST(
		"/events/:eventId/seat-layout",
		seatLayoutHandler.CreateSeatLayout,
	)

	organizer.PUT(
		"/events/:eventId/seat-layout",
		seatLayoutHandler.UpdateSeatLayout,
	)

	organizer.PUT(
		"/events/:eventId",
		eventHandler.UpdateEvent,
	)

	organizer.DELETE(
		"/events/:eventId",
		eventHandler.DeleteEvent,
	)

	organizer.GET(
		"/events",
		eventHandler.GetMyEvents,
	)

	organizer.GET(
		"/events/:eventId",
		eventHandler.GetEventDetails,
	)

	organizer.PATCH(
		"/events/:eventId/publish",
		eventHandler.PublishEvent,
	)

	organizer.POST(
		"/events/:eventId/cancel",
		eventHandler.CancelEvent,
	)

	organizer.PATCH(
		"/events/:eventId/cancel",
		eventHandler.CancelEvent,
	)

	organizer.GET(
		"/events/:eventId/cancellation",
		eventHandler.GetEventCancellationStatus,
	)

	organizer.GET(
		"/events/:eventId/cancellation-preview",
		eventHandler.GetCancellationPreview,
	)
}

func registerAdminRoutes(
	router *gin.Engine,
	organizerApplicationHandler *handler.OrganizerApplicationHandler,
	adminPricingTaxHandler *handler.AdminPricingTaxHandler,
	adminUserHandler *handler.AdminUserHandler,
	adminOrganizerHandler *handler.AdminOrganizerHandler,
	adminEventHandler *handler.AdminEventHandler,
	adminPaymentHandler *handler.AdminPaymentHandler,
	adminSettlementHandler *handler.AdminSettlementHandler,
	adminDashboardHandler *handler.AdminDashboardHandler,
	adminLedgerHandler *handler.AdminLedgerHandler,
	adminBookingHandler *handler.AdminBookingHandler,
	adminSystemHandler *handler.AdminSystemHandler,
	reportHandler *handler.ReportHandler,
	categoryHandler *handler.CategoryHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
) {
	api := router.Group("/api/v1")

	admin := api.Group("/admin")
	admin.Use(
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
		middleware.RequireRole("ADMIN"),
	)

	// Category management endpoints
	if categoryHandler != nil {
		categories := admin.Group("/categories")
		{
			categories.GET("", categoryHandler.AdminListCategories)
			categories.POST("", categoryHandler.AdminCreateCategory)
			categories.PUT("/:id", categoryHandler.AdminUpdateCategory)
			categories.PATCH("/:id/status", categoryHandler.AdminToggleStatus)
		}
	}

	// Dashboard analytics endpoint
	if adminDashboardHandler != nil {
		admin.GET("/dashboard", adminDashboardHandler.GetDashboard)
	}

	// Financial Ledger endpoints
	if adminLedgerHandler != nil {
		ledger := admin.Group("/ledger")
		{
			ledger.GET("/overview", adminLedgerHandler.GetFinancialOverview)
			ledger.GET("/journals", adminLedgerHandler.ListJournals)
			ledger.GET("/journals/:id", adminLedgerHandler.GetJournal)
		}

		finance := admin.Group("/finance")
		{
			finance.GET("/overview", adminLedgerHandler.GetFinancialOverview)
		}
	}

	// Settlement management endpoints
	if adminSettlementHandler != nil {
		settlements := admin.Group("/settlements")
		{
			settlements.GET("", adminSettlementHandler.ListSettlements)
			settlements.GET("/:id", adminSettlementHandler.GetSettlement)
			settlements.POST("/:id/approve", adminSettlementHandler.ApproveSettlement)
			settlements.POST("/:id/reject", adminSettlementHandler.RejectSettlement)
			settlements.POST("/:id/retry", adminSettlementHandler.RetrySettlement)
		}
	}

	// Booking & Attendee management endpoints
	if adminBookingHandler != nil {
		bookings := admin.Group("/bookings")
		{
			bookings.GET("/stats", adminBookingHandler.GetBookingStats)
			bookings.GET("", adminBookingHandler.ListBookings)
			bookings.GET("/:id", adminBookingHandler.GetBookingDetail)
		}

		attendees := admin.Group("/attendees")
		{
			attendees.GET("/stats", adminBookingHandler.GetAttendeeStats)
			attendees.GET("", adminBookingHandler.ListAttendees)
		}
	}

	// System Monitoring endpoints
	if adminSystemHandler != nil {
		system := admin.Group("/system")
		{
			system.GET("/logs", adminSystemHandler.GetLogs)
		}
	}

	// Reporting & CSV export endpoints
	if reportHandler != nil {
		reports := admin.Group("/reports")
		{
			reports.GET("/revenue", reportHandler.GetAdminRevenueReport)
			reports.GET("/revenue/export", reportHandler.ExportAdminRevenueReport)
			reports.GET("/bookings", reportHandler.GetAdminBookingReport)
			reports.GET("/bookings/export", reportHandler.ExportAdminBookingReport)
			reports.GET("/refunds", reportHandler.GetAdminRefundReport)
			reports.GET("/refunds/export", reportHandler.ExportAdminRefundReport)
			reports.GET("/events", reportHandler.GetAdminEventPerformanceReport)
			reports.GET("/events/export", reportHandler.ExportAdminEventPerformanceReport)
		}
	}

	// Payment management endpoints
	admin.GET("/payments/summary-by-event", adminPaymentHandler.GetEventPaymentSummaries)
	admin.GET("/payments", adminPaymentHandler.ListPayments)

	// User management endpoints
	admin.GET("/users", adminUserHandler.ListUsers)
	admin.GET("/users/:id", adminUserHandler.GetUser)
	admin.PATCH("/users/:id/block", adminUserHandler.BlockUser)
	admin.PATCH("/users/:id/unblock", adminUserHandler.UnblockUser)

	// Organizer management endpoints
	admin.GET("/organizers", adminOrganizerHandler.ListOrganizers)

	admin.GET(
		"/organizer-applications",
		organizerApplicationHandler.ListApplications,
	)

	admin.GET(
		"/organizer-applications/:id",
		organizerApplicationHandler.GetApplication,
	)

	admin.PATCH(
		"/organizer-applications/:id/approve",
		organizerApplicationHandler.ApproveApplication,
	)

	admin.PATCH(
		"/organizer-applications/:id/reject",
		organizerApplicationHandler.RejectApplication,
	)

	// Pricing and Tax configuration endpoints
	admin.GET("/pricing-tax", adminPricingTaxHandler.GetCurrentAndTimeline)
	admin.GET("/pricing-tax/history", adminPricingTaxHandler.GetHistory)
	admin.POST("/pricing-tax/publish", adminPricingTaxHandler.PublishImmediate)
	admin.POST("/pricing-tax/schedule", adminPricingTaxHandler.ScheduleFuture)
	admin.POST("/pricing-tax/scheduled/:id/cancel", adminPricingTaxHandler.CancelScheduled)

	// Event management endpoints
	admin.GET("/events", adminEventHandler.ListEvents)
	admin.GET("/events/:id", adminEventHandler.GetEventDetails)
	admin.PUT("/events/:id", adminEventHandler.UpdateEvent)
	admin.PATCH("/events/:id/publish", adminEventHandler.PublishEvent)
	admin.DELETE("/events/:id", adminEventHandler.DeleteEvent)
	admin.POST("/events/:id/cancel", adminEventHandler.CancelEvent)
	admin.PATCH("/events/:id/cancel", adminEventHandler.CancelEvent)
	admin.GET("/events/:id/cancellation", adminEventHandler.GetEventCancellationStatus)
	admin.GET("/events/:id/cancellation-preview", adminEventHandler.GetCancellationPreview)
}

func registerCategoryRoutes(
	router *gin.Engine,
	categoryHandler *handler.CategoryHandler,
) {
	api := router.Group("/api/v1")

	api.GET(
		"/categories",
		categoryHandler.GetCategories,
	)
}

func registerPublicPricingRoutes(
	router *gin.Engine,
	adminPricingTaxHandler *handler.AdminPricingTaxHandler,
) {
	api := router.Group("/api/v1")

	api.GET(
		"/pricing/active",
		adminPricingTaxHandler.GetPublicActiveConfiguration,
	)
}

func registerPublicEventRoutes(
	router *gin.Engine,
	eventHandler *handler.EventHandler,
	seatLayoutHandler *handler.SeatLayoutHandler,
) {
	api := router.Group("/api/v1")

	api.GET(
		"/events",
		eventHandler.ListPublicEvents,
	)

	api.GET(
		"/events/:eventId",
		eventHandler.GetPublicEventDetails,
	)

	api.GET(
		"/events/:eventId/seat-layout",
		seatLayoutHandler.GetPublicSeatLayout,
	)
}

func registerReservationRoutes(
	router *gin.Engine,
	reservationHandler *handler.ReservationHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
) {
	api := router.Group("/api/v1")

	api.POST(
		"/events/:eventId/reservations",
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
		reservationHandler.CreateReservation,
	)

	api.POST(
		"/bookings/reserve",
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
		reservationHandler.CreateReservation,
	)

	api.DELETE(
		"/reservations/:reservationId",
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
		reservationHandler.CancelReservation,
	)
}

func registerCheckoutRoutes(
	router *gin.Engine,
	checkoutHandler *handler.CheckoutHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
) {
	api := router.Group("/api/v1")
	api.Use(
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
	)

	api.POST("/bookings/checkout", checkoutHandler.CreateCheckout)
}

func registerPaymentRoutes(
	router *gin.Engine,
	paymentHandler *handler.PaymentHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
) {
	api := router.Group("/api/v1")

	// Public payment webhook endpoint - verified cryptographically via Razorpay HMAC signature.
	api.POST("/payments/webhook", paymentHandler.RazorpayWebhook)

	payments := api.Group("/payments")
	payments.Use(
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
	)

	payments.POST("", paymentHandler.CreatePayment)

	payments.POST("/verify", paymentHandler.VerifyPayment)
}

func registerTicketRoutes(
	router *gin.Engine,
	ticketHandler *handler.TicketHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
) {
	tickets := router.Group("/api/v1/tickets")
	tickets.Use(
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
	)

	tickets.GET("", ticketHandler.GetMyTickets)
	tickets.GET("/:id", ticketHandler.GetMyTicket)
	tickets.GET("/:id/qr", ticketHandler.GetMyTicketQR)
	tickets.GET("/:id/download", ticketHandler.DownloadTicketPDF)
}

func registerBookingRoutes(
	router *gin.Engine,
	bookingHandler *handler.BookingHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
) {
	bookings := router.Group("/api/v1/bookings")
	bookings.Use(
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
	)

	bookings.GET("", bookingHandler.GetMyBookings)
	bookings.GET("/:id", bookingHandler.GetBookingByID)
	bookings.GET("/:id/meeting-link", bookingHandler.GetBookingMeetingAccess)
	bookings.GET("/:id/refunds", bookingHandler.GetBookingRefunds)
	bookings.POST("/:id/refunds/:refundId/retry", bookingHandler.RetryBookingRefund)
	bookings.POST("/:id/cancel", bookingHandler.CancelBooking)
	bookings.GET("/:id/qr", bookingHandler.GetBookingQR)
	bookings.GET("/:id/download", bookingHandler.DownloadBookingPDF)
	bookings.GET("/:id/invoice", bookingHandler.GetBookingInvoice)
	bookings.GET("/:id/invoice/download", bookingHandler.DownloadBookingInvoicePDF)
}

func registerProfileRoutes(
	router *gin.Engine,
	profileHandler *handler.ProfileHandler,
	jwtService *token.JWTService,
	userRepo domain.UserRepository,
	logger *slog.Logger,
) {
	rateLimiter := middleware.NewRateLimiter(
		5,
		time.Minute,
		logger,
	)

	profile := router.Group("/api/v1/profile")
	profile.Use(
		middleware.Auth(jwtService),
		middleware.RequireActiveUser(userRepo),
	)

	profile.GET("", profileHandler.GetProfile)
	profile.PUT("", profileHandler.UpdateProfile)
	profile.PUT("/password", rateLimiter.Middleware(), profileHandler.UpdatePassword)
	profile.POST("/email/request-change", profileHandler.RequestEmailChange)
	profile.POST("/email/resend-otp", profileHandler.ResendEmailChangeOTP)
	profile.POST("/email/verify-change", profileHandler.VerifyEmailChange)
	profile.POST("/avatar", profileHandler.UploadAvatar)
	profile.DELETE("/avatar", profileHandler.RemoveAvatar)
}
