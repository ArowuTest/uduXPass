package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	appconfig "github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/infrastructure/email"
	"github.com/uduxpass/backend/internal/infrastructure/payments"
	"github.com/uduxpass/backend/internal/infrastructure/sms"
	"github.com/uduxpass/backend/internal/infrastructure/storage"
	"github.com/uduxpass/backend/internal/interfaces/http/handlers"
	"github.com/uduxpass/backend/internal/interfaces/http/middleware"
	adminusecase "github.com/uduxpass/backend/internal/usecases/admin"
	"github.com/uduxpass/backend/internal/usecases/auth"
	"github.com/uduxpass/backend/internal/usecases/comps"
	"github.com/uduxpass/backend/internal/usecases/events"
	"github.com/uduxpass/backend/internal/usecases/orders"
	organizerusecase "github.com/uduxpass/backend/internal/usecases/organizer"
	paymentservice "github.com/uduxpass/backend/internal/usecases/payments"
	"github.com/uduxpass/backend/internal/usecases/scanner"
	"github.com/uduxpass/backend/internal/usecases/sessions"
	"github.com/uduxpass/backend/internal/usecases/waitingroom"
	"github.com/uduxpass/backend/pkg/jwt"
	"github.com/uduxpass/backend/pkg/redisclient"
	"github.com/uduxpass/backend/pkg/security"
	"github.com/uduxpass/backend/pkg/ticketjwt"
)

// Config holds server configuration
type Config struct {
	Host               string
	Port               string
	Environment        string
	JWTSecret          string
	CORSAllowedOrigins string
}

func publicServiceError(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "request is invalid"
	case http.StatusNotFound:
		return "resource not found"
	case http.StatusConflict:
		return "request conflicts with the current resource state"
	default:
		return "request could not be completed"
	}
}

// Server represents the HTTP server
type Server struct {
	config     *Config
	router     *gin.Engine
	httpServer *http.Server
	dbManager  *database.DatabaseManager

	// Services
	jwtService           jwt.Service
	adminJWTService      jwt.Service // Fix: admin tokens carry audience=uduxpass:admin
	scannerJWTService    jwt.Service // Fix: scanner tokens carry audience=uduxpass:scanner
	organizerJWTService  jwt.Service // organizer tokens carry audience=uduxpass:organizer
	passwordService      security.PasswordService
	authService          *auth.AuthService
	adminAuthService     *adminusecase.AdminAuthService
	eventService         *events.EventService
	orderService         *orders.OrderService
	paymentService       *paymentservice.PaymentService
	scannerAuthService   *scanner.ScannerAuthService
	organizerAuthService *organizerusecase.AuthService
	compService          *comps.CompService
	cfg                  *appconfig.Service
	waitingRoom          *waitingroom.Service
	refreshSessions      *sessions.Store

	// Middleware
	rbacMiddleware          *middleware.AdminAuthMiddleware
	organizerAuthMiddleware *middleware.OrganizerAuthMiddleware

	// Handlers
	authHandler      *handlers.AuthHandler
	adminHandler     *handlers.AdminHandlerExtended
	scannerHandler   *handlers.ScannerHandler
	organizerHandler *handlers.OrganizerHandler
	orderHandler     *handlers.OrderHandler
	uploadHandler    *handlers.UploadHandler
}

// NewServer creates a new HTTP server with proper dependency injection
func NewServer(config *Config, dbManager *database.DatabaseManager) *Server {
	// Initialize services
	// Separate signing domains prevent compromise of one principal type from
	// becoming a universal token-forging capability. Development/test may fall
	// back to JWT_SECRET; production-like environments require each value.
	jwtService := principalJWTService("JWT_USER", config.JWTSecret, jwt.AudienceUser)
	adminJWTService := principalJWTService("JWT_ADMIN", config.JWTSecret, jwt.AudienceAdmin)
	scannerJWTService := principalJWTService("JWT_SCANNER", config.JWTSecret, jwt.AudienceScanner)
	organizerJWTService := principalJWTService("JWT_ORGANIZER", config.JWTSecret, jwt.AudienceOrganizer)
	waitingRoomJWTSecret := principalJWTSecret("JWT_WAITING_ROOM_SECRET", config.JWTSecret)

	passwordService := security.NewBcryptPasswordService(security.BcryptConfig{
		Cost: 12, // ISSUE-024 fix: OWASP 2023 recommends min 12 (~250ms hash time)
	})

	// Admin-managed configuration (single source of truth over system_settings).
	// All operational values (booking fee, hold time, OTP params, lockout, comp cap,
	// etc.) are read from here — nothing operational is hardcoded.
	cfg := appconfig.New(dbManager.SystemSettings(), 30*time.Second)
	refreshSessions := sessions.NewStore(dbManager.GetDB().DB, envSecondsDuration("JWT_REFRESH_TTL", 7*24*time.Hour))

	// Initialize delivery services. Authentication depends only on the
	// sms.Sender contract; SMS_PROVIDER selects a registered adapter at composition
	// time. Termii is the first adapter and future providers require no auth changes.
	emailService := email.NewSMTPEmailService()
	smsSender, smsErr := sms.NewConfigured(os.Getenv)
	if smsErr != nil {
		panic(fmt.Sprintf("invalid SMS provider configuration: %v", smsErr))
	}
	if config.Environment == "production" && smsSender == nil {
		panic("SMS_PROVIDER must select a configured provider in production")
	}

	authService := auth.NewAuthService(
		dbManager.Users(),
		dbManager.OTPTokens(),
		jwtService,
		passwordService,
		smsSender,
		emailService,
		cfg,
		getEnv("GOOGLE_CLIENT_ID", ""),
	)

	totpIssuer := getEnv("TOTP_ISSUER", "uduXPass")
	adminAuthService := adminusecase.NewAdminAuthService(
		dbManager.AdminUsers(),
		adminJWTService, // Fix #6: admin tokens carry audience=uduxpass:admin
		passwordService,
		totpIssuer,
		cfg,
	)

	eventService := events.NewEventService(
		dbManager.Events(),
		dbManager.Tours(),
		dbManager.Organizers(),
		dbManager.TicketTiers(),
		dbManager.UnitOfWork(),
		emailService,
	)

	orderService := orders.NewOrderService(
		dbManager.Orders(),
		dbManager.OrderLines(),
		dbManager.InventoryHolds(),
		dbManager.Events(),
		dbManager.TicketTiers(),
		dbManager.Users(),
		dbManager.UnitOfWork(),
		cfg,
	)

	// Initialize payment providers
	// Keys are required for payment processing. Log a warning if missing (don't panic —
	// the server should start and serve non-payment endpoints regardless).
	paystackSecretKey := os.Getenv("PAYSTACK_SECRET_KEY")
	paystackPublicKey := os.Getenv("PAYSTACK_PUBLIC_KEY")
	if paystackSecretKey == "" || paystackPublicKey == "" {
		log.Println("WARNING: PAYSTACK_SECRET_KEY or PAYSTACK_PUBLIC_KEY not set — payment endpoints will fail")
	}
	apiBaseURL := getEnv("BASE_URL", "http://localhost:8080")
	_ = paystackPublicKey // stored for future use
	paystackProvider := payments.NewPaystackProvider(paystackSecretKey)

	// MoMo provider — ISSUE-022 fix: was incorrectly using Paystack secret key
	// and pointing to https://api.momo.com/v1 (not a real endpoint).
	// Now uses proper MoMoConfig with environment-based URL selection.
	momoProvider := payments.NewMoMoProvider(payments.MoMoConfig{
		APIUser:         getEnv("MOMO_API_USER", ""),
		APIKey:          getEnv("MOMO_API_KEY", ""),
		SubscriptionKey: getEnv("MOMO_SUBSCRIPTION_KEY", ""),
		Environment:     getEnv("MOMO_ENVIRONMENT", "sandbox"),
		CallbackURL:     getEnv("MOMO_CALLBACK_URL", strings.TrimRight(apiBaseURL, "/")+"/v1/webhooks/momo"),
	})

	// Initialize Redis client (optional — degrades gracefully when REDIS_URL is not set).
	// Used for payment initiation idempotency locks (SET NX).
	redisClient, redisErr := redisclient.New()
	if redisErr != nil {
		log.Printf("WARNING: Redis connection failed: %v — payment idempotency will rely on DB unique index only", redisErr)
	} else if redisClient == nil {
		log.Println("INFO: REDIS_URL not set — Redis idempotency guard disabled; DB unique index is active")
	} else {
		log.Println("INFO: Redis connected — payment idempotency SET NX guard active")
	}
	// Same client backs distributed per-IP rate limiting — nil is fine (each
	// call site falls back to its existing per-instance in-memory limiter).
	middleware.Init(redisClient)

	// Load RSA key pair for ticket JWT signing (RS256)
	// Private key: backend payment service only (signs tickets)
	// Public key:  scanner service only (verifies, cannot forge)
	ticketSigner, err := ticketjwt.LoadSignerFromEnv()
	if err != nil {
		panic(fmt.Sprintf("ticket signing key not set or invalid (configure TICKET_JWT_PRIVATE_KEY_PEM or TICKET_JWT_PRIVATE_KEY_FILE): %v\n"+
			"Run: go run ./cmd/genkeys to generate a key pair", err))
	}
	ticketVerifier := ticketjwt.NewVerifierFromSigner(ticketSigner)

	paymentService := paymentservice.NewPaymentService(
		dbManager.Payments(),
		dbManager.Orders(),
		dbManager.OrderLines(),
		dbManager.Tickets(),
		dbManager.InventoryHolds(),
		dbManager.Events(),
		dbManager.Users(), // ISSUE-014: userRepo for email verification gate
		momoProvider,
		*paystackProvider,
		dbManager.UnitOfWork(),
		emailService,
		ticketSigner,
		redisClient, // nil when REDIS_URL is not set; service degrades gracefully
	)

	scannerAuthService := scanner.NewScannerAuthService(
		dbManager,
		scannerJWTService, // Fix #6: scanner tokens carry audience=uduxpass:scanner
		ticketVerifier,
		cfg, // admin-managed scanner lockout thresholds
	)
	scannerOfflineAuthority, err := scanner.NewOfflineAuthorityService(dbManager, ticketVerifier)
	if err != nil {
		panic(fmt.Sprintf("scanner offline authority configuration is invalid: %v", err))
	}
	scannerDeviceAuthority, err := scanner.NewDeviceAuthorityService(dbManager)
	if err != nil {
		panic(fmt.Sprintf("scanner device authority configuration is invalid: %v", err))
	}

	organizerAuthService := organizerusecase.NewAuthService(
		dbManager.OrganizerUsers(),
		organizerJWTService, // organizer tokens carry audience=uduxpass:organizer
	)

	// Initialize handlers
	authHandler := handlers.NewAuthHandler(authService, refreshSessions)
	adminHandler := handlers.NewAdminHandlerExtended(
		adminAuthService,
		eventService,
		dbManager.Users(),
		dbManager.Orders(),
		dbManager.Tickets(),
		dbManager.ScannerUsers(),
		dbManager.Organizers(),
		dbManager.OrganizerUsers(),
		dbManager.Events(),
		dbManager.AdminUsers(),
		dbManager.TicketTiers(),
		dbManager.Tours(),
		dbManager.Analytics(),
		dbManager.SystemSettings(),
		emailService,
		refreshSessions,
	)
	creationCoordinator := events.NewCreationCoordinator(
		eventService, dbManager.EventCreationOperations(),
		dbManager.Events(), dbManager.AdminUsers(), cfg,
	)
	adminHandler.SetCreationCoordinator(creationCoordinator)
	scannerHandler := handlers.NewScannerHandler(
		scannerAuthService,
		dbManager,
		refreshSessions,
	)
	scannerHandler.SetOfflineAuthorityService(scannerOfflineAuthority)
	scannerHandler.SetDeviceAuthorityService(scannerDeviceAuthority)
	organizerHandler := handlers.NewOrganizerHandler(
		organizerAuthService,
		dbManager.Organizers(),
		dbManager.OrganizerUsers(),
		dbManager.Events(),
		dbManager.TicketTiers(),
		dbManager.Orders(),
		dbManager.Analytics(),
		cfg,
		refreshSessions,
	)

	// Complimentary ticket notifications use the same provider-neutral sender
	// selected for OTPs. Ticket issuance remains committed even if notification fails.
	compService := comps.NewCompService(
		dbManager.Events(),
		dbManager.TicketTiers(),
		dbManager.UnitOfWork(),
		ticketSigner,
		smsSender,
		auth.NormalizePhone,
	)

	// Set Gin mode based on environment
	if config.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	// Initialize storage provider.
	uploadDir := getEnv("UPLOAD_DIR", "./uploads")
	baseURL := getEnv("BASE_URL", fmt.Sprintf("http://localhost:%s", config.Port))
	mediaStore, storeErr := newStorageProvider(uploadDir, baseURL, config.Environment)
	if storeErr != nil {
		panic(fmt.Sprintf("failed to initialize storage: %v", storeErr))
	}

	// Waiting room (admission control for high-demand on-sales). Uses Redis when present
	// for multi-instance correctness; in-memory otherwise. Entry tokens are signed with the
	// JWT secret so they validate across instances.
	waitingRoomSvc := waitingroom.New(redisClient, cfg, waitingRoomJWTSecret)
	waitingRoomSvc.StartWorker(context.Background())

	// Payment reconciliation worker: re-verifies payments stuck in `pending`
	// (recovers lost webhooks) and flags provider-confirmed-but-expired orders for
	// admin resolution. Safe on multiple instances (completion is FOR UPDATE +
	// idempotent, provider verification is read-only). Toggle via the
	// payment_reconcile_enabled admin setting.
	go paymentservice.NewReconciler(paymentService, cfg).Run(context.Background())
	log.Println("[reconcile] payment reconciliation worker started")

	// Multiple API replicas can run the durable creation worker. PostgreSQL
	// SKIP LOCKED leases, attempt fencing and reserved Event/Tier IDs prevent
	// duplicate physical inventory after timeout or lost HTTP acknowledgements.
	go creationCoordinator.Run(context.Background())
	log.Println("[event-creation] durable assigned-seat worker started")

	server := &Server{
		config:                  config,
		router:                  gin.New(),
		dbManager:               dbManager,
		jwtService:              jwtService,
		adminJWTService:         adminJWTService,
		scannerJWTService:       scannerJWTService,
		organizerJWTService:     organizerJWTService,
		passwordService:         passwordService,
		authService:             authService,
		adminAuthService:        adminAuthService,
		eventService:            eventService,
		orderService:            orderService,
		paymentService:          paymentService,
		scannerAuthService:      scannerAuthService,
		organizerAuthService:    organizerAuthService,
		compService:             compService,
		cfg:                     cfg,
		waitingRoom:             waitingRoomSvc,
		refreshSessions:         refreshSessions,
		rbacMiddleware:          middleware.NewAdminAuthMiddleware(adminJWTService, dbManager.AdminUsers()),
		organizerAuthMiddleware: middleware.NewOrganizerAuthMiddleware(organizerJWTService, dbManager.OrganizerUsers()),
		authHandler:             authHandler,
		adminHandler:            adminHandler,
		scannerHandler:          scannerHandler,
		organizerHandler:        organizerHandler,
		orderHandler:            handlers.NewOrderHandler(orderService, paymentService, dbManager.Tickets()),
		uploadHandler:           handlers.NewUploadHandler(mediaStore),
	}

	server.setupMiddleware()
	server.setupRoutes()

	return server
}

