package handlers

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/uduxpass/backend/internal/usecases/auth"
	"github.com/uduxpass/backend/internal/usecases/sessions"
)

// AuthHandler handles authentication HTTP requests
type AuthHandler struct {
	authService     *auth.AuthService
	refreshSessions *sessions.Store
}

// NewAuthHandler creates a new authentication handler
func NewAuthHandler(authService *auth.AuthService, refreshSessions *sessions.Store) *AuthHandler {
	return &AuthHandler{authService: authService, refreshSessions: refreshSessions}
}

// RegisterEmailUser handles email user registration
func (h *AuthHandler) RegisterEmailUser(c *gin.Context) {
	var req auth.RegisterRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request format",
			"details": "request body is invalid",
		})
		return
	}
	if err := req.ValidateAliases(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed", "details": "request fields are invalid"})
		return
	}
	req.NormalizeAliases()
	if req.FirstName == "" || req.LastName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed", "details": "first and last name are required"})
		return
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))

	// Validate request
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Validation failed",
			"details": "request body is invalid",
		})
		return
	}

	response, err := h.authService.Register(c.Request.Context(), &req)
	if err != nil {
		handleError(c, err)
		return
	}

	if err := h.refreshSessions.Issue(c.Request.Context(), sessions.PrincipalUser, response.User.ID, response.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
		return
	}
	setRefreshTokenCookie(c, response.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		response.RefreshToken = ""
	}
	c.JSON(http.StatusCreated, response)
}

// LoginEmailUser handles email user login
func (h *AuthHandler) LoginEmailUser(c *gin.Context) {
	var req auth.LoginRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request format",
			"details": "request body is invalid",
		})
		return
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))

	// Validate normalized login request
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Validation failed",
			"details": "request fields are invalid",
		})
		return
	}

	response, err := h.authService.Login(c.Request.Context(), &req)
	if err != nil {
		handleError(c, err)
		return
	}

	// GAP-2: Set HttpOnly refresh-token cookie so the Next.js
	// frontend can silently refresh without ever reading the token in JS.
	// Also keeps refresh_token in JSON body for backwards-compatibility with
	// non-browser clients (mobile, scanner app).
	if err := h.refreshSessions.Issue(c.Request.Context(), sessions.PrincipalUser, response.User.ID, response.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
		return
	}
	setRefreshTokenCookie(c, response.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		response.RefreshToken = ""
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    response,
	})
}

// InitiatePhoneAuth handles mobile-number + OTP sign-in/sign-up initiation.
// Generic phone identity, independent of MoMo payment. Same entry point for new
// and returning users — the account is created on first successful verification.
func (h *AuthHandler) InitiatePhoneAuth(c *gin.Context) {
	var req struct {
		Phone string `json:"phone" validate:"required,max=32"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request format"})
		return
	}
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "a valid phone number is required"})
		return
	}
	req.Phone = strings.TrimSpace(req.Phone)

	if err := h.authService.InitiatePhoneAuth(c.Request.Context(), req.Phone); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Verification code sent to your phone",
		"phone":   req.Phone,
	})
}

// VerifyPhoneAuth verifies the phone OTP and returns an authenticated session
// (creating the user on first verification), mirroring the email login response.
func (h *AuthHandler) VerifyPhoneAuth(c *gin.Context) {
	var req struct {
		Phone string `json:"phone" validate:"required,max=32"`
		OTP   string `json:"otp" validate:"omitempty,min=4,max=12,numeric"`
		Code  string `json:"code" validate:"omitempty,min=4,max=12,numeric"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request format"})
		return
	}
	req.Phone = strings.TrimSpace(req.Phone)
	if req.OTP != "" && req.Code != "" && req.OTP != req.Code {
		c.JSON(http.StatusBadRequest, gin.H{"error": "conflicting otp aliases"})
		return
	}
	code := req.OTP
	if code == "" {
		code = req.Code
	}
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "verification code is required"})
		return
	}

	response, err := h.authService.VerifyPhoneAuth(c.Request.Context(), req.Phone, code)
	if err != nil {
		handleError(c, err)
		return
	}

	if err := h.refreshSessions.Issue(c.Request.Context(), sessions.PrincipalUser, response.User.ID, response.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
		return
	}
	setRefreshTokenCookie(c, response.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		response.RefreshToken = ""
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": response})
}

