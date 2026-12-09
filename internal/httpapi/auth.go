package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pinnacle-backend/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookieName                  = "pinnacle_session"
	sessionTTL                         = 12 * time.Hour
	loginLimit                         = 10
	loginWindow                        = 15 * time.Minute
	authenticatedKey                   = "authenticated_session"
	loginAuditSuccess                  = "success"
	loginAuditFailure                  = "failure"
	loginFailInvalidRequest            = "invalid_request"
	loginFailPasswordTooLong           = "password_too_long"
	loginFailInvalidCredentials        = "invalid_credentials"
	loginFailAuthenticationUnavailable = "authentication_unavailable"
	loginFailRateLimited               = "rate_limited"
	loginFailRateLimiterUnavailable    = "rate_limiter_unavailable"
	loginFailSessionToken              = "session_token_generation_failed"
	loginFailSessionCreate             = "session_creation_failed"
)

type AuthRepository interface {
	GetActiveUserByEmail(context.Context, string) (db.GetActiveUserByEmailRow, error)
	CreateAuthLoginAudit(context.Context, db.CreateAuthLoginAuditParams) error
	GetActiveUserPasswordByID(context.Context, uuid.UUID) (string, error)
	ChangeUserPassword(context.Context, db.ChangeUserPasswordParams) (uuid.UUID, error)
	CreateUserSession(context.Context, db.CreateUserSessionParams) error
	GetActiveUserSession(context.Context, []byte) (db.GetActiveUserSessionRow, error)
	RevokeUserSession(context.Context, []byte) error
}

type LoginLimiter interface {
	Allow(context.Context, string, int, time.Duration) (bool, error)
}

type authHandler struct {
	logger       *slog.Logger
	repository   AuthRepository
	loginLimiter LoginLimiter
	userCache    UserCache
	cookieSecure bool
}

type loginRequest struct {
	Email    string `json:"email" binding:"required,email,max=255" format:"email" example:"dev@pinnacle.com"`
	Password string `json:"password" binding:"required,min=8" format:"password" example:"12345678"`
} // @name LoginRequest

type authUserResponse struct {
	// ID uniquely identifies the authenticated user.
	ID uuid.UUID `json:"id" format:"uuid" example:"046b6a4d-b5de-4e8d-a5ef-34cc05cb970a"`

	// Email is the normalized email associated with the active account.
	Email string `json:"email" example:"ada@pinnacle.com"`

	// MustChangePassword indicates that the user should change an initial or temporary password.
	MustChangePassword bool `json:"mustChangePassword" example:"true"`

	// DisplayName is the user's name when one has been set.
	DisplayName *string `json:"displayName,omitempty" example:"Bob The Builder"`
} // @name AuthUserResponse

type AuthResponse struct {
	// User identifies the account associated with this session.
	User authUserResponse `json:"user"`

	// ExpiresAt is the time after which the server will reject this session.
	ExpiresAt time.Time `json:"expiresAt" format:"date-time" example:"2026-12-08T22:00:00Z"`
} // @name AuthResponse

type changePasswordRequest struct {
	// CurrentPassword is the account's existing password.
	CurrentPassword string `json:"currentPassword" binding:"required" format:"password" example:"temporary-password"`

	NewPassword string `json:"newPassword" binding:"required" format:"password" example:"correct-horse-battery"`
} // @name ChangePasswordRequest

type authenticatedSession struct {
	user      db.GetActiveUserSessionRow
	tokenHash []byte
}

func RegisterAuthRoutes(router *gin.Engine, logger *slog.Logger, repository AuthRepository, cookieSecure bool, loginLimiter LoginLimiter, userCache UserCache) gin.HandlerFunc {
	handler := authHandler{
		logger:       logger,
		repository:   repository,
		loginLimiter: loginLimiter,
		userCache:    userCache,
		cookieSecure: cookieSecure,
	}

	auth := router.Group("/api/v1/auth")
	auth.POST("/login", handler.login)
	auth.POST("/logout", handler.logout)
	auth.GET("/session", handler.session)
	auth.POST("/password", handler.requireSession(true), handler.changePassword)
	return handler.requireSession(false)
}