// setupMiddleware configures middleware
func (s *Server) setupMiddleware() {
	// Recovery middleware
	s.router.Use(gin.Recovery())

	// Backward-compatible API prefix normalization. The canonical backend API is
	// /v1, but older frontend/Vercel configs used /api/v1.
	// NOTE: Gin matches routes before middleware runs, so we must use NoRoute
	// to catch /api/v1/* paths that didn't match any registered route.
	// This is set up in setupRoutes() after all routes are registered.

	// Logger middleware
	s.router.Use(gin.Logger())

	// Request ID — traces each request through logs
	s.router.Use(middleware.RequestID())

	// Security response headers (ISSUE-011 fix: was defined but never applied)
	s.router.Use(middleware.SecurityHeaders())

	// NOTE: SessionRevocationBeforeAccountChange is deliberately NOT registered
	// here as a global router.Use(). It depends on user_id/admin_id/organizer_user_id
	// already being set in the gin.Context, which only happens once the relevant
	// group's auth middleware has run. Gin executes engine-level middleware (this
	// setupMiddleware call) before any group-level middleware added later in
	// setupRoutes, so a global registration here would always run before auth and
	// silently never find a principal to revoke. It is instead attached per-group,
	// immediately after each group's auth middleware, in setupRoutes.

	// CORS middleware — ISSUE-012 fix: wildcard only in development, never production
	s.router.Use(func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")

		// Determine if origin is allowed
		allowOrigin := ""
		wildcardConfigured := false
		if s.config.CORSAllowedOrigins != "" {
			// Explicit whitelist from env var (comma-separated)
			// A single "*" entry means allow all origins (useful for public APIs)
			allowedOrigins := strings.Split(s.config.CORSAllowedOrigins, ",")
			for _, allowed := range allowedOrigins {
				trimmed := strings.TrimSpace(allowed)
				if trimmed == "*" {
					wildcardConfigured = true
					// Wildcard: reflect the request origin so the response is still
					// usable cross-origin, but credentials are never allowed for a
					// literal "*" config — see the Allow-Credentials check below.
					if origin != "" {
						allowOrigin = origin
					} else {
						allowOrigin = "*"
					}
					break
				}
				if trimmed == origin {
					allowOrigin = origin
					break
				}
			}
		} else {
			// No env var configured — derive safe defaults by environment
			switch s.config.Environment {
			case "development", "sandbox", "test":
				// Localhost origins allowed in dev/sandbox (wildcard avoided even here)
				devOrigins := []string{
					"http://localhost:3000",
					"http://localhost:5173",
					"http://localhost:8080",
					"http://localhost:3001",
				}
				for _, allowed := range devOrigins {
					if allowed == origin {
						allowOrigin = origin
						break
					}
				}
			default:
				// production / staging: reject any unconfigured origin
				// CORS_ALLOWED_ORIGINS must be set explicitly in .env
			}
		}

		// Set CORS headers if origin is allowed
		if allowOrigin != "" {
			c.Writer.Header().Set("Access-Control-Allow-Origin", allowOrigin)
			c.Writer.Header().Add("Vary", "Origin")
			c.Writer.Header().Add("Vary", "Access-Control-Request-Method")
			c.Writer.Header().Add("Vary", "Access-Control-Request-Headers")
			c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Writer.Header().Set("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-Requested-With, X-Refresh-Token, X-CSRF-Token, X-Queue-Token, Idempotency-Key")
			c.Writer.Header().Set("Access-Control-Max-Age", "43200") // 12 hours
			if c.Request.Header.Get("Access-Control-Request-Private-Network") == "true" {
				c.Writer.Header().Set("Access-Control-Allow-Private-Network", "true")
			}
			// Allow-Credentials: never when the config literally contains "*" (even
			// though a specific origin gets reflected in that case for usability) —
			// a wildcard CORS config should never also grant credentialed access.
			if allowOrigin != "*" && !wildcardConfigured {
				c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
			}
		}
		// HSTS — tell browsers to always use HTTPS (1 year)
		if s.config.Environment == "production" || s.config.Environment == "staging" {
			c.Writer.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		// Handle preflight requests
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	})
}