// InitiateMoMoAuth is a backwards-compatible alias for InitiatePhoneAuth so the
// existing /auth/momo/* routes and frontend keep working. Phone identity and MoMo
// payment are now separate concerns; both use the same phone-OTP login.
func (h *AuthHandler) InitiateMoMoAuth(c *gin.Context) { h.InitiatePhoneAuth(c) }

// VerifyMoMoOTP is a backwards-compatible alias for VerifyPhoneAuth.
func (h *AuthHandler) VerifyMoMoOTP(c *gin.Context) { h.VerifyPhoneAuth(c) }

// GoogleAuth verifies a Google ID token (credential) from Google Identity Services,
// finds-or-creates the user by the Google-verified email, and returns an authenticated
// session — same response shape as email/phone login.
func (h *AuthHandler) GoogleAuth(c *gin.Context) {
	var req struct {
		Credential string `json:"credential" validate:"omitempty,min=16,max=16384"`
		IDToken    string `json:"id_token" validate:"omitempty,min=16,max=16384"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request format"})
		return
	}
	if req.Credential != "" && req.IDToken != "" && req.Credential != req.IDToken {
		c.JSON(http.StatusBadRequest, gin.H{"error": "conflicting Google token aliases"})
		return
	}
	token := req.Credential
	if token == "" {
		token = req.IDToken
	}
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Google credential is required"})
		return
	}

	response, err := h.authService.LoginWithGoogle(c.Request.Context(), token)
	if err != nil {
		handleError(c, err)
		return
	}

	if err := h.refreshSessions.Issue(c.Request.Context(), sessions.PrincipalUser, response.User.ID, response.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
		return
	}
	setRefreshTokenCookie(c, response.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		response.RefreshToken = ""
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": response})
}

// RefreshToken handles token refresh.
// GAP-2: accepts refresh token from HttpOnly cookie (Next.js web) OR JSON body (mobile/scanner).
func (h *AuthHandler) RefreshToken(c *gin.Context) {
	// 1. Try HttpOnly cookie (Next.js sends this automatically via withCredentials)
	refreshToken := ""
	if cookie, err := c.Cookie("refresh_token"); err == nil && cookie != "" {
		refreshToken = cookie
	}
	// 2. Fall back to JSON body (scanner PWA, mobile app, API clients)
	if refreshToken == "" {
		var req struct {
			RefreshToken string `json:"refresh_token" validate:"omitempty,min=32,max=8192"`
		}
		if err := BindOptionalStrictJSON(c, &req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid refresh request"})
			return
		}
		refreshToken = req.RefreshToken
	}
	if refreshToken == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token required — send in cookie or body"})
		return
	}

	response, err := h.authService.RefreshToken(c.Request.Context(), refreshToken)
	if err != nil {
		handleError(c, err)
		return
	}

	if err := h.refreshSessions.Rotate(c.Request.Context(), sessions.PrincipalUser, response.User.ID, refreshToken, response.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		ClearUserRefreshTokenCookie(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or reused refresh token"})
		return
	}
	// Rotate cookie only after the one-time session transition commits.
	setRefreshTokenCookie(c, response.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		response.RefreshToken = ""
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": response})
}

func setRefreshTokenCookie(c *gin.Context, refreshToken string) {
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	sameSite := http.SameSiteStrictMode
	if isHTTPS && isCrossOriginRequest(c) {
		sameSite = http.SameSiteNoneMode
	}

	http.SetCookie(c.Writer, &http.Cookie{
		Name:     "refresh_token",
		Value:    refreshToken,
		Path:     "/v1/auth",
		MaxAge:   int((7 * 24 * time.Hour).Seconds()),
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: sameSite,
	})
	setCSRFCookie(c, userCSRFCookieName)
}

func ClearUserRefreshTokenCookie(c *gin.Context) {
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	http.SetCookie(c.Writer, &http.Cookie{Name: "refresh_token", Value: "", Path: "/v1/auth", MaxAge: -1, Expires: time.Unix(1, 0), HttpOnly: true, Secure: isHTTPS, SameSite: http.SameSiteStrictMode})
	clearCSRFCookie(c, userCSRFCookieName)
}

func isCrossOriginRequest(c *gin.Context) bool {
	origin := c.GetHeader("Origin")
	if origin == "" {
		return false
	}

	originURL, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return !strings.EqualFold(originURL.Host, c.Request.Host)
}
