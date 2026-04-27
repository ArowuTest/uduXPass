package handlers

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/uduxpass/backend/internal/usecases/auth"
)

// AuthHandler handles authentication HTTP requests
type AuthHandler struct {
	authService *auth.AuthService
}

// NewAuthHandler creates a new authentication handler
func NewAuthHandler(authService *auth.AuthService) *AuthHandler {
	return &AuthHandler{
		authService: authService,
	}
}

// RegisterEmailUser handles email user registration
func (h *AuthHandler) RegisterEmailUser(c *gin.Context) {
	var req auth.RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request format",
			"details": err.Error(),
		})
		return
	}
	req.NormalizeAliases()

	// Validate request
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Validation failed",
			"details": err.Error(),
		})
		return
	}

	response, err := h.authService.Register(c.Request.Context(), &req)
	if err != nil {
		handleError(c, err)
		return
	}

	setRefreshTokenCookie(c, response.RefreshToken)
	c.JSON(http.StatusCreated, response)
}

// LoginEmailUser handles email user login
func (h *AuthHandler) LoginEmailUser(c *gin.Context) {
	var req auth.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request format",
			"details": err.Error(),
		})
		return
	}

	// Validate request
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Validation failed",
			"details": err.Error(),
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
	setRefreshTokenCookie(c, response.RefreshToken)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    response,
	})
}

// InitiateMoMoAuth handles MoMo authentication initiation
func (h *AuthHandler) InitiateMoMoAuth(c *gin.Context) {
	type InitiateMoMoAuthRequest struct {
		Phone string `json:"phone" validate:"required"`
	}

	var req InitiateMoMoAuthRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request format",
			"details": err.Error(),
		})
		return
	}

	// Validate request
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Validation failed",
			"details": err.Error(),
		})
		return
	}

	// For now, use email-based OTP as a stub
	// In production, this would integrate with MoMo API
	err := h.authService.SendOTP(c.Request.Context(), req.Phone+"@momo.temp")
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "OTP sent to phone number",
		"phone":   req.Phone,
	})
}

// VerifyMoMoOTP handles MoMo OTP verification
func (h *AuthHandler) VerifyMoMoOTP(c *gin.Context) {
	type VerifyMoMoOTPRequest struct {
		Phone string `json:"phone" validate:"required"`
		OTP   string `json:"otp" validate:"required"`
	}

	var req VerifyMoMoOTPRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request format",
			"details": err.Error(),
		})
		return
	}

	// Validate request
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Validation failed",
			"details": err.Error(),
		})
		return
	}

	// For now, use email-based OTP verification as a stub
	// In production, this would integrate with MoMo API
	err := h.authService.VerifyOTP(c.Request.Context(), req.Phone+"@momo.temp", req.OTP)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "OTP verified successfully",
		"phone":   req.Phone,
	})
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
			RefreshToken string `json:"refresh_token"`
		}
		_ = c.ShouldBindJSON(&req)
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

	// Rotate cookie so every refresh extends the session.
	setRefreshTokenCookie(c, response.RefreshToken)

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