// setupRoutes configures all routes
func (s *Server) setupRoutes() {
	// Health check endpoint
	s.router.GET("/live", s.handleLive)
	s.router.GET("/health", s.handleHealth)
	s.router.GET("/ready", s.handleHealth)

	// Serve uploaded files as static assets
	if strings.EqualFold(getEnv("STORAGE_PROVIDER", "local"), "local") {
		s.router.Static("/uploads", getEnv("UPLOAD_DIR", "./uploads"))
	}

	// Backward-compatible /api/v1 → /v1 rewrite via NoRoute handler.
	// Must be registered BEFORE route groups so it catches unmatched /api/v1/* paths.
	s.router.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/v1/") || c.Request.URL.Path == "/api/v1" {
			c.Request.URL.Path = strings.TrimPrefix(c.Request.URL.Path, "/api")
			c.Request.URL.RawPath = ""
			// Reset params so Gin re-matches the rewritten path cleanly.
			c.Params = nil
			s.router.HandleContext(c)
			// Abort prevents the NoRoute handler from writing a second response
			// after HandleContext has already written one.
			c.Abort()
			return
		}
		c.JSON(404, gin.H{"error": "Not found"})
	})

	// API v1 routes
	v1 := s.router.Group("/v1")
	{
		// Public authentication routes
		auth := v1.Group("/auth")
		auth.Use(middleware.AuthRateLimit()) // ISSUE-006 fix: per-IP rate limiting on all auth endpoints
		{
			// Email authentication
			email := auth.Group("/email")
			{
				email.POST("/register", s.authHandler.RegisterEmailUser)
				email.POST("/login", s.authHandler.LoginEmailUser)
			}

			// GAP-1: Convenience aliases — frontend calls these shorter paths
			auth.POST("/register", s.authHandler.RegisterEmailUser) // alias for /auth/email/register
			auth.POST("/login", s.authHandler.LoginEmailUser)       // alias for /auth/email/login

			// Phone (mobile number) + OTP authentication — generic identity,
			// independent of MoMo payment. Sign-up and sign-in share this flow.
			phone := auth.Group("/phone")
			{
				phone.POST("/initiate", s.authHandler.InitiatePhoneAuth)
				phone.POST("/verify", s.authHandler.VerifyPhoneAuth)
			}

			// Google Sign-In — verifies a Google ID token (credential) and returns
			// an authenticated session (find-or-create by verified email).
			auth.POST("/google", s.authHandler.GoogleAuth)

			// MoMo authentication — backwards-compatible aliases for the phone flow
			// so existing clients keep working.
			momo := auth.Group("/momo")
			{
				momo.POST("/initiate", s.authHandler.InitiateMoMoAuth)
				momo.POST("/verify", s.authHandler.VerifyMoMoOTP)
			}

			// Token refresh
			auth.POST("/refresh", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "refresh_token", handlers.UserCSRFCookieName()), s.authHandler.RefreshToken)

			// GAP-1: User logout — clears HttpOnly refresh-token cookie
			auth.POST("/logout", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "refresh_token", handlers.UserCSRFCookieName()), s.handleUserLogout)
		}

		// Public events routes
		events := v1.Group("/events")
		{
			events.GET("", s.handleGetEvents)
			events.GET("/:id", s.handleGetEvent)
			events.GET("/:id/tiers", s.handleGetEventTiers) // GAP-8: explicit tiers endpoint
		}

		// Public categories route
		v1.GET("/categories", s.handleGetCategories)

		// Protected user routes
		user := v1.Group("/user")
		user.Use(s.authMiddleware())
		user.Use(s.SessionRevocationBeforeAccountChange())
		{
			user.GET("/profile", s.handleGetProfile)
			user.PUT("/profile", s.handleUpdateProfile)
			user.PUT("/password", s.handleUpdatePassword)
			user.POST("/sessions/revoke-all", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "refresh_token", handlers.UserCSRFCookieName()), s.handleUserLogoutAll)
			// OTP-verified email/phone changes (account-takeover protection). Per-IP rate
			// limit on top of auth so a logged-in user can't spam verification codes at
			// arbitrary email addresses / phone numbers (email/SMS bombing).
			user.POST("/profile/email/request", middleware.AuthRateLimit(), s.handleRequestEmailChange)
			user.POST("/profile/email/confirm", middleware.AuthRateLimit(), s.handleConfirmEmailChange)
			user.POST("/profile/phone/request", middleware.AuthRateLimit(), s.handleRequestPhoneChange)
			user.POST("/profile/phone/confirm", middleware.AuthRateLimit(), s.handleConfirmPhoneChange)
			user.GET("/orders", s.handleGetUserOrders)
			user.GET("/tickets", s.handleGetUserTickets)
			user.GET("/tickets/:ticketId", s.handleGetUserTicketByID)
		}

		// Order routes
		orders := v1.Group("/orders")
		orders.Use(s.authMiddleware())
		{
			orders.POST("", middleware.CheckoutRateLimit(), s.handleCreateOrder)
			orders.GET("/:id", s.handleGetOrder)
			orders.POST("/:id/cancel", s.handleCancelOrder)
			orders.GET("/:id/tickets", s.handleGetOrderTickets)
		}

		// Waiting room (admission control for high-demand on-sales)
		queue := v1.Group("/queue")
		queue.Use(s.authMiddleware())
		{
			queue.GET("/:eventId/status", s.handleQueueStatus)
			queue.POST("/:eventId/join", middleware.PrincipalRateLimit("queue-join", "user_id", 30, 40), s.handleQueueJoin)
		}

		// Payment routes
		payments := v1.Group("/payments")
		payments.Use(s.authMiddleware())
		{
			payments.POST("/initiate", middleware.CheckoutRateLimit(), s.handleInitiatePayment)
			payments.GET("/:id/verify", s.handleVerifyPayment)
			// MSISDN-probing endpoint — same rate limit tier as auth endpoints.
			payments.POST("/momo/eligibility", middleware.AuthRateLimit(), s.handleMomoEligibility)
		}

		// Webhook routes (no auth required — signature-verified instead). RateLimit()
		// here is a backstop against a flood of malformed/forged requests; legitimate
		// provider traffic (Paystack/MoMo) is nowhere near its 100/min ceiling.
		webhooks := v1.Group("/webhooks")
		webhooks.Use(middleware.RateLimit())
		{
			webhooks.POST("/momo", s.handleMomoWebhook)
			webhooks.POST("/paystack", s.handlePaystackWebhook)
		}

		// Scanner routes
		scanner := v1.Group("/scanner")
		{
			// Scanner authentication routes (no auth required)
			scannerAuth := scanner.Group("/auth")
			scannerAuth.Use(middleware.AuthRateLimit()) // per-IP throttle: scanner login was previously unthrottled
			{
				scannerAuth.POST("/login", s.scannerHandler.Login)
				scannerAuth.POST("/refresh", s.scannerHandler.RefreshToken)
			}

			// Protected scanner routes
			scannerProtected := scanner.Group("")
			scannerProtected.Use(s.scannerAuthMiddleware())
			{
				scannerProtected.POST("/logout", s.scannerHandler.Logout)
				scannerProtected.POST("/logout-all", s.handleScannerLogoutAll)
				scannerProtected.GET("/profile", s.scannerHandler.GetProfile)
				scannerProtected.GET("/events", s.scannerHandler.GetAssignedEvents)
				scannerProtected.POST("/devices", s.scannerHandler.RegisterDevice)
				scannerProtected.GET("/devices", s.scannerHandler.ListDevices)
				scannerProtected.POST("/session/start", s.requireScannerPermission(entities.ScannerPermissionScanTickets), s.scannerHandler.StartSession)
				scannerProtected.POST("/session/end", s.scannerHandler.EndSession)
				scannerProtected.GET("/session/current", s.scannerHandler.GetCurrentSession)
				scannerProtected.POST("/validate", middleware.PrincipalRateLimit("scanner-validate", "scanner_id", 300, 400), s.requireScannerPermission(entities.ScannerPermissionScanTickets), s.scannerHandler.ValidateTicket)
				// Offline support: pre-download manifest + batch-sync queued offline scans.
				scannerProtected.GET("/events/:eventId/manifest",
					s.requireScannerPermission(entities.ScannerPermissionScanTickets),
					s.requireScannerPermission(entities.ScannerPermissionBulkScan),
					s.scannerHandler.GetEventManifest)
				scannerProtected.POST("/validate/batch",
					middleware.PrincipalRateLimit("scanner-batch", "scanner_id", 30, 40),
					s.requireScannerPermission(entities.ScannerPermissionScanTickets),
					s.requireScannerPermission(entities.ScannerPermissionBulkScan),
					s.scannerHandler.ValidateBatch)
				scannerProtected.GET("/stats", s.scannerHandler.GetStats)
				scannerProtected.GET("/validation-history", s.scannerHandler.GetValidationHistory)
			}
		}

		// Organizer self-service portal routes. Organizers only ever act on their own
		// events/tiers/orders — no RBAC matrix, just ownership checks inside the handler
		// (see loadOwnEvent in organizer_handler.go).
		organizer := v1.Group("/organizer")
		{
			organizerAuth := organizer.Group("/auth")
			organizerAuth.Use(middleware.AuthRateLimit())
			{
				organizerAuth.POST("/logout", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "organizer_refresh_token", handlers.OrganizerCSRFCookieName()), s.handleOrganizerPortalLogout)
				organizerAuth.POST("/login", s.organizerHandler.Login)
				organizerAuth.POST("/refresh", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "organizer_refresh_token", handlers.OrganizerCSRFCookieName()), s.organizerHandler.RefreshToken)
			}

			organizerProtected := organizer.Group("")
			organizerProtected.Use(s.organizerAuthMiddleware.RequireAuth())
			organizerProtected.Use(s.SessionRevocationBeforeAccountChange())
			{
				// Password change is allowed even before the forced first-login reset
				// completes — it's how that reset happens.
				organizerProtected.POST("/auth/logout-all", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "organizer_refresh_token", handlers.OrganizerCSRFCookieName()), s.handleOrganizerLogoutAll)
				organizerProtected.POST("/auth/change-password", s.organizerHandler.ChangePassword)

				organizerGated := organizerProtected.Group("")
				organizerGated.Use(s.organizerAuthMiddleware.RequirePasswordChanged())
				{
					organizerGated.GET("/profile", s.organizerHandler.GetProfile)
					organizerGated.GET("/dashboard", s.organizerHandler.GetDashboard)

					organizerGated.GET("/events", s.organizerHandler.ListEvents)
					organizerGated.POST("/events", middleware.PrincipalRateLimit("organizer-event-write", "organizer_user_id", 30, 40), s.organizerHandler.CreateEvent)
					organizerGated.GET("/events/:id", s.organizerHandler.GetEvent)
					organizerGated.PATCH("/events/:id", s.organizerHandler.UpdateEvent)
					organizerGated.POST("/events/:id/submit", s.organizerHandler.SubmitEventForReview)

					organizerGated.GET("/events/:id/ticket-tiers", s.organizerHandler.ListTicketTiers)
					organizerGated.POST("/events/:id/ticket-tiers", s.organizerHandler.CreateTicketTier)
					organizerGated.PATCH("/events/:id/ticket-tiers/:tier_id", s.organizerHandler.UpdateTicketTier)
					organizerGated.DELETE("/events/:id/ticket-tiers/:tier_id", s.organizerHandler.DeleteTicketTier)

					organizerGated.GET("/orders", s.organizerHandler.ListOrders)
				}
			}
		}

		// Admin routes
		admin := v1.Group("/admin")
		{
			// Admin authentication routes (no auth required)
			adminAuth := admin.Group("/auth")
			adminAuth.Use(middleware.AuthRateLimit())
			{
				adminAuth.POST("/login", s.adminHandler.Login)
				adminAuth.POST("/refresh", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "admin_refresh_token", handlers.AdminCSRFCookieName()), s.adminHandler.RefreshToken)
			}

			// Admin auth protected routes (token required)
			adminAuthProtected := admin.Group("/auth")
			adminAuthProtected.Use(s.adminAuthMiddleware())
			adminAuthProtected.Use(s.SessionRevocationBeforeAccountChange())
			{
				adminAuthProtected.GET("/me", s.adminHandler.GetProfile)
				adminAuthProtected.POST("/logout", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "admin_refresh_token", handlers.AdminCSRFCookieName()), s.handleAdminPortalLogout)
				adminAuthProtected.POST("/logout-all", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "admin_refresh_token", handlers.AdminCSRFCookieName()), s.handleAdminLogoutAll)
				adminAuthProtected.POST("/change-password", s.handleAdminChangePassword)
				// TOTP 2FA enrollment endpoints
				adminAuthProtected.POST("/2fa/enroll", s.handleAdminTOTPEnroll)
				adminAuthProtected.POST("/2fa/verify-enroll", s.handleAdminTOTPVerifyEnroll)
				adminAuthProtected.POST("/2fa/disable", s.handleAdminTOTPDisable)
				adminAuthProtected.POST("/totp/setup", s.handleAdminTOTPEnroll)
				adminAuthProtected.POST("/totp/verify", s.handleAdminTOTPVerifyEnroll)
				adminAuthProtected.POST("/totp/disable", s.handleAdminTOTPDisable)
			}

			// Protected admin routes — all require authentication
			// Sub-groups add RBAC permission checks on top of the auth gate (Fix #3)
			adminProtected := admin.Group("")
			adminProtected.Use(s.adminAuthMiddleware())
			adminProtected.Use(s.SessionRevocationBeforeAccountChange())
			adminProtected.Use(middleware.AdminMutationAudit(s.dbManager.GetDB()))
			{
				// ── Event management ──────────────────────────────────────────────
				eventsView := adminProtected.Group("")
				eventsView.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionEventCreate, entities.PermissionEventEdit,
					entities.PermissionEventDelete, entities.PermissionEventPublish,
					entities.PermissionAnalyticsView,
				))
				{
					eventsView.GET("/events", s.adminHandler.GetEvents)
					eventsView.GET("/events/:id", s.adminHandler.GetEvent)
					eventsView.GET("/events/:id/analytics", s.adminHandler.GetEventAnalytics)
					eventsView.GET("/events/:id/ticket-tiers", s.adminHandler.ListTicketTiers)
				}

				eventsWrite := adminProtected.Group("")
				eventsWrite.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionEventCreate, entities.PermissionEventEdit,
				))
				{
					eventsWrite.POST("/events", middleware.PrincipalRateLimit("admin-event-create", "admin_id", 20, 25), s.adminHandler.CreateEvent)
					eventsWrite.GET("/events/creation-operations/:operationId", s.adminHandler.GetEventCreationStatus)
					eventsWrite.GET("/events/creation-operations/by-key/:key", s.adminHandler.GetEventCreationStatusByKey)
					eventsWrite.PUT("/events/:id", s.adminHandler.UpdateEvent)
					// Bulk-allocate complimentary tickets to a list of MSISDNs (partner events).
					eventsWrite.POST("/events/:id/comp-tickets", middleware.PrincipalRateLimit("admin-comp-tickets", "admin_id", 20, 25), s.handleAdminAllocateFreeTickets)
					eventsWrite.POST("/events/:id/ticket-tiers", s.adminHandler.CreateTicketTier)
					eventsWrite.PATCH("/events/:id/ticket-tiers/:tier_id", s.adminHandler.UpdateTicketTier)
				}

				eventsDelete := adminProtected.Group("")
				eventsDelete.Use(s.rbacMiddleware.RequirePermission(entities.PermissionEventDelete))
				{
					eventsDelete.DELETE("/events/:id", s.adminHandler.DeleteEvent)
					eventsDelete.DELETE("/events/:id/ticket-tiers/:tier_id", s.adminHandler.DeleteTicketTier)
				}

				eventsPublish := adminProtected.Group("")
				eventsPublish.Use(s.rbacMiddleware.RequirePermission(entities.PermissionEventPublish))
				{
					eventsPublish.POST("/events/:id/publish", s.adminHandler.PublishEvent)
					eventsPublish.POST("/events/:id/start-sale", s.adminHandler.StartEventSale)
				}

				// ── User management ───────────────────────────────────────────────
				usersGroup := adminProtected.Group("")
				usersGroup.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionUserManagement, entities.PermissionCustomerView,
					entities.PermissionCustomerEdit,
				))
				{
					usersGroup.GET("/users", s.adminHandler.GetUsers)
					usersGroup.POST("/users", s.adminHandler.CreateUser)
					usersGroup.GET("/users/:id", s.adminHandler.GetUser)
					usersGroup.PUT("/users/:id", s.adminHandler.UpdateUser)
					usersGroup.DELETE("/users/:id", s.adminHandler.DeleteUser)
					usersGroup.POST("/users/:id/verify-email", s.adminHandler.VerifyUserEmail)
				}

				// ── Order management ──────────────────────────────────────────────
				ordersGroup := adminProtected.Group("")
				ordersGroup.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionOrderView, entities.PermissionOrderEdit,
					entities.PermissionOrderRefund, entities.PermissionOrderCancel,
				))
				{
					ordersGroup.GET("/orders", s.adminHandler.GetOrders)
					ordersGroup.GET("/orders/:id", s.adminHandler.GetOrder)
					ordersGroup.GET("/orders/:id/refund-operation", s.handleAdminGetRefundOperation)
					ordersGroup.PUT("/orders/:id", s.adminHandler.UpdateOrder)
					ordersGroup.DELETE("/orders/:id", s.adminHandler.DeleteOrder)
					ordersGroup.POST(
						"/orders/:id/confirm-payment",
						s.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin),
						s.handleAdminConfirmPayment,
					)
					ordersGroup.POST(
						"/orders/:id/refund",
						s.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin),
						s.handleAdminRefundOrder,
					)
					ordersGroup.POST("/orders/:id/cancel", s.handleAdminCancelOrder)
				}

				// ── Payment resolution (paid-after-expiry queue) ──────────────────
				paymentsAdmin := adminProtected.Group("")
				paymentsAdmin.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionOrderView, entities.PermissionOrderRefund,
				))
				{
					paymentsAdmin.GET("/payments/resolution", s.handleAdminListResolution)
					paymentsAdmin.GET("/payments/overdue", s.handleAdminListOverduePayments)
					paymentsAdmin.POST(
						"/payments/:id/resolve",
						s.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin),
						s.handleAdminResolvePayment,
					)
				}

				// ── Ticket management ─────────────────────────────────────────────
				ticketsGroup := adminProtected.Group("")
				ticketsGroup.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionOrderView, entities.PermissionOrderEdit,
				))
				{
					ticketsGroup.GET("/tickets", s.adminHandler.GetTickets)
					ticketsGroup.GET("/tickets/:id", s.adminHandler.GetTicket)
					ticketsGroup.PUT("/tickets/:id", s.adminHandler.UpdateTicket)
					ticketsGroup.POST("/tickets/:id/validate", s.adminHandler.ValidateTicket)
				}

				// ── Analytics and reports ─────────────────────────────────────────
				analyticsGroup := adminProtected.Group("")
				analyticsGroup.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionAnalyticsView, entities.PermissionReportsGenerate,
				))
				{
					analyticsGroup.GET("/analytics/dashboard", s.adminHandler.GetDashboard)
					analyticsGroup.GET("/analytics/events", s.adminHandler.GetEventAnalytics)
					analyticsGroup.GET("/analytics/sales", s.adminHandler.GetSalesAnalytics)
					analyticsGroup.GET("/analytics/users", s.adminHandler.GetUserAnalytics)
				}

				// ── Scanner user management ───────────────────────────────────────
				scannerMgmt := adminProtected.Group("")
				scannerMgmt.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionScannerView, entities.PermissionScannerManage,
					entities.PermissionEventCreate, entities.PermissionEventEdit,
					entities.PermissionAdminManagement,
				))
				{
					scannerMgmt.GET("/scanner-users", s.adminHandler.GetScannerUsers)
					scannerMgmt.POST("/scanner-users", s.adminHandler.CreateScannerUser)
					scannerMgmt.GET("/scanner-users/:id", s.adminHandler.GetScannerUser)
					scannerMgmt.PUT("/scanner-users/:id", s.adminHandler.UpdateScannerUser)
					scannerMgmt.DELETE("/scanner-users/:id", s.adminHandler.DeleteScannerUser)
					scannerMgmt.POST("/scanner-users/:id/reset-password", s.adminHandler.ResetScannerUserPassword)
					scannerMgmt.PUT("/scanner-users/:id/status", s.adminHandler.UpdateScannerUserStatus)
					scannerMgmt.GET("/scanner-users/:id/events", s.adminHandler.GetScannerUserEvents)
					scannerMgmt.GET("/scanner-users/:id/validations", s.adminHandler.GetScannerUserValidations)
					scannerMgmt.POST("/scanner-users/:id/events", s.adminHandler.AssignScannerUserEvent)
					scannerMgmt.DELETE("/scanner-users/:id/events/:eventId", s.adminHandler.UnassignScannerUserEvent)
					scannerMgmt.GET("/scanner-users/:id/devices", s.scannerHandler.ListScannerDevicesAdmin)
					scannerMgmt.POST("/scanner-users/:id/devices/:deviceId/approve", s.scannerHandler.ApproveScannerDeviceAdmin)
					scannerMgmt.POST("/scanner-users/:id/devices/:deviceId/revoke", s.scannerHandler.RevokeScannerDeviceAdmin)
				}

				// ── Admin user management ─────────────────────────────────────────
				adminMgmt := adminProtected.Group("")
				adminMgmt.Use(s.rbacMiddleware.RequirePermission(entities.PermissionAdminManagement))
				{
					adminMgmt.GET("/admin-users", s.adminHandler.GetAdminUsers)
					adminMgmt.GET("/admin-users/:id", s.adminHandler.GetAdminUser)
					adminMgmt.POST("/admin-users", s.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin), s.adminHandler.CreateAdminUser)
					adminMgmt.PUT("/admin-users/:id", s.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin), s.adminHandler.UpdateAdminUser)
					adminMgmt.PATCH("/admin-users/:id/status", s.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin), s.adminHandler.SetAdminUserStatus)
					adminMgmt.POST("/admin-users/:id/reset-password", s.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin), s.adminHandler.ResetAdminUserPassword)
				}

				// ── Organizer management ──────────────────────────────────────────
				orgGroup := adminProtected.Group("")
				orgGroup.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionOrganizerCreate, entities.PermissionOrganizerEdit,
					entities.PermissionOrganizerApprove,
				))
				{
					orgGroup.GET("/organizers", s.adminHandler.GetOrganizers)
					orgGroup.POST("/organizers", s.adminHandler.CreateOrganizer)
					orgGroup.PATCH("/organizers/:id", s.adminHandler.UpdateOrganizer)
					orgGroup.PATCH("/organizers/:id/status", s.adminHandler.UpdateOrganizerStatus)
					orgGroup.POST("/organizers/:id/reset-password", s.adminHandler.ResetOrganizerPassword)
				}

				// ── Settings ──────────────────────────────────────────────────────
				settingsGroup := adminProtected.Group("")
				settingsGroup.Use(s.rbacMiddleware.RequirePermission(entities.PermissionSystemSettings))
				{
					settingsGroup.GET("/settings", s.handleAdminGetSettings)
					settingsGroup.PUT("/settings", s.handleAdminUpdateSettings)
				}

				// ── CSV Export routes ─────────────────────────────────────────────
				exportGroup := adminProtected.Group("")
				exportGroup.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionReportsExport, entities.PermissionReportsGenerate,
				))
				exportGroup.Use(middleware.AdminSensitiveReadAudit(s.dbManager.GetDB()))
				exportGroup.Use(middleware.PrincipalRateLimit("admin-export", "admin_id", 10, 12))
				{
					exportGroup.GET("/export/users", s.adminHandler.ExportUsers)
					exportGroup.GET("/export/orders", s.adminHandler.ExportOrders)
					exportGroup.GET("/export/events", s.adminHandler.ExportEvents)
					exportGroup.GET("/export/tickets", s.adminHandler.ExportTickets)
				}

				// ── Tour management ───────────────────────────────────────────────
				toursGroup := adminProtected.Group("")
				toursGroup.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionEventCreate, entities.PermissionEventEdit,
				))
				{
					toursGroup.POST("/tours", s.adminHandler.CreateTour)
					toursGroup.GET("/tours", s.adminHandler.ListTours)
					toursGroup.GET("/tours/:id", s.adminHandler.GetTour)
					toursGroup.PUT("/tours/:id", s.adminHandler.UpdateTour)
					toursGroup.DELETE("/tours/:id", s.adminHandler.DeleteTour)
				}

				// ── Media upload ──────────────────────────────────────────────────
				uploadGroup := adminProtected.Group("")
				uploadGroup.Use(s.rbacMiddleware.RequireAnyPermission(
					entities.PermissionEventCreate, entities.PermissionEventEdit,
				))
				uploadGroup.Use(middleware.PrincipalRateLimit("admin-upload", "admin_id", 30, 40))
				{
					uploadGroup.POST("/upload", s.uploadHandler.UploadMedia)
					uploadGroup.DELETE("/upload", s.uploadHandler.DeleteMedia)
				}
			}
		}
	}

	// NOTE: a "backward-compatible" /admin/* route group (no /v1 prefix, no
	// prefix, no /v1) used to live here, guarded only by adminAuthMiddleware()
	// with none of the RequireAnyPermission checks the equivalent /v1/admin/*
	// routes have — any authenticated admin, regardless of role or granted
	// permissions, could read the full user/order data set through it. The
	// web admin's api client always calls through API_PREFIX = `${origin}/v1`
	// (see uduxpass-web/src/api/index.ts), so nothing ever actually depended
	// on the bare path; it was dead, unguarded surface and has been removed
	// rather than patched with the missing permission checks.
}