// Login documents session creation with email and password credentials.
// @Summary Log in
// @Description Validates the supplied email and password against an account that has not been soft-deleted. Login attempts are limited to 10 per network peer IP in each 15-minute window and are recorded with their outcome, normalized email when valid, peer IP, and user-agent. Passwords and session tokens are never recorded.
// @ID Login
// @Tags Authentication
// @Accept json
// @Produce json
// @Param request body LoginRequest true "Login credentials"
// @Success 200 {object} AuthResponse "Credentials were valid and the session cookie was set."
// @Header 200 {string} Set-Cookie "HttpOnly pinnacle_session cookie containing the opaque session token."
// @Failure 400 {object} errorResponse "Malformed JSON, unknown fields, missing or invalid email/password, or a password exceeding bcrypt's 72-byte limit."
// @Failure 401 {object} errorResponse "The email or password is incorrect, or the account has been soft-deleted."
// @Failure 429 {object} errorResponse "Too many login attempts were made from this network peer IP; wait for the rate-limit window to expire."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json or a JSON-based media type."
// @Failure 500 {object} errorResponse "The login could not be completed because of an internal error."
// @Failure 503 {object} errorResponse "Login throttling is temporarily unavailable."
// @Router /api/v1/auth/login [post]
func (h authHandler) login(c *gin.Context) {
	var (
		request loginRequest
		ctx     = c.Request.Context()
	)
	if h.loginLimiter != nil {
		allowed, err := h.loginLimiter.Allow(ctx, c.RemoteIP(), loginLimit, loginWindow)
		if err != nil {
			h.recordLoginAudit(c, uuid.NullUUID{}, nil, loginAuditFailure, loginFailRateLimiterUnavailable)
			h.logger.ErrorContext(ctx, "check login rate limit", "error", err)
			c.JSON(http.StatusServiceUnavailable, errorResponse{Error: "login is temporarily unavailable"})
			return
		}
		if !allowed {
			h.recordLoginAudit(c, uuid.NullUUID{}, nil, loginAuditFailure, loginFailRateLimited)
			c.Header("Retry-After", strconv.Itoa(int(loginWindow.Seconds())))
			c.JSON(http.StatusTooManyRequests, errorResponse{Error: "too many login attempts"})
			return
		}
	}
	if !bindJSON(c, &request) {
		h.recordLoginAudit(c, uuid.NullUUID{}, nil, loginAuditFailure, loginFailInvalidRequest)
		return
	}
	request.Email = strings.ToLower(strings.TrimSpace(request.Email))
	if len(request.Password) > 72 {
		h.recordLoginAudit(c, uuid.NullUUID{}, &request.Email, loginAuditFailure, loginFailPasswordTooLong)
		c.JSON(http.StatusBadRequest, errorResponse{Error: "password must be at most 72 bytes"})
		return
	}

	user, err := h.repository.GetActiveUserByEmail(ctx, request.Email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(request.Password))
			h.recordLoginAudit(c, uuid.NullUUID{}, &request.Email, loginAuditFailure, loginFailInvalidCredentials)
			h.invalidCredentialsResponse(c)
			return
		}
		h.logger.ErrorContext(ctx, "look up user for login", "error", err)
		h.recordLoginAudit(c, uuid.NullUUID{}, &request.Email, loginAuditFailure, loginFailAuthenticationUnavailable)
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not log in"})
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(request.Password)); err != nil {
		h.recordLoginAudit(c, uuid.NullUUID{UUID: user.ID, Valid: true}, &request.Email, loginAuditFailure, loginFailInvalidCredentials)
		h.invalidCredentialsResponse(c)
		return
	}

	token, err := newSessionToken()
	if err != nil {
		h.logger.ErrorContext(ctx, "generate login session token", "error", err)
		h.recordLoginAudit(c, uuid.NullUUID{UUID: user.ID, Valid: true}, &request.Email, loginAuditFailure, loginFailSessionToken)
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not log in"})
		return
	}
	tokenHash := hashSessionToken(token)
	expiresAt := time.Now().UTC().Add(sessionTTL)
	if err := h.repository.CreateUserSession(ctx, db.CreateUserSessionParams{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: expiresAt,
	}); err != nil {
		h.logger.ErrorContext(ctx, "create login session", "user_id", user.ID, "error", err)
		h.recordLoginAudit(c, uuid.NullUUID{UUID: user.ID, Valid: true}, &request.Email, loginAuditFailure, loginFailSessionCreate)
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not log in"})
		return
	}
	if err := h.recordLoginAudit(c, uuid.NullUUID{UUID: user.ID, Valid: true}, &request.Email, loginAuditSuccess, ""); err != nil {
		if revokeErr := h.repository.RevokeUserSession(ctx, tokenHash); revokeErr != nil {
			h.logger.ErrorContext(ctx, "revoke login session after audit failure", "user_id", user.ID, "error", revokeErr)
		}
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not log in"})
		return
	}

	h.setSessionCookie(c, token, expiresAt)
	c.JSON(http.StatusOK, AuthResponse{
		User: authUserResponse{
			ID:                 user.ID,
			Email:              user.Email,
			MustChangePassword: user.MustChangePassword,
			DisplayName:        user.DisplayName,
		},
		ExpiresAt: expiresAt,
	})
}