// Middleware functions

// authMiddleware validates JWT tokens for regular users
func (s *Server) authMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Extract token from Authorization header
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authorization header required"})
			c.Abort()
			return
		}

		// Check Bearer prefix
		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid authorization header format"})
			c.Abort()
			return
		}

		token := parts[1]

		// Validate token
		claims, err := s.jwtService.ValidateAccessToken(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
			c.Abort()
			return
		}

		// Set user context — snake_case keys (ISSUE-008 fix: was camelCase, inconsistent with middleware package)
		c.Set("user_id", claims.UserID)
		c.Set("user_role", claims.Role)

		c.Next()
	}
}

// adminMiddleware checks if user has admin role
func (s *Server) adminAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authorization header required"})
			c.Abort()
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid authorization header format"})
			c.Abort()
			return
		}

		token := parts[1]

		// Fix: validate with the admin JWT service so the audience claim
		// (uduxpass:admin) matches. Using s.jwtService (user audience) here
		// rejected every admin token with "token audience mismatch".
		claims, err := s.adminJWTService.ValidateAccessToken(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
			c.Abort()
			return
		}

		if claims.Role != "super_admin" && claims.Role != "admin" && claims.Role != "event_manager" && claims.Role != "support" && claims.Role != "analyst" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Admin access required"})
			c.Abort()
			return
		}

		// ISSUE-008 fix: snake_case keys consistent with middleware package
		c.Set("admin_id", claims.UserID)
		c.Set("admin_role", claims.Role)

		// Load the admin row every request and re-check account state from the DB
		// (not just from the token). This is the LIVE admin gate — the audited
		// middleware.AdminAuthMiddleware.RequireAuth() is not wired to routes, so
		// its IsActive/IsLocked/PermissionsExplicit checks were not actually in
		// force; they are enforced here on the path that runs.
		adminID, parseErr := uuid.Parse(claims.UserID)
		if parseErr != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
			c.Abort()
			return
		}
		admin, getErr := s.dbManager.AdminUsers().GetByID(c.Request.Context(), adminID)
		if getErr != nil {
			// Fail closed: a token whose admin account cannot be loaded (deleted,
			// or a transient DB error) must not be trusted with admin access.
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
			c.Abort()
			return
		}
		// Deactivated or locked admins lose access immediately, not only after the
		// short-lived access token expires.
		if !admin.IsActive {
			c.JSON(http.StatusForbidden, gin.H{"error": "Account deactivated"})
			c.Abort()
			return
		}
		if admin.IsLocked() {
			c.JSON(http.StatusLocked, gin.H{"error": "Account locked"})
			c.Abort()
			return
		}
		// Load permissions for the RBAC middlewares. Only fall back to role
		// defaults when this row's permissions have NEVER been explicitly written
		// by the application (legacy/seed rows). A deliberate zero-permission
		// lockdown (PermissionsExplicit = true, empty array) must never be
		// silently re-escalated to the role default set.
		perms := admin.Permissions
		if len(perms) == 0 && !admin.PermissionsExplicit {
			perms = entities.GetRolePermissions(admin.Role)
		}
		c.Set("admin_permissions", perms)
		c.Set("admin", admin)

		// Enforce must_change_password server-side. Seeded/default accounts (and
		// any admin flagged for reset) must change their password before doing
		// anything else; only the change-password endpoint is reachable until
		// the flag is cleared.
		if admin.MustChangePassword && !strings.HasSuffix(c.Request.URL.Path, "/change-password") {
			c.JSON(http.StatusForbidden, gin.H{
				"error": "password_change_required",
				"code":  "PASSWORD_CHANGE_REQUIRED",
			})
			c.Abort()
			return
		}

		c.Next()
	}
}

// scannerAuthMiddleware validates JWT tokens for scanner users
func (s *Server) scannerAuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Extract token from Authorization header
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Authorization header required"})
			c.Abort()
			return
		}

		// Check Bearer prefix
		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid authorization header format"})
			c.Abort()
			return
		}

		token := parts[1]

		// Validate token with the scanner JWT service so the audience claim
		// (uduxpass:scanner) matches. Using s.jwtService (user audience) here
		// rejected every scanner token with "token audience mismatch".
		claims, err := s.scannerJWTService.ValidateAccessToken(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
			c.Abort()
			return
		}

		// Check if role is scanner-related
		if claims.Role != "scanner" && claims.Role != "scanner_operator" && claims.Role != "scanner_supervisor" && claims.Role != "lead_scanner" {
			c.JSON(http.StatusForbidden, gin.H{"error": "Scanner access required"})
			c.Abort()
			return
		}

		// Parse scanner ID to UUID
		scannerID, err := uuid.Parse(claims.UserID)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid scanner ID"})
			c.Abort()
			return
		}

		// JWT proves identity only. Current Scanner authority is loaded from the
		// authoritative repository on every request; admission re-checks it again
		// under the same PostgreSQL transaction that redeems the ticket.
		if s.scannerAuthService == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "Scanner authority unavailable"})
			return
		}
		account, err := s.scannerAuthService.CurrentAuthority(c.Request.Context(), scannerID)
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, repositories.ErrScannerAuthorityDenied) {
				status = http.StatusForbidden
			}
			c.AbortWithStatusJSON(status, gin.H{"error": "Scanner authority unavailable or denied"})
			return
		}
		if account.ID != scannerID {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Scanner identity mismatch"})
			return
		}
		permissions, err := account.EffectivePermissions()
		if err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Scanner permissions invalid"})
			return
		}

		if claims.ScannerEpoch < 1 || claims.ScannerEpoch != account.OfflineAuthorityEpoch {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Scanner session revoked; sign in again"})
			return
		}
		c.Request = c.Request.WithContext(repositories.WithScannerBearer(c.Request.Context(), scannerID, claims.ScannerEpoch))
		c.Set("scanner_id", scannerID)
		c.Set("scanner_role", string(account.Role))
		c.Set("scanner_permissions", permissions)
		c.Set("scanner_authority_revision", account.AuthorityRevision)

		c.Next()
	}
}

// requireScannerPermission enforces a scanner permission set in the auth middleware.
// It makes the scanner role/permission model real: a scanner whose role lacks the
// required capability is denied with 403 instead of the permission being cosmetic.
func (s *Server) requireScannerPermission(permission entities.ScannerPermission) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, exists := c.Get("scanner_permissions")
		perms, _ := raw.([]string)
		if !exists {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Scanner permissions not found"})
			c.Abort()
			return
		}
		for _, p := range perms {
			if p == string(permission) {
				c.Next()
				return
			}
		}
		c.JSON(http.StatusForbidden, gin.H{
			"success":             false,
			"message":             "Insufficient permissions",
			"required_permission": string(permission),
		})
		c.Abort()
	}
}

// Handler functions (temporary implementations until proper handlers are connected)

// handleGetEventTiers returns active ticket tiers for a public event.
// GAP-8: provides the /v1/events/:id/tiers endpoint the frontend API client declares.
func (s *Server) handleGetEventTiers(c *gin.Context) {
	ctx := c.Request.Context()
	eventIDStr := c.Param("id")

	// Accept UUID or slug — mirrors handleGetEvent lookup logic
	var dbEvent *entities.Event
	var err error
	if eventID, parseErr := uuid.Parse(eventIDStr); parseErr == nil {
		dbEvent, err = s.dbManager.Events().GetByID(ctx, eventID)
	} else {
		dbEvent, err = s.dbManager.Events().GetBySlugAny(ctx, eventIDStr)
	}
	if err != nil {
		if isNotFoundError(err) {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load event"})
		}
		return
	}

	tiers, err := s.dbManager.TicketTiers().GetActiveByEvent(ctx, dbEvent.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load tiers"})
		return
	}

	type tierResp struct {
		ID          string  `json:"id"`
		Name        string  `json:"name"`
		Description *string `json:"description,omitempty"`
		Price       float64 `json:"price"`
		Currency    string  `json:"currency"`
		Quota       int     `json:"quota"`
		Sold        int     `json:"sold"`
		Available   int     `json:"available"`
		MinPerOrder int     `json:"min_per_order"`
		MaxPerOrder int     `json:"max_per_order"`
		SaleStart   *string `json:"sale_start,omitempty"`
		SaleEnd     *string `json:"sale_end,omitempty"`
		IsOnSale    bool    `json:"is_on_sale"`
	}
	out := make([]tierResp, len(tiers))
	for i, t := range tiers {
		avail := t.Quota - t.Sold
		if avail < 0 {
			avail = 0
		}
		var saleStart, saleEnd *string
		if t.SaleStart != nil {
			formatted := t.SaleStart.Format(time.RFC3339)
			saleStart = &formatted
		}
		if t.SaleEnd != nil {
			formatted := t.SaleEnd.Format(time.RFC3339)
			saleEnd = &formatted
		}
		out[i] = tierResp{
			ID:          t.ID.String(),
			Name:        t.Name,
			Description: t.Description,
			Price:       t.Price,
			Currency:    t.Currency,
			Quota:       t.Quota,
			Sold:        t.Sold,
			Available:   avail,
			MinPerOrder: t.MinPurchase,
			MaxPerOrder: t.MaxPurchase,
			SaleStart:   saleStart,
			SaleEnd:     saleEnd,
			IsOnSale:    t.IsOnSale(),
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// handleUserLogout clears the HttpOnly refresh-token cookie and confirms logout.
// GAP-1 fix: user-facing /auth/logout was missing — only admin and scanner had logout routes.
// GAP-2 fix: clears the refresh_token cookie so the browser cannot reuse it.
func (s *Server) handleUserLogout(c *gin.Context) {
	if token, err := c.Cookie("refresh_token"); err == nil && token != "" {
		if revokeErr := s.refreshSessions.RevokeToken(c.Request.Context(), token); revokeErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not revoke session"})
			return
		}
	}
	handlers.ClearUserRefreshTokenCookie(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "logged out"})
}

func (s *Server) handleLive(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":    "alive",
		"timestamp": time.Now().Format(time.RFC3339),
	})
}

func (s *Server) handleHealth(c *gin.Context) {
	// Check database health
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	dbHealthy := true
	if err := s.dbManager.Health(ctx); err != nil {
		dbHealthy = false
	}

	status := "healthy"
	httpStatus := http.StatusOK
	if !dbHealthy {
		status = "unhealthy"
		httpStatus = http.StatusServiceUnavailable
	}

	c.JSON(httpStatus, gin.H{
		"status":    status,
		"database":  dbHealthy,
		"timestamp": time.Now().Format(time.RFC3339),
	})
}

func (s *Server) handleGetEvents(c *gin.Context) {
	ctx := c.Request.Context()

	page, limit, paginationErr := handlers.ParsePaginationQuery(c, 1, 20, 100, 10_000)
	search, searchErr := handlers.ParseBoundedStringQuery(c, "search", 200)
	city, cityErr := handlers.ParseBoundedStringQuery(c, "city", 120)
	when, whenErr := handlers.ParseEnumQuery(c, "when", 16, "completed")
	cursorKind := "public-events-live"
	if when == "completed" {
		cursorKind = "public-events-completed"
	}
	cursor, cursorErr := handlers.ParseCursorQuery(c, cursorKind)
	keyset := cursor != nil || c.Query("pagination") == "cursor"
	if paginationErr != nil || searchErr != nil || cityErr != nil || whenErr != nil || cursorErr != nil || (keyset && page != 1) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event-list filters"})
		return
	}

	// Use event service to get public events
	req := &events.GetPublicEventsRequest{
		Page:   page,
		Limit:  limit,
		Search: search,
		City:   city,
		Cursor: cursor,
		Keyset: keyset,
	}

	// when=completed switches to the "ended, not yet archived" view — buyers can
	// still see these events (read-only) but they no longer show in the default
	// "live" listing. The archive cutoff is admin-configurable.
	if when == "completed" {
		req.When = "completed"
		archiveDays := 30
		if s.cfg != nil {
			archiveDays = s.cfg.GetInt(ctx, "event_archive_after_days")
		}
		cutoff := time.Now().UTC().AddDate(0, 0, -archiveDays)
		req.CompletedWindowStart = &cutoff
	}

	response, err := s.eventService.GetPublicEvents(ctx, req)
	if err != nil {
		log.Printf("[events] GetPublicEvents error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch events"})
		return
	}
	if response.Pagination.HasMore && len(response.Events) > 0 {
		last := response.Events[len(response.Events)-1]
		response.Pagination.NextCursor = handlers.EncodeCursor(cursorKind, last.EventDate, last.ID)
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"events":     response.Events,
			"pagination": response.Pagination,
		},
	})
}

func (s *Server) handleGetEvent(c *gin.Context) {
	eventIDStr := c.Param("id")
	ctx := c.Request.Context()

	// BUG-C fix: /:id accepts either a UUID or a slug.
	// The frontend calls GET /events/:slug — we try UUID parse first, then slug fallback.
	var dbEvent *entities.Event
	eventID, parseErr := uuid.Parse(eventIDStr)
	if parseErr == nil {
		// UUID path
		var err error
		dbEvent, err = s.dbManager.Events().GetByID(ctx, eventID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Event not found"})
			return
		}
	} else {
		// Slug path — scan all organizers is impractical; use a dedicated GetBySlugAny helper
		var err error
		dbEvent, err = s.dbManager.Events().GetBySlugAny(ctx, eventIDStr)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Event not found"})
			return
		}
	}

	// Archived events (ended long enough ago per the admin-configured window) are
	// hidden from this public endpoint entirely — same 404 as a bad slug, no new
	// error shape. Admin's own event-detail fetch is a separate authenticated
	// endpoint and is untouched, so archived events stay fully visible there.
	archiveDays := 30
	if s.cfg != nil {
		archiveDays = s.cfg.GetInt(ctx, "event_archive_after_days")
	}
	if time.Now().UTC().After(dbEvent.EffectiveEndDate().AddDate(0, 0, archiveDays)) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Event not found"})
		return
	}

	// Fetch active ticket tiers for this event
	tiers, err := s.dbManager.TicketTiers().GetActiveByEvent(ctx, dbEvent.ID)
	if err != nil {
		log.Printf("warn: fetch ticket tiers event=%s err=%v", dbEvent.ID, err)
		tiers = []*entities.TicketTier{}
	}

	// Build availability-enriched tier list for the frontend
	type tierResponse struct {
		ID          string     `json:"id"`
		Name        string     `json:"name"`
		Description *string    `json:"description,omitempty"`
		Price       float64    `json:"price"`
		Currency    string     `json:"currency"`
		Available   int        `json:"available"`
		Capacity    int        `json:"capacity"` // alias for quota
		MinPurchase int        `json:"min_purchase"`
		MaxPurchase int        `json:"max_purchase"`
		SaleStart   *time.Time `json:"sale_start,omitempty"`
		SaleEnd     *time.Time `json:"sale_end,omitempty"`
		IsActive    bool       `json:"is_active"`
		SortOrder   int        `json:"sort_order"`
		SeatingType string     `json:"seating_type"`
	}
	tierList := make([]tierResponse, len(tiers))
	for i, t := range tiers {
		available := t.Quota - t.Sold
		if available < 0 {
			available = 0
		}
		seatingType := t.SeatingType
		if seatingType == "" {
			seatingType = entities.SeatingTypeGeneralAdmission
		}
		tierList[i] = tierResponse{
			ID:          t.ID.String(),
			Name:        t.Name,
			Description: t.Description,
			Price:       t.Price,
			Currency:    t.Currency,
			Available:   available,
			Capacity:    t.Quota,
			MinPurchase: t.MinPurchase,
			MaxPurchase: t.MaxPurchase,
			SaleStart:   t.SaleStart,
			SaleEnd:     t.SaleEnd,
			IsActive:    t.IsActive,
			SortOrder:   t.Position,
			SeatingType: seatingType,
		}
	}

	// Create response with event and ticket tiers
	// BUG-E fix: expose both 'ticket_tiers' AND 'tiers' so legacy and new frontend code
	// both work. The canonical field is 'ticket_tiers'; 'tiers' is an alias for clients
	// that use the EventDetailClient interface shape.
	response := gin.H{
		"id":                    dbEvent.ID,
		"name":                  dbEvent.Name,
		"slug":                  dbEvent.Slug,
		"description":           dbEvent.Description,
		"event_date":            dbEvent.EventDate,
		"starts_at":             dbEvent.EventDate, // EventDetailClient uses starts_at
		"event_end_date":        dbEvent.EventEndDate,
		"ends_at":               dbEvent.EffectiveEndDate(), // EventDetailClient uses ends_at — always resolved (falls back to event_date)
		"doors_open":            dbEvent.DoorsOpen,
		"venue_name":            dbEvent.VenueName,
		"venue_address":         dbEvent.VenueAddress,
		"venue_city":            dbEvent.VenueCity,
		"city":                  dbEvent.VenueCity, // EventDetailClient uses city
		"venue_state":           dbEvent.VenueState,
		"venue_country":         dbEvent.VenueCountry,
		"country":               dbEvent.VenueCountry, // EventDetailClient uses country
		"venue_capacity":        dbEvent.VenueCapacity,
		"event_image_url":       dbEvent.EventImageURL,
		"banner_url":            dbEvent.EventImageURL, // EventDetailClient uses banner_url
		"status":                dbEvent.Status,
		"sale_start":            dbEvent.SaleStart,
		"sale_end":              dbEvent.SaleEnd,
		"currency":              "NGN",
		"has_livestream":        dbEvent.HasLivestream,
		"livestream_url":        dbEvent.LivestreamURL,
		"seating_chart_url":     dbEvent.SeatingChartURL,
		"momo_discount_enabled": dbEvent.MoMoDiscountEnabled,
		"momo_discount_percent": dbEvent.MoMoDiscountPercent,
		// Payment methods enabled for this event. The web/mobile checkout reads
		// these to decide which payment tabs to show; without them a MoMo-only
		// event renders no payable method.
		"enable_momo":     dbEvent.EnableMomo,
		"enable_paystack": dbEvent.EnablePaystack,
		"category_id":     dbEvent.CategoryID,
		"settings":        dbEvent.Settings,
		"is_active":       dbEvent.IsActive,
		"created_at":      dbEvent.CreatedAt,
		"updated_at":      dbEvent.UpdatedAt,
		"ticket_tiers":    tierList, // canonical field
		"tiers":           tierList, // alias for EventDetailClient
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    response,
	})
}

func (s *Server) handleGetCategories(c *gin.Context) {
	ctx := c.Request.Context()

	categories, err := s.dbManager.Categories().GetActive(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Failed to fetch categories",
		})
		return
	}
	if categories == nil {
		categories = []*entities.Category{}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    categories,
	})
}

func (s *Server) handleGetProfile(c *gin.Context) {
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userIDStr, ok := userIDVal.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid user ID format"})
		return
	}
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}

	ctx := c.Request.Context()
	user, err := s.dbManager.Users().GetByID(ctx, userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    user,
	})
}

// handleUpdateProfile implements SRS FR-3.4.3: user profile self-update.
func (s *Server) handleUpdateProfile(c *gin.Context) {
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userIDStr, ok := userIDVal.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid user ID format"})
		return
	}
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}

	// Name-only self-update. Email and phone are login/recovery identifiers and are
	// changed through the dedicated OTP-verified flows (email/phone request+confirm),
	// never silently here — this closes the unverified-overwrite takeover vector.
	var req struct {
		FirstName string `json:"first_name" binding:"omitempty,min=1,max=100"`
		LastName  string `json:"last_name" binding:"omitempty,min=1,max=100"`
	}
	if err := handlers.BindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	req.FirstName = strings.TrimSpace(req.FirstName)
	req.LastName = strings.TrimSpace(req.LastName)
	if req.FirstName == "" && req.LastName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one profile field is required"})
		return
	}

	ctx := c.Request.Context()
	user, err := s.dbManager.Users().GetByID(ctx, userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	if req.FirstName != "" {
		v := req.FirstName
		user.FirstName = &v
	}
	if req.LastName != "" {
		v := req.LastName
		user.LastName = &v
	}

	if err := s.dbManager.Users().Update(ctx, user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update profile"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Profile updated successfully",
		"data": gin.H{
			"user_id":    user.ID,
			"first_name": user.FirstName,
			"last_name":  user.LastName,
			"email":      user.Email,
			"phone":      user.Phone,
		},
	})
}

// profileChangeError maps a service error to an HTTP status: validation errors are the
// user-facing 400s (bad email, code mismatch, already in use); everything else is 500.
func profileChangeError(c *gin.Context, err error) {
	if entities.IsValidationError(err) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "Something went wrong. Please try again."})
}

// handleRequestEmailChange sends an OTP to a new email address (add/change email).
func (s *Server) handleRequestEmailChange(c *gin.Context) {
	userID, ok := s.getUserID(c)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email" binding:"required,email,max=254"`
	}
	if err := handlers.BindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "email is required"})
		return
	}
	if err := s.authService.RequestEmailChange(c.Request.Context(), userID, req.Email); err != nil {
		profileChangeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "We sent a verification code to that email."})
}

// handleConfirmEmailChange verifies the OTP and applies the new email.
func (s *Server) handleConfirmEmailChange(c *gin.Context) {
	userID, ok := s.getUserID(c)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email" binding:"required,email,max=254"`
		OTP   string `json:"otp" binding:"required,min=4,max=12,numeric"`
	}
	if err := handlers.BindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "email and otp are required"})
		return
	}
	if err := s.authService.ConfirmEmailChange(c.Request.Context(), userID, req.Email, req.OTP); err != nil {
		profileChangeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Email updated and verified."})
}

// handleRequestPhoneChange sends an OTP to a new phone number.
func (s *Server) handleRequestPhoneChange(c *gin.Context) {
	userID, ok := s.getUserID(c)
	if !ok {
		return
	}
	var req struct {
		Phone string `json:"phone" binding:"required,max=32"`
	}
	if err := handlers.BindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "phone is required"})
		return
	}
	if err := s.authService.RequestPhoneChange(c.Request.Context(), userID, req.Phone); err != nil {
		profileChangeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "We sent a verification code to that number."})
}

// handleConfirmPhoneChange verifies the OTP and applies the new phone.
func (s *Server) handleConfirmPhoneChange(c *gin.Context) {
	userID, ok := s.getUserID(c)
	if !ok {
		return
	}
	var req struct {
		Phone string `json:"phone" binding:"required,max=32"`
		OTP   string `json:"otp" binding:"required,min=4,max=12,numeric"`
	}
	if err := handlers.BindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "phone and otp are required"})
		return
	}
	if err := s.authService.ConfirmPhoneChange(c.Request.Context(), userID, req.Phone, req.OTP); err != nil {
		profileChangeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Phone number updated and verified."})
}