func (h authHandler) recordLoginAudit(c *gin.Context, userID uuid.NullUUID, email *string, outcome, failureReason string) error {
	var userAgent *string
	if value := c.Request.UserAgent(); value != "" {
		if len([]rune(value)) > 1024 {
			value = string([]rune(value)[:1024])
		}
		userAgent = &value
	}

	ipAddress := ""
	if value := net.ParseIP(c.RemoteIP()); value != nil {
		ipAddress = value.String()
	}

	var reason *string
	if failureReason != "" {
		reason = &failureReason
	}
	err := h.repository.CreateAuthLoginAudit(c.Request.Context(), db.CreateAuthLoginAuditParams{
		UserID:        userID,
		Email:         email,
		Outcome:       outcome,
		FailureReason: reason,
		IpAddress:     ipAddress,
		UserAgent:     userAgent,
	})
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "record login audit", "outcome", outcome, "failure_reason", failureReason, "error", err)
	}
	return err
}

// Session GoDoc  documents the current Login state for the request's session cookie.
// @Summary Get the current session
// @Description Validates the `pinnacle_session` cookie against PostgreSQL and returns the associated active user, including the actual display name when set. The endpoint returns 401 when the cookie is missing, expired, revoked, or belongs to a deleted account.
// @ID getCurrentSession
// @Tags Authentication
// @Produce json
// @Security SessionCookie
// @Success 200 {object} AuthResponse "The request has an active login session."
// @Failure 401 {object} errorResponse "No active login session exists for this request."
// @Failure 500 {object} errorResponse "The session could not be checked because of an internal error."
// @Router /api/v1/auth/session [get]
func (h authHandler) session(c *gin.Context) {
	session, ok := h.loadSession(c)
	if !ok {
		return
	}

	c.JSON(http.StatusOK, authResponseFromSession(session.user))
}

// Logout GoDoc documents revocation of the request's server-side session.
// @Summary Log out
// @Description Revokes the session identified by the `pinnacle_session` cookie and clears that cookie. Calling logout without a cookie is safe and still returns success. If database revocation fails, the cookie is retained so the client can retry.
// @ID logout
// @Tags Authentication
// @Produce json
// @Success 204 "The session was revoked, if present, and the cookie was cleared."
// @Failure 500 {object} errorResponse "The server could not revoke the session."
// @Router /api/v1/auth/logout [post]
func (h authHandler) logout(c *gin.Context) {
	token, err := c.Cookie(sessionCookieName)
	ctx := c.Request.Context()
	if err == nil && token != "" {
		if err := h.repository.RevokeUserSession(ctx, hashSessionToken(token)); err != nil {
			h.logger.ErrorContext(ctx, "revoke login session", "error", err)
			c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not log out"})
			return
		}
	}

	h.clearSessionCookie(c)
	c.Status(http.StatusNoContent)
}

func (h authHandler) invalidCredentialsResponse(c *gin.Context) {
	c.JSON(http.StatusUnauthorized, errorResponse{Error: "invalid email or password"})
}

func (h authHandler) sessionUnauthorizedResponse(c *gin.Context, message string) {
	c.JSON(http.StatusUnauthorized, errorResponse{Error: message})
}

func (h authHandler) requireSession(allowPasswordChange bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		session, ok := h.loadSession(c)
		if !ok {
			c.Abort()
			return
		}
		if session.user.MustChangePassword && !allowPasswordChange {
			c.AbortWithStatusJSON(http.StatusForbidden, errorResponse{Error: "password change required"})
			return
		}
		c.Set(authenticatedKey, session)
		c.Next()
	}
}

func (h authHandler) loadSession(c *gin.Context) (authenticatedSession, bool) {
	token, err := c.Cookie(sessionCookieName)
	if err != nil || token == "" {
		h.sessionUnauthorizedResponse(c, "authentication required")
		return authenticatedSession{}, false
	}
	tokenHash := hashSessionToken(token)
	session, err := h.repository.GetActiveUserSession(c.Request.Context(), tokenHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			h.clearSessionCookie(c)
			h.sessionUnauthorizedResponse(c, "invalid or expired session")
			return authenticatedSession{}, false
		}
		h.logger.ErrorContext(c.Request.Context(), "check login session", "error", err)
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not check session"})
		return authenticatedSession{}, false
	}
	return authenticatedSession{user: session, tokenHash: tokenHash}, true
}