// handleUpdatePassword implements SRS FR-3.4.4: user password self-update.
// Requires current password for verification, then validates and saves the new one.
func (s *Server) handleUpdatePassword(c *gin.Context) {
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userIDStr, ok := userIDVal.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "invalid user id format"})
		return
	}
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	var req struct {
		CurrentPassword string `json:"current_password" binding:"required,max=128"`
		NewPassword     string `json:"new_password" binding:"required,min=8,max=128"`
		ConfirmPassword string `json:"confirm_password" binding:"required,min=8,max=128,eqfield=NewPassword"`
	}
	if err := handlers.BindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "current_password, new_password and confirm_password are required"})
		return
	}

	if req.NewPassword != req.ConfirmPassword {
		c.JSON(http.StatusBadRequest, gin.H{"error": "new passwords do not match"})
		return
	}

	if err := s.passwordService.ValidatePasswordStrength(req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}

	ctx := c.Request.Context()
	user, err := s.dbManager.Users().GetByID(ctx, userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	if !user.HasPassword() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "account uses social login and has no password to update"})
		return
	}

	valid, err := s.passwordService.VerifyPassword(req.CurrentPassword, *user.PasswordHash)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify current password"})
		return
	}
	if !valid {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "current password is incorrect"})
		return
	}

	newHash, err := s.passwordService.HashPassword(req.NewPassword)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash new password"})
		return
	}

	user.SetPassword(newHash)
	if err := s.dbManager.Users().Update(ctx, user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update password"})
		return
	}
	if err := s.refreshSessions.RevokePrincipal(ctx, sessions.PrincipalUser, userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "password updated but sessions could not be revoked"})
		return
	}
	handlers.ClearUserRefreshTokenCookie(c)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "password updated; please sign in again",
	})
}

func (s *Server) handleGetUserOrders(c *gin.Context) {
	s.orderHandler.GetUserOrders(c)
}

func (s *Server) handleGetUserTickets(c *gin.Context) {
	userID, ok := s.getUserID(c)
	if !ok {
		return
	}
	page, limit, paginationErr := handlers.ParsePaginationQuery(c, 1, 20, 100, 10_000)
	cursor, cursorErr := handlers.ParseCursorQuery(c, "buyer-tickets")
	if paginationErr != nil || cursorErr != nil || (cursor != nil && page != 1) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid pagination"})
		return
	}
	keyset := cursor != nil || c.Query("pagination") == "cursor"
	if keyset && page != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cursor pagination cannot be combined with page"})
		return
	}
	filter := repositories.TicketFilter{BaseFilter: repositories.BaseFilter{Page: page, Limit: limit, SortBy: "created_at", SortOrder: repositories.SortOrderDesc, Cursor: cursor, Keyset: keyset}}
	tickets, pagination, err := s.dbManager.Tickets().GetByUser(c.Request.Context(), userID, filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch tickets"})
		return
	}
	if tickets == nil {
		tickets = []*entities.Ticket{}
	}
	if pagination.HasMore && len(tickets) > 0 {
		last := tickets[len(tickets)-1]
		pagination.NextCursor = handlers.EncodeCursor("buyer-tickets", last.CreatedAt, last.ID)
	}
	// TG-05: strip qr_code_data (full JWT) from the list response.
	// The QR token is only returned by GET /user/tickets/:id so it is never
	// bulk-exposed; callers navigate to the detail page to render the QR code.
	type ticketSummary struct {
		ID           string     `json:"id"`
		SerialNumber string     `json:"serial_number"`
		Status       string     `json:"status"`
		EventName    *string    `json:"event_name,omitempty"`
		EventDate    *time.Time `json:"event_date,omitempty"`
		VenueName    *string    `json:"venue_name,omitempty"`
		VenueCity    *string    `json:"venue_city,omitempty"`
		TierName     *string    `json:"tier_name,omitempty"`
		TierPrice    *float64   `json:"tier_price,omitempty"`
		SeatLabel    *string    `json:"seat_label,omitempty"`
		RedeemedAt   *time.Time `json:"redeemed_at,omitempty"`
	}
	items := make([]ticketSummary, len(tickets))
	for i, t := range tickets {
		items[i] = ticketSummary{
			ID:           t.ID.String(),
			SerialNumber: t.SerialNumber,
			Status:       string(t.Status),
			EventName:    t.EventName,
			EventDate:    t.EventDate,
			VenueName:    t.VenueName,
			VenueCity:    t.VenueCity,
			TierName:     t.TierName,
			TierPrice:    t.TierPrice,
			SeatLabel:    t.SeatLabel,
			RedeemedAt:   t.RedeemedAt,
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items, "total": pagination.Total, "pagination": pagination}})
}

// handleGetUserTicketByID — TG-04 / DASH-01 fix.
// Returns a single ticket by ID, verified to belong to the authenticated user.
// The response includes qr_code_data (the signed JWT) so the frontend can
// render it as a live QR code without a separate round-trip.
func (s *Server) handleGetUserTicketByID(c *gin.Context) {
	userID, ok := s.getUserID(c)
	if !ok {
		return
	}
	ticketIDStr := c.Param("ticketId")
	ticketID, err := uuid.Parse(ticketIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ticket ID"})
		return
	}
	ticket, err := s.dbManager.Tickets().GetByID(c.Request.Context(), ticketID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Ticket not found"})
		return
	}

	// Ownership check — fetch order to verify user
	order, err := s.dbManager.Orders().GetByID(c.Request.Context(), ticket.OrderID)
	// New beneficiary-aware Tickets belong to their verified attendee, not
	// automatically to the purchaser. Preserve only historical NULL ownership.
	if err != nil || !ticket.CanBeViewedBy(userID, order.UserID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return
	}

	// Build the response shape expected by the frontend TicketDetail interface
	type ticketResponse struct {
		ID           string  `json:"id"`
		SerialNumber string  `json:"serial_number"`
		QRToken      string  `json:"qr_token"`     // alias for scanner PWA
		QRCodeData   string  `json:"qr_code_data"` // canonical field name used by user portal
		Status       string  `json:"status"`
		TierName     string  `json:"tier_name"`
		Price        float64 `json:"price"`
		EventName    string  `json:"event_name"`
		EventDate    string  `json:"event_date"`
		EventVenue   string  `json:"event_venue"`
		SeatLabel    *string `json:"seat_label,omitempty"`
		HolderName   string  `json:"holder_name,omitempty"`
		RedeemedAt   *string `json:"redeemed_at,omitempty"`
	}
	holderName := ""
	if ticket.CustomerFirstName != nil {
		holderName = *ticket.CustomerFirstName
	}
	if ticket.CustomerLastName != nil {
		holderName += " " + *ticket.CustomerLastName
	}
	eventDate := ""
	if ticket.EventDate != nil {
		eventDate = ticket.EventDate.Format(time.RFC3339)
	}
	venue := ""
	if ticket.VenueName != nil {
		venue = *ticket.VenueName
	}
	if ticket.VenueCity != nil && *ticket.VenueCity != "" {
		venue += ", " + *ticket.VenueCity
	}
	tierName := ""
	if ticket.TierName != nil {
		tierName = *ticket.TierName
	}
	price := 0.0
	if ticket.TierPrice != nil {
		price = *ticket.TierPrice
	}
	var redeemedAt *string
	if ticket.RedeemedAt != nil {
		s := ticket.RedeemedAt.Format(time.RFC3339)
		redeemedAt = &s
	}
	resp := ticketResponse{
		ID:           ticket.ID.String(),
		SerialNumber: ticket.SerialNumber,
		QRToken:      ticket.QRCodeData,
		QRCodeData:   ticket.QRCodeData,
		Status:       string(ticket.Status),
		SeatLabel:    ticket.SeatLabel,
		TierName:     tierName,
		Price:        price,
		EventName: func() string {
			if ticket.EventName != nil {
				return *ticket.EventName
			}
			return ""
		}(),
		EventDate:  eventDate,
		EventVenue: venue,
		HolderName: holderName,
		RedeemedAt: redeemedAt,
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

// getUserID is a helper that extracts and parses the user ID from the gin context.
// It writes the appropriate error response and returns false on failure.
// adminActorID resolves the authenticated admin's ID from the gin context. The
// auth middleware stores admin_id as the token's string subject (claims.UserID),
// so a direct uuid.UUID type assertion fails — handlers must parse it. Tolerates
// both a string and an already-parsed uuid.UUID for safety.
func (s *Server) adminActorID(c *gin.Context) (uuid.UUID, bool) {
	v, exists := c.Get("admin_id")
	if !exists {
		return uuid.Nil, false
	}
	switch id := v.(type) {
	case uuid.UUID:
		return id, id != uuid.Nil
	case string:
		parsed, err := uuid.Parse(id)
		if err != nil {
			return uuid.Nil, false
		}
		return parsed, parsed != uuid.Nil
	default:
		return uuid.Nil, false
	}
}

func (s *Server) getUserID(c *gin.Context) (uuid.UUID, bool) {
	val, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return uuid.Nil, false
	}
	str, ok := val.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid user ID format"})
		return uuid.Nil, false
	}
	id, err := uuid.Parse(str)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return uuid.Nil, false
	}
	return id, true
}

func (s *Server) handleCreateOrder(c *gin.Context) {
	s.orderHandler.CreateOrderWithAdmission(c, func(ctx context.Context, eventID, userID uuid.UUID) error {
		if s.waitingRoom.Enabled(ctx, eventID.String()) && !s.waitingRoom.ValidateToken(c.GetHeader("X-Queue-Token"), eventID.String(), userID.String()) {
			return entities.NewBusinessRuleError("QUEUE_REQUIRED", "This event is in high demand. Please join the waiting room to continue.", nil)
		}
		return nil
	})
}

// handleQueueJoin places the authenticated user in an event's waiting room.
func (s *Server) handleQueueJoin(c *gin.Context) {
	uid, ok := s.getUserID(c)
	if !ok {
		return
	}
	eventID, eventIDErr := uuid.Parse(c.Param("eventId"))
	if eventIDErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid event ID"})
		return
	}
	st, err := s.waitingRoom.Join(c.Request.Context(), eventID.String(), uid.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "waiting room unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": st})
}

// handleQueueStatus returns the user's current waiting-room status (auto-joins on first poll).
func (s *Server) handleQueueStatus(c *gin.Context) {
	uid, ok := s.getUserID(c)
	if !ok {
		return
	}
	eventID, eventIDErr := uuid.Parse(c.Param("eventId"))
	if eventIDErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid event ID"})
		return
	}
	st, err := s.waitingRoom.Status(c.Request.Context(), eventID.String(), uid.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "waiting room unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": st})
}

func (s *Server) handleGetOrder(c *gin.Context) {
	s.orderHandler.GetOrder(c)
}

func (s *Server) handleCancelOrder(c *gin.Context) {
	s.orderHandler.CancelOrder(c)
}

func (s *Server) handleInitiatePayment(c *gin.Context) {
	var req paymentservice.InitiatePaymentRequest
	if err := handlers.BindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	userID, ok := s.getUserID(c)
	if !ok {
		return
	}
	req.UserID = userID

	// Ownership gate: the caller may only initiate payment for their own order.
	// Load the order once up front and verify it belongs to the authenticated
	// user. Without this, any logged-in user could initiate payment for — and
	// read the customer PII of (see CustomerInfo population below) — any order by
	// guessing its ID. A missing order and a foreign order both return 404 so the
	// endpoint can't be used to enumerate order IDs.
	if req.OrderID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "order_id is required"})
		return
	}
	order, err := s.dbManager.Orders().GetByID(c.Request.Context(), req.OrderID)
	if err != nil || order == nil || order.UserID == nil || *order.UserID != userID {
		c.JSON(http.StatusNotFound, gin.H{"error": "order not found"})
		return
	}

	// Set or validate the callback URL against the configured frontend origin.
	frontendURL := strings.TrimRight(getEnv("FRONTEND_URL", "http://localhost:3000"), "/")
	if req.CallbackURL == "" {
		req.CallbackURL = frontendURL + "/orders/" + req.OrderID.String()
	} else if err := handlers.ValidateTrustedHTTPURL(req.CallbackURL, frontendURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "callback_url must use the configured frontend origin"})
		return
	}
	// Preserve the explicitly chosen MoMo wallet number. Buyer identity is
	// resolved from the current verified account in the service.
	if req.PaymentMethod == entities.PaymentMethodMoMo && strings.TrimSpace(req.CustomerInfo.Phone) == "" && order.CustomerPhone != nil {
		req.CustomerInfo.Phone = *order.CustomerPhone
	}
	if err := handlers.ValidatePaymentCustomerFields(req.CustomerInfo.Email, req.CustomerInfo.Phone, req.CustomerInfo.FirstName, req.CustomerInfo.LastName); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid customer information"})
		return
	}
	ctx := c.Request.Context()
	// Maintenance mode (admin Settings) pauses all new purchases platform-wide.
	if s.cfg.GetBool(ctx, "maintenance_mode") {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "The platform is in maintenance mode and cannot process payments right now. Please try again later."})
		return
	}
	// Platform-wide payment kill-switches (admin Settings). These are the global
	// gate; per-event enable_momo/enable_paystack are enforced in InitiatePayment.
	// A superadmin can disable a gateway platform-wide (e.g. provider outage)
	// without editing every event.
	switch req.PaymentMethod {
	case entities.PaymentMethodPaystack:
		if !s.cfg.GetBool(ctx, "paystack_enabled") {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Card payments are temporarily unavailable. Please try again later."})
			return
		}
	case entities.PaymentMethodMoMo:
		if !s.cfg.GetBool(ctx, "momo_enabled") {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Mobile money payments are temporarily unavailable. Please try again later."})
			return
		}
	}
	resp, err := s.paymentService.InitiatePayment(c.Request.Context(), &req)
	if err != nil {
		statusCode := http.StatusInternalServerError
		message := ""
		code := ""
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if isValidationError(err) {
			statusCode = http.StatusBadRequest
		} else if businessErr, ok := err.(*entities.BusinessRuleError); ok {
			// e.g. payment-method disabled, order not payable, payment already in
			// progress — client-actionable, not a server fault. BusinessRuleError's
			// Message is deliberately curated to be safe and specific for display
			// (unlike a raw internal error), so surface it instead of the generic
			// status-code fallback — a checkout error page showing the same
			// "request conflicts with the current resource state" for every 409
			// regardless of cause isn't actionable for a buyer.
			statusCode = http.StatusConflict
			message = businessErr.Message
			code = businessErr.Rule
			if code == "payment_provider_unavailable" {
				statusCode = http.StatusServiceUnavailable
			}
		}
		if message == "" {
			message = publicServiceError(statusCode)
		}
		c.JSON(statusCode, gin.H{"error": message, "code": code})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

func (s *Server) handleVerifyPayment(c *gin.Context) {
	paymentIDStr := c.Param("id")
	ctx := c.Request.Context()

	userID, ok := s.getUserID(c)
	if !ok {
		return
	}

	// Accept either a payment UUID (internal ID) or a Paystack provider reference
	// (trxref / reference query param that Paystack appends to the callback URL).
	// Strategy: try UUID parse first; on failure look up by provider_transaction_id.
	var payment *entities.Payment
	paymentID, parseErr := uuid.Parse(paymentIDStr)
	if parseErr != nil {
		if err := handlers.ValidateProviderReference(paymentIDStr); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid payment reference"})
			return
		}
		// Not a UUID — treat as a provider reference (e.g. Paystack trxref)
		p, err := s.dbManager.Payments().GetByReference(ctx, paymentIDStr)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "payment not found"})
			return
		}
		payment = p
		paymentID = payment.ID
	} else {
		p, err := s.dbManager.Payments().GetByID(ctx, paymentID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "payment not found"})
			return
		}
		payment = p
	}

	// Ownership gate: a user may only verify payments for their own order.
	// Provider verification is authoritative on whether money moved, but this
	// endpoint also completes the order and returns its details, so it must not
	// be usable against another user's payment. Foreign/missing → 404 (no enum).
	order, err := s.dbManager.Orders().GetByID(ctx, payment.OrderID)
	if err != nil || order == nil || order.UserID == nil || *order.UserID != userID {
		c.JSON(http.StatusNotFound, gin.H{"error": "payment not found"})
		return
	}

	resp, err := s.paymentService.VerifyPayment(ctx, &paymentservice.VerifyPaymentRequest{PaymentID: paymentID})
	if err != nil {
		statusCode := http.StatusInternalServerError
		message := ""
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if businessErr, ok := err.(*entities.BusinessRuleError); ok {
			// e.g. order expired before payment completed — client-actionable,
			// not a server fault. Surface the curated message (see the same
			// fix in handleInitiatePayment above).
			statusCode = http.StatusConflict
			message = businessErr.Message
		}
		if message == "" {
			message = publicServiceError(statusCode)
		}
		c.JSON(statusCode, gin.H{"error": message})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

// handleMomoEligibility checks whether an MSISDN has an active MTN MoMo wallet
// and, if the event has a MoMo discount configured, reports the percentage the
// buyer would receive by paying with MoMo. This is advisory only — the
// discount is re-verified and applied authoritatively at payment-initiate
// time, never trusted from a prior call to this endpoint.
func (s *Server) handleMomoEligibility(c *gin.Context) {
	var req struct {
		EventID string `json:"event_id" binding:"required,uuid"`
		Phone   string `json:"phone" binding:"required,max=32"`
	}
	if err := handlers.BindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "event_id and phone are required"})
		return
	}
	eventID, err := uuid.Parse(req.EventID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_id"})
		return
	}

	eligible, discountPercent, err := s.paymentService.CheckMomoEligibility(c.Request.Context(), eventID, req.Phone)
	if err != nil {
		statusCode := http.StatusInternalServerError
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		}
		c.JSON(statusCode, gin.H{"error": publicServiceError(statusCode)})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"eligible":         eligible,
			"discount_percent": discountPercent,
		},
	})
}

func (s *Server) handleMomoWebhook(c *gin.Context) {
	// Read raw body first — needed for optional HMAC signature verification.
	body, err := handlers.ReadBoundedBody(c, handlers.WebhookBodyLimit)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read body"})
		return
	}

	// MTN MoMo PSB sends a signature in the X-Callback-Signature header
	// (HMAC-SHA256, hex-encoded) when a callback secret is configured.
	// When MOMO_WEBHOOK_SECRET is set we enforce it; otherwise we skip
	// (matches sandbox behaviour where the header may be absent).
	momoSecret := os.Getenv("MOMO_WEBHOOK_SECRET")
	if momoSecret == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Webhook endpoint not configured"})
		return
	}
	sig := c.GetHeader("X-Callback-Signature")
	if sig == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing X-Callback-Signature header"})
		return
	}
	mac := hmac.New(sha256.New, []byte(momoSecret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid signature"})
		return
	}

	var payload map[string]interface{}
	if err := handlers.DecodeSingleJSONBytes(body, &payload, false); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid json payload"})
		return
	}

	// MTN MoMo sends a "status" field ("SUCCESSFUL", "FAILED") and an
	// "externalId" that we set to the order ID during RequestToPay.
	event, _ := payload["status"].(string)
	eventKey := firstWebhookString(payload, "transaction_id", "financialTransactionId", "reference", "externalId")
	if eventKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing webhook transaction reference"})
		return
	}
	receiptID, claimed, claimErr := s.claimWebhookReceipt(c.Request.Context(), "momo", eventKey, event, body)
	if claimErr != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "webhook receipt store unavailable"})
		return
	}
	if !claimed {
		c.JSON(http.StatusOK, gin.H{"status": "duplicate"})
		return
	}
	req := &paymentservice.WebhookRequest{
		Provider: entities.PaymentMethodMoMo,
		Event:    event,
		Data:     payload,
	}

	if _, err := s.paymentService.HandleWebhook(c.Request.Context(), req); err != nil {
		s.finishWebhookReceipt(c.Request.Context(), receiptID, err)
		// Always respond 200 to stop MoMo from retrying the callback.
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "processing temporarily unavailable"})
		return
	}
	s.finishWebhookReceipt(c.Request.Context(), receiptID, nil)

	c.JSON(http.StatusOK, gin.H{"status": "success"})
}

func (s *Server) handlePaystackWebhook(c *gin.Context) {
	// Read raw body for HMAC verification
	body, err := handlers.ReadBoundedBody(c, handlers.WebhookBodyLimit)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to read body"})
		return
	}

	// Verify Paystack HMAC-SHA512 signature.
	// Fix #5: fail-closed — in production/staging the key MUST be set.
	// A missing key is a misconfiguration, not a reason to accept unauthenticated webhooks.
	paystackSecretKey := os.Getenv("PAYSTACK_SECRET_KEY")
	if paystackSecretKey == "" {
		log.Println("CRITICAL: PAYSTACK_SECRET_KEY not set — rejecting webhook to prevent unauthenticated payment processing")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Webhook endpoint not configured"})
		return
	} else {
		signature := c.GetHeader("x-paystack-signature")
		if signature == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Missing x-paystack-signature header"})
			return
		}
		mac := hmac.New(sha512.New, []byte(paystackSecretKey))
		mac.Write(body)
		expectedSig := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(signature), []byte(expectedSig)) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid signature"})
			return
		}
	}

	var payload map[string]interface{}
	if err := handlers.DecodeSingleJSONBytes(body, &payload, false); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid payload"})
		return
	}
	event, _ := payload["event"].(string)
	data, dataOK := payload["data"].(map[string]interface{})
	eventKey := ""
	if dataOK {
		eventKey = paystackWebhookReceiptKey(event, data, body)
	}
	if eventKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Missing webhook reference"})
		return
	}
	receiptID, claimed, claimErr := s.claimWebhookReceipt(c.Request.Context(), "paystack", eventKey, event, body)
	if claimErr != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "webhook receipt store unavailable"})
		return
	}
	if !claimed {
		c.JSON(http.StatusOK, gin.H{"status": "duplicate"})
		return
	}
	req := &paymentservice.WebhookRequest{
		Provider: entities.PaymentMethodPaystack,
		Event:    event,
		Data:     payload,
	}
	_, err = s.paymentService.HandleWebhook(c.Request.Context(), req)
	if err != nil {
		s.finishWebhookReceipt(c.Request.Context(), receiptID, err)
		// Always return 200 to Paystack to prevent retries
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "message": "processing temporarily unavailable"})
		return
	}
	s.finishWebhookReceipt(c.Request.Context(), receiptID, nil)
	c.JSON(http.StatusOK, gin.H{"status": "success"})
}

func firstWebhookString(data map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if value, ok := data[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
		if number, ok := data[key].(float64); ok {
			return strconv.FormatInt(int64(number), 10)
		}
	}
	return ""
}

func (s *Server) handleAdminConfirmPayment(c *gin.Context) {
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}
	adminID, ok := s.adminActorID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Admin authentication required"})
		return
	}
	var body struct {
		PaymentReference string  `json:"payment_reference" binding:"required"`
		Amount           float64 `json:"amount" binding:"required"`
		Reason           string  `json:"reason" binding:"required"`
	}
	if err := handlers.BindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "payment_reference, amount and reason are required"})
		return
	}
	resp, err := s.paymentService.ConfirmPaymentManually(c.Request.Context(), &paymentservice.ConfirmPaymentManuallyRequest{
		OrderID:          orderID,
		AdminID:          adminID,
		PaymentReference: body.PaymentReference,
		Amount:           body.Amount,
		Reason:           body.Reason,
		IPAddress:        c.ClientIP(),
		UserAgent:        c.GetHeader("User-Agent"),
	})
	if err != nil {
		if br, ok := err.(*entities.BusinessRuleError); ok && br.Rule == "payment_in_progress" {
			c.JSON(http.StatusConflict, gin.H{"error": br.Message, "code": br.Rule})
			return
		}
		statusCode := http.StatusInternalServerError
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if isValidationError(err) {
			statusCode = http.StatusBadRequest
		} else if errors.Is(err, entities.ErrConflictError) {
			statusCode = http.StatusConflict
		}
		c.JSON(statusCode, gin.H{"error": publicServiceError(statusCode)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

// handleAdminRefundOrder completes a provider-confirmed Paystack refund
// transactionally (ticket voiding and only unredeemed inventory returned).
// For MoMo it records an immutable manual payout request and returns HTTP 202:
// no money movement, ticket voiding or refund finality is claimed.
// Super-admin role and the existing Admin action permission are required.
func (s *Server) handleAdminRefundOrder(c *gin.Context) {
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}
	adminID, ok := s.adminActorID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Admin authentication required"})
		return
	}
	var body struct {
		Reason string `json:"reason" binding:"required"`
	}
	if err := handlers.BindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "reason is required"})
		return
	}
	if err := s.paymentService.RefundOrderWithPolicy(c.Request.Context(), orderID, body.Reason, &adminID,
		s.cfg.GetBool(c.Request.Context(), "paystack_refund_enabled")); err != nil {
		if br, ok := err.(*entities.BusinessRuleError); ok && br.Rule == "refund_processing" {
			c.JSON(http.StatusAccepted, gin.H{
				"status":           "refund_processing",
				"refund_completed": false,
				"message":          br.Message,
			})
			return
		}
		if br, ok := err.(*entities.BusinessRuleError); ok && br.Rule == "manual_payout_pending" {
			c.JSON(http.StatusAccepted, gin.H{
				"status":           "manual_payout_pending",
				"refund_completed": false,
				"message":          br.Message,
			})
			return
		}
		statusCode := http.StatusInternalServerError
		message := ""
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if isValidationError(err) {
			statusCode = http.StatusBadRequest
		} else if businessErr, ok := err.(*entities.BusinessRuleError); ok {
			statusCode = http.StatusConflict
			message = businessErr.Message
		}
		if message == "" {
			message = publicServiceError(statusCode)
		}
		c.JSON(statusCode, gin.H{"error": message})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// handleAdminCancelOrder cancels a PENDING order: releases its held inventory and
// sets status=cancelled. Paid orders are rejected (they must be refunded instead).
func (s *Server) handleAdminCancelOrder(c *gin.Context) {
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := handlers.BindOptionalStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid cancellation request"})
		return
	}
	if err := s.orderService.CancelOrder(c.Request.Context(), orderID, strings.TrimSpace(body.Reason)); err != nil {
		statusCode := http.StatusInternalServerError
		message := ""
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if businessErr, ok := err.(*entities.BusinessRuleError); ok {
			statusCode = http.StatusConflict
			message = businessErr.Message
		}
		if message == "" {
			message = publicServiceError(statusCode)
		}
		c.JSON(statusCode, gin.H{"error": message})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// handleAdminListResolution lists payments the provider confirmed after the order
// expired, awaiting an admin re-grant/refund decision.
func (s *Server) handleAdminListResolution(c *gin.Context) {
	limit := 50
	offset := 0
	if v := c.Query("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if v := c.Query("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	items, err := s.paymentService.ListResolutionRequired(c.Request.Context(), limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": publicServiceError(http.StatusInternalServerError)})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

// handleAdminListOverduePayments exposes unresolved provider outcomes without
// granting any ability to mark them failed, refund, or re-grant tickets.
func (s *Server) handleAdminListOverduePayments(c *gin.Context) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if err != nil || limit < 1 || limit > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "limit must be between 1 and 100"})
		return
	}
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || offset < 0 || offset > 1000000 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid offset"})
		return
	}
	age := s.cfg.GetInt(c.Request.Context(), "payment_pending_max_age_seconds")
	if age <= 0 {
		age = 3600
	}
	items, err := s.paymentService.ListOverduePending(c.Request.Context(), time.Now().UTC().Add(-time.Duration(age)*time.Second), limit+1, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": publicServiceError(http.StatusInternalServerError)})
		return
	}
	more := len(items) > limit
	if more {
		items = items[:limit]
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"payments": items, "limit": limit, "offset": offset, "has_more": more, "escalation_age_seconds": age, "reconciliation_enabled": s.cfg.GetBool(c.Request.Context(), "payment_reconcile_enabled")}})
}