// ChangePassword documents changing a password for the user associated with the current session.
// @Summary Change the current user's password
// @Description Requires an authenticated session and the current password. Users marked `mustChangePassword` may use this route but are blocked from other protected user operations until the change succeeds. A successful change clears that flag and revokes the user's other sessions while preserving this one.
// @ID changeCurrentPassword
// @Tags Authentication
// @Accept json
// @Produce json
// @Param request body ChangePasswordRequest true "Current and new password"
// @Security SessionCookie
// @Success 200 {object} AuthResponse "The password was changed and the current session remains active."
// @Failure 400 {object} errorResponse "The JSON is invalid, the new password does not meet the requirements, or the new password matches the current password."
// @Failure 401 {object} errorResponse "The session is invalid or the current password is incorrect."
// @Failure 413 {object} errorResponse "The JSON request body exceeds the 1 MiB limit."
// @Failure 415 {object} errorResponse "The request Content-Type must be application/json."
// @Failure 500 {object} errorResponse "The password could not be changed because of an internal error."
// @Router /api/v1/auth/password [post]
func (h authHandler) changePassword(c *gin.Context) {
	var request changePasswordRequest
	if !bindJSON(c, &request) {
		return
	}
	if len(request.NewPassword) > 72 {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "new password must be at most 72 bytes"})
		return
	}

	value, exists := c.Get(authenticatedKey)
	session, ok := value.(authenticatedSession)
	if !exists || !ok {
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not change password"})
		return
	}

	ctx := c.Request.Context()
	currentHash, err := h.repository.GetActiveUserPasswordByID(ctx, session.user.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			h.clearSessionCookie(c)
			h.sessionUnauthorizedResponse(c, "invalid or expired session")
			return
		}
		h.logger.ErrorContext(ctx, "load current password for password change", "user_id", session.user.ID, "error", err)
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not change password"})
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(request.CurrentPassword)); err != nil {
		c.JSON(http.StatusUnauthorized, errorResponse{Error: "current password is incorrect"})
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(request.NewPassword)); err == nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "new password must differ from the current password"})
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(request.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		h.logger.ErrorContext(ctx, "hash replacement password", "user_id", session.user.ID, "error", err)
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not change password"})
		return
	}
	if _, err := h.repository.ChangeUserPassword(ctx, db.ChangeUserPasswordParams{
		UserID:              session.user.ID,
		NewPasswordHash:     string(newHash),
		CurrentPasswordHash: currentHash,
		SessionTokenHash:    session.tokenHash,
	}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			h.clearSessionCookie(c)
			h.sessionUnauthorizedResponse(c, "invalid or expired session")
			return
		}
		h.logger.ErrorContext(ctx, "change user password", "user_id", session.user.ID, "error", err)
		c.JSON(http.StatusInternalServerError, errorResponse{Error: "could not change password"})
		return
	}

	if h.userCache != nil {
		if err := h.userCache.Delete(ctx, "users:v1:"+session.user.ID.String()); err != nil {
			h.logger.WarnContext(ctx, "invalidate user cache after password change", "user_id", session.user.ID, "error", err)
		}
	}
	session.user.MustChangePassword = false
	c.JSON(http.StatusOK, authResponseFromSession(session.user))
}

func authResponseFromSession(session db.GetActiveUserSessionRow) AuthResponse {
	return AuthResponse{
		User: authUserResponse{
			ID:                 session.ID,
			Email:              session.Email,
			MustChangePassword: session.MustChangePassword,
			DisplayName:        session.DisplayName,
		},
		ExpiresAt: session.ExpiresAt,
	}
}

func (h authHandler) setSessionCookie(c *gin.Context, token string, expiresAt time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/api/v1",
		Expires:  expiresAt,
		MaxAge:   int(time.Until(expiresAt).Seconds()),
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h authHandler) clearSessionCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/api/v1",
		Expires:  time.Unix(1, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func newSessionToken() (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(secret), nil
}

func hashSessionToken(token string) []byte {
	hash := sha256.Sum256([]byte(token))
	return hash[:]
}

const dummyPasswordHash = "$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"