// handleAdminResolvePayment applies an admin's decision to a paid-after-expiry
// payment: "regrant" mints tickets (capacity-checked, never oversells) or
// "refund" refunds the captured funds. Super-admin only.
func (s *Server) handleAdminResolvePayment(c *gin.Context) {
	paymentID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid payment ID"})
		return
	}
	adminID, ok := s.adminActorID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Admin authentication required"})
		return
	}
	var body struct {
		Action string `json:"action" binding:"required"`
		Reason string `json:"reason"`
	}
	if err := handlers.BindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "action is required"})
		return
	}
	if err := s.paymentService.ResolveExpiredPaymentWithPolicy(c.Request.Context(), paymentID, paymentservice.ResolveAction(body.Action), body.Reason, &adminID,
		s.cfg.GetBool(c.Request.Context(), "paystack_refund_enabled")); err != nil {
		if br, ok := err.(*entities.BusinessRuleError); ok && br.Rule == "refund_processing" {
			c.JSON(http.StatusAccepted, gin.H{
				"status":           "refund_processing",
				"refund_completed": false,
				"message":          br.Message,
			})
			return
		}
		if br, ok := err.(*entities.BusinessRuleError); ok && br.Rule == "manual_payout_pending" {
			c.JSON(http.StatusAccepted, gin.H{
				"status":           "manual_payout_pending",
				"refund_completed": false,
				"message":          br.Message,
			})
			return
		}
		statusCode := http.StatusInternalServerError
		message := ""
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if isValidationError(err) {
			statusCode = http.StatusBadRequest
		} else if businessErr, ok := err.(*entities.BusinessRuleError); ok {
			statusCode = http.StatusConflict
			message = businessErr.Message
		}
		if message == "" {
			message = publicServiceError(statusCode)
		}
		c.JSON(statusCode, gin.H{"error": message})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// handleAdminAllocateFreeTickets issues complimentary tickets to a list of mobile
// numbers for a partner event. Body: { ticket_tier_id, phone_numbers: [...], note? }.
// Each MSISDN gets a phone-identity account (created if new) and a zero-value comp
// ticket; recipients log in with their number + OTP to see it on their dashboard.
func (s *Server) handleAdminAllocateFreeTickets(c *gin.Context) {
	eventID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}
	var body struct {
		TicketTierID string   `json:"ticket_tier_id" binding:"required"`
		PhoneNumbers []string `json:"phone_numbers" binding:"required"`
		Note         string   `json:"note"`
	}
	if err := handlers.BindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ticket_tier_id and phone_numbers are required"})
		return
	}
	tierID, err := uuid.Parse(body.TicketTierID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ticket_tier_id"})
		return
	}
	if len(body.PhoneNumbers) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one phone number is required"})
		return
	}
	compCap := s.cfg.GetInt(c.Request.Context(), "comp_max_per_allocation")
	if compCap > 0 && len(body.PhoneNumbers) > compCap {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("maximum %d numbers per allocation", compCap)})
		return
	}

	// Record the issuing admin for audit (shown in the order detail view).
	// admin_id may be stored as either a uuid.UUID or a string depending on which
	// admin middleware ran (adminAuthMiddleware sets claims.UserID as a string),
	// so accept both — a bare uuid.UUID type assertion silently missed the string.
	var issuingAdmin uuid.UUID
	if v, ok := c.Get("admin_id"); ok {
		switch id := v.(type) {
		case uuid.UUID:
			issuingAdmin = id
		case string:
			if parsed, perr := uuid.Parse(id); perr == nil {
				issuingAdmin = parsed
			}
		}
	}

	resp, err := s.compService.AllocateFreeTickets(c.Request.Context(), &comps.AllocateRequest{
		EventID:      eventID,
		TicketTierID: tierID,
		PhoneNumbers: body.PhoneNumbers,
		Note:         body.Note,
		AdminID:      issuingAdmin,
	})
	if err != nil {
		statusCode := http.StatusInternalServerError
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if isValidationError(err) {
			statusCode = http.StatusBadRequest
		}
		c.JSON(statusCode, gin.H{"error": "could not allocate free tickets"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

// handleAdminGetSettings returns the full settings registry (metadata + current
// effective values) so the admin UI can render an editable, grouped form.
func (s *Server) handleAdminGetSettings(c *gin.Context) {
	// waiting_room_backend_mode isn't itself an editable setting — it's diagnostic
	// info so an admin who flips waiting_room_enabled=true sees, right there in
	// the same response, whether that's actually safe on this deployment
	// (Redis-backed = multi-instance safe; memory = single instance only,
	// silently diverges if Render ever scales out to 2+ instances).
	waitingRoomBackend := "unavailable"
	if s.waitingRoom != nil {
		waitingRoomBackend = s.waitingRoom.BackendMode()
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"registry":                  appconfig.Registry,
			"values":                    s.cfg.Snapshot(c.Request.Context()),
			"waiting_room_backend_mode": waitingRoomBackend,
		},
	})
}

// handleAdminUpdateSettings validates each submitted setting against the registry
// (type + bounds), persists the batch, and invalidates the config cache so new
// values take effect immediately.
func (s *Server) handleAdminUpdateSettings(c *gin.Context) {
	var body map[string]string
	if err := handlers.BindStringMapJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body — expected a JSON object of key/value strings"})
		return
	}
	if len(body) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no settings provided"})
		return
	}
	// Validate everything before writing anything (all-or-nothing).
	for k, v := range body {
		if err := appconfig.Validate(k, v); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if err := s.dbManager.SystemSettings().SetBulk(c.Request.Context(), body); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save settings"})
		return
	}
	s.cfg.Invalidate()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "settings updated",
		"data":    gin.H{"values": s.cfg.Snapshot(c.Request.Context())},
	})
}

// handleAdminChangePassword lets an authenticated admin change their own password.
// The admin ID is taken from the validated token (never the request body) so an
// admin can only change their own password. Clears must_change_password so the
// forced-change gate in adminAuthMiddleware is satisfied afterwards.
func (s *Server) handleAdminChangePassword(c *gin.Context) {
	adminIDVal, exists := c.Get("admin_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	adminID, err := uuid.Parse(fmt.Sprintf("%v", adminIDVal))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid admin ID"})
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password" binding:"required,max=128"`
		NewPassword     string `json:"new_password" binding:"required,min=8,max=128"`
		ConfirmPassword string `json:"confirm_password" binding:"omitempty,min=8,max=128,eqfield=NewPassword"`
	}
	if err := handlers.BindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "current_password and new_password are required"})
		return
	}
	if body.ConfirmPassword != "" && body.NewPassword != body.ConfirmPassword {
		c.JSON(http.StatusBadRequest, gin.H{"error": "new passwords do not match"})
		return
	}
	if err := s.adminAuthService.ChangePassword(c.Request.Context(), &adminusecase.ChangePasswordRequest{
		AdminID:         adminID,
		CurrentPassword: body.CurrentPassword,
		NewPassword:     body.NewPassword,
	}); err != nil {
		statusCode := http.StatusInternalServerError
		if isValidationError(err) {
			statusCode = http.StatusBadRequest
		}
		c.JSON(statusCode, gin.H{"error": "could not change password"})
		return
	}
	if err := s.refreshSessions.RevokePrincipal(c.Request.Context(), sessions.PrincipalAdmin, adminID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "password changed but sessions could not be revoked"})
		return
	}
	handlers.ClearAdminRefreshTokenCookie(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "password changed; please sign in again"})
}

func (s *Server) handleGetOrderTickets(c *gin.Context) {
	orderIDStr := c.Param("id")
	orderID, err := uuid.Parse(orderIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}
	// Verify the order belongs to the authenticated user
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}
	userIDStr, ok := userIDVal.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid user ID format"})
		return
	}
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}
	order, _, err := s.orderService.GetOrderWithLines(c.Request.Context(), orderID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}
	if order.UserID == nil || *order.UserID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return
	}
	tickets, err := s.dbManager.Tickets().GetByOrder(c.Request.Context(), orderID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch tickets"})
		return
	}
	// The purchaser owns the financial Order but not the admission tokens
	// of separately verified beneficiaries. Keep full QR payloads in this
	// response scoped to tickets the signed-in principal actually owns.
	visibleTickets := make([]*entities.Ticket, 0, len(tickets))
	for _, ticket := range tickets {
		if ticket.CanBeViewedBy(userID, order.UserID) {
			visibleTickets = append(visibleTickets, ticket)
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": visibleTickets, "total": len(visibleTickets)}})
}

func (s *Server) Start() error {
	addr := fmt.Sprintf("%s:%s", s.config.Host, s.config.Port)

	s.httpServer = &http.Server{
		Addr:         addr,
		Handler:      s.router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	return s.httpServer.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpServer != nil {
		return s.httpServer.Shutdown(ctx)
	}
	return nil
}

func newStorageProvider(uploadDir, baseURL, environment string) (storage.StorageProvider, error) {
	provider := strings.ToLower(strings.TrimSpace(getEnv("STORAGE_PROVIDER", "local")))
	switch provider {
	case "", "local":
		if environment == "production" || environment == "staging" {
			log.Println("WARNING: STORAGE_PROVIDER=local uses instance disk; configure durable object storage before paid go-live")
		}
		return storage.NewLocalStorage(uploadDir, strings.TrimRight(baseURL, "/")+"/uploads")
	case "gcs":
		return storage.NewGCSStorage(getEnv("GCS_BUCKET", ""), getEnv("GCS_BASE_URL", ""))
	default:
		return nil, fmt.Errorf("unsupported STORAGE_PROVIDER %q", provider)
	}
}

// getEnv retrieves environment variable or returns default value
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func principalJWTSecret(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envSecondsDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		log.Printf("WARNING: invalid %s=%q; using %s", key, value, fallback)
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

// isNotFoundError checks if an error is a not-found error
func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	type notFoundErr interface {
		IsNotFound() bool
	}
	if nfe, ok := err.(notFoundErr); ok {
		return nfe.IsNotFound()
	}
	return false
}

// isValidationError checks if an error is a validation error
func isValidationError(err error) bool {
	if err == nil {
		return false
	}
	type validationErr interface {
		IsValidation() bool
	}
	if ve, ok := err.(validationErr); ok {
		return ve.IsValidation()
	}
	return false
}

// handleAdminTOTPEnroll starts TOTP enrollment: generates secret, returns QR code URL.
func (s *Server) handleAdminTOTPEnroll(c *gin.Context) {
	adminIDStr, _ := c.Get("admin_id")
	adminID, err := uuid.Parse(adminIDStr.(string))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid admin ID"})
		return
	}
	resp, err := s.adminAuthService.EnrollTOTP(c.Request.Context(), &adminusecase.TOTPEnrollRequest{AdminID: adminID})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

// handleAdminTOTPVerifyEnroll confirms TOTP enrollment by verifying the first code.
func (s *Server) handleAdminTOTPVerifyEnroll(c *gin.Context) {
	adminIDStr, _ := c.Get("admin_id")
	adminID, err := uuid.Parse(adminIDStr.(string))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid admin ID"})
		return
	}
	var body struct {
		TOTPCode string `json:"totp_code" binding:"omitempty,len=6,numeric"`
		Code     string `json:"code" binding:"omitempty,len=6,numeric"`
	}
	if err := handlers.BindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "totp_code is required"})
		return
	}
	if body.TOTPCode != "" && body.Code != "" && body.TOTPCode != body.Code {
		c.JSON(http.StatusBadRequest, gin.H{"error": "conflicting TOTP code aliases"})
		return
	}
	if body.TOTPCode == "" {
		body.TOTPCode = body.Code
	}
	if body.TOTPCode == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "totp_code is required"})
		return
	}
	if err := s.adminAuthService.VerifyTOTPEnrollment(c.Request.Context(), &adminusecase.TOTPVerifyEnrollRequest{
		AdminID:  adminID,
		TOTPCode: body.TOTPCode,
	}); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "2FA enabled successfully"})
}

// handleAdminTOTPDisable disables TOTP for an admin (requires password + current TOTP code).
func (s *Server) handleAdminTOTPDisable(c *gin.Context) {
	adminIDStr, _ := c.Get("admin_id")
	adminID, err := uuid.Parse(adminIDStr.(string))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid admin ID"})
		return
	}
	var body struct {
		Password string `json:"password" binding:"required,max=128"`
		TOTPCode string `json:"totp_code" binding:"required,len=6,numeric"`
	}
	if err := handlers.BindStrictJSON(c, &body); err != nil || body.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password and totp_code are required"})
		return
	}
	if err := s.adminAuthService.DisableTOTP(c.Request.Context(), adminID, body.Password, body.TOTPCode); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "2FA disabled successfully"})
}
