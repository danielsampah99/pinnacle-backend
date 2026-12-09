package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pinnacle-backend/internal/db"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type authRepositoryStub struct {
	user                 db.GetActiveUserByEmailRow
	userErr              error
	lookedUpEmail        string
	passwordHash         string
	passwordErr          error
	changePasswordParams db.ChangeUserPasswordParams
	changePasswordID     uuid.UUID
	changePasswordErr    error
	createSessionParams  db.CreateUserSessionParams
	createSessionErr     error
	createSessionCalls   int
	authAuditParams      db.CreateAuthLoginAuditParams
	authAuditErr         error
	authAuditCalls       int
	session              db.GetActiveUserSessionRow
	sessionErr           error
	lookedUpSessionToken []byte
	revokedSessionToken  []byte
	revokeSessionErr     error
	revokeSessionCalls   int
}

type loginLimiterStub struct {
	allowed  bool
	err      error
	calls    int
	clientIP string
	limit    int
	window   time.Duration
}

func (s *loginLimiterStub) Allow(_ context.Context, clientIP string, limit int, window time.Duration) (bool, error) {
	s.calls++
	s.clientIP = clientIP
	s.limit = limit
	s.window = window
	return s.allowed, s.err
}

func (s *authRepositoryStub) GetActiveUserByEmail(_ context.Context, email string) (db.GetActiveUserByEmailRow, error) {
	s.lookedUpEmail = email
	return s.user, s.userErr
}

func (s *authRepositoryStub) CreateAuthLoginAudit(_ context.Context, params db.CreateAuthLoginAuditParams) error {
	s.authAuditCalls++
	s.authAuditParams = params
	return s.authAuditErr
}

func (s *authRepositoryStub) GetActiveUserPasswordByID(context.Context, uuid.UUID) (string, error) {
	return s.passwordHash, s.passwordErr
}

func (s *authRepositoryStub) ChangeUserPassword(_ context.Context, params db.ChangeUserPasswordParams) (uuid.UUID, error) {
	s.changePasswordParams = params
	return s.changePasswordID, s.changePasswordErr
}

func (s *authRepositoryStub) CreateUserSession(_ context.Context, params db.CreateUserSessionParams) error {
	s.createSessionCalls++
	s.createSessionParams = params
	return s.createSessionErr
}

func (s *authRepositoryStub) GetActiveUserSession(_ context.Context, tokenHash []byte) (db.GetActiveUserSessionRow, error) {
	s.lookedUpSessionToken = append([]byte(nil), tokenHash...)
	return s.session, s.sessionErr
}

func (s *authRepositoryStub) RevokeUserSession(_ context.Context, tokenHash []byte) error {
	s.revokeSessionCalls++
	s.revokedSessionToken = append([]byte(nil), tokenHash...)
	return s.revokeSessionErr
}

func newAuthTestRouter(repository AuthRepository, cookieSecure bool) *gin.Engine {
	return newAuthTestRouterWithLimiter(repository, cookieSecure, nil, nil)
}

func newAuthTestRouterWithLimiter(repository AuthRepository, cookieSecure bool, limiter LoginLimiter, cache UserCache) *gin.Engine {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(logger, readinessStub{})
	RegisterAuthRoutes(router, logger, repository, cookieSecure, limiter, cache)
	return router
}

func TestLoginCreatesSessionAndSessionEndpointReportsCurrentUser(t *testing.T) {
	password := "correct-horse-battery"
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	displayName := "Ada Lovelace"
	expiresAt := time.Now().UTC().Add(sessionTTL)
	repository := &authRepositoryStub{
		user: db.GetActiveUserByEmailRow{
			ID:                 userID,
			Email:              "ada@example.com",
			PasswordHash:       string(passwordHash),
			DisplayName:        &displayName,
			MustChangePassword: true,
		},
		session: db.GetActiveUserSessionRow{
			ID:                 userID,
			Email:              "ada@example.com",
			DisplayName:        &displayName,
			MustChangePassword: true,
			ExpiresAt:          expiresAt,
		},
	}
	router := newAuthTestRouter(repository, false)
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"ADA@example.com","password":"`+password+`"}`))
	loginRequest.Header.Set("Content-Type", "application/json")
	loginRequest.Header.Set("User-Agent", "Pinnacle Test Browser/1.0")
	loginRequest.RemoteAddr = "198.51.100.22:4567"
	loginResponse := httptest.NewRecorder()
	router.ServeHTTP(loginResponse, loginRequest)

	if loginResponse.Code != http.StatusOK {
		t.Fatalf("expected login status %d, got %d: %s", http.StatusOK, loginResponse.Code, loginResponse.Body.String())
	}
	var loggedIn AuthResponse
	if err := json.Unmarshal(loginResponse.Body.Bytes(), &loggedIn); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if loggedIn.User.DisplayName == nil || *loggedIn.User.DisplayName != displayName {
		t.Fatalf("login response has incorrect displayName: %+v", loggedIn.User.DisplayName)
	}
	if repository.lookedUpEmail != "ada@example.com" {
		t.Fatalf("expected normalized email lookup, got %q", repository.lookedUpEmail)
	}
	if repository.createSessionCalls != 1 || repository.createSessionParams.UserID != userID {
		t.Fatalf("expected one session for user %s, got %+v", userID, repository.createSessionParams)
	}
	if repository.authAuditCalls != 1 || repository.authAuditParams.Outcome != "success" || repository.authAuditParams.FailureReason != nil {
		t.Fatalf("expected one successful login audit, got %+v", repository.authAuditParams)
	}
	if !repository.authAuditParams.UserID.Valid || repository.authAuditParams.UserID.UUID != userID || repository.authAuditParams.Email == nil || *repository.authAuditParams.Email != "ada@example.com" {
		t.Fatalf("login audit did not identify the account: %+v", repository.authAuditParams)
	}
	if repository.authAuditParams.IpAddress != "198.51.100.22" || repository.authAuditParams.UserAgent == nil || *repository.authAuditParams.UserAgent != "Pinnacle Test Browser/1.0" {
		t.Fatalf("login audit did not capture client metadata: %+v", repository.authAuditParams)
	}
	cookies := loginResponse.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected one session cookie, got %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != sessionCookieName || cookie.Value == "" {
		t.Fatalf("unexpected session cookie: %+v", cookie)
	}
	if !cookie.HttpOnly || cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/api/v1" {
		t.Fatalf("unexpected session cookie attributes: %+v", cookie)
	}
	if got := hashSessionToken(cookie.Value); string(got) != string(repository.createSessionParams.TokenHash) {
		t.Fatal("database session token hash does not match the issued cookie")
	}
	if strings.Contains(loginResponse.Body.String(), cookie.Value) || strings.Contains(loginResponse.Body.String(), passwordHashString(passwordHash)) {
		t.Fatalf("login response must not include the session token or password hash: %s", loginResponse.Body.String())
	}

	checkRequest := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	checkRequest.AddCookie(cookie)
	checkResponse := httptest.NewRecorder()
	router.ServeHTTP(checkResponse, checkRequest)
	if checkResponse.Code != http.StatusOK {
		t.Fatalf("expected session status %d, got %d: %s", http.StatusOK, checkResponse.Code, checkResponse.Body.String())
	}
	if string(repository.lookedUpSessionToken) != string(repository.createSessionParams.TokenHash) {
		t.Fatal("session lookup did not hash the cookie token consistently")
	}
	var current AuthResponse
	if err := json.Unmarshal(checkResponse.Body.Bytes(), &current); err != nil {
		t.Fatalf("decode current-session response: %v", err)
	}
	if current.User.ID != userID || current.User.Email != "ada@example.com" || !current.User.MustChangePassword {
		t.Fatalf("unexpected current user: %+v", current.User)
	}
	if !current.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("expected session expiry %s, got %s", expiresAt, current.ExpiresAt)
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logoutRequest.AddCookie(cookie)
	logoutResponse := httptest.NewRecorder()
	router.ServeHTTP(logoutResponse, logoutRequest)
	if logoutResponse.Code != http.StatusNoContent {
		t.Fatalf("expected logout status %d, got %d: %s", http.StatusNoContent, logoutResponse.Code, logoutResponse.Body.String())
	}
	if repository.revokeSessionCalls != 1 || string(repository.revokedSessionToken) != string(repository.createSessionParams.TokenHash) {
		t.Fatal("logout did not revoke the cookie's session")
	}
	clearedCookie := logoutResponse.Result().Cookies()[0]
	if clearedCookie.Name != sessionCookieName || clearedCookie.MaxAge != -1 {
		t.Fatalf("logout did not clear the session cookie: %+v", clearedCookie)
	}
}

func TestLoginUsesSameUnauthorizedResponseForUnknownUserAndBadPassword(t *testing.T) {
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("correct-horse-battery"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	wrongPasswordUserID := uuid.New()
	tests := []struct {
		name       string
		repository *authRepositoryStub
		wantUserID uuid.NullUUID
	}{
		{
			name:       "unknown user",
			repository: &authRepositoryStub{userErr: sql.ErrNoRows},
		},
		{
			name: "wrong password",
			repository: &authRepositoryStub{user: db.GetActiveUserByEmailRow{
				ID:           wrongPasswordUserID,
				Email:        "ada@example.com",
				PasswordHash: string(passwordHash),
			}},
			wantUserID: uuid.NullUUID{UUID: wrongPasswordUserID, Valid: true},
		},
	}

	var firstBody string
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := newAuthTestRouter(test.repository, false)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"ada@example.com","password":"wrong-password"}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != http.StatusUnauthorized {
				t.Fatalf("expected status %d, got %d: %s", http.StatusUnauthorized, response.Code, response.Body.String())
			}
			if len(response.Result().Cookies()) != 0 || test.repository.createSessionCalls != 0 {
				t.Fatal("invalid credentials must not create a session cookie or database session")
			}
			if test.repository.authAuditCalls != 1 || test.repository.authAuditParams.Outcome != "failure" || test.repository.authAuditParams.FailureReason == nil || *test.repository.authAuditParams.FailureReason != "invalid_credentials" {
				t.Fatalf("expected an invalid-credentials audit, got %+v", test.repository.authAuditParams)
			}
			if test.repository.authAuditParams.UserID.Valid != test.wantUserID.Valid || (test.wantUserID.Valid && test.repository.authAuditParams.UserID.UUID != test.wantUserID.UUID) {
				t.Fatalf("audit has incorrect user association: %+v", test.repository.authAuditParams.UserID)
			}
			if firstBody == "" {
				firstBody = response.Body.String()
			} else if response.Body.String() != firstBody {
				t.Fatalf("credential failures should be indistinguishable: %q vs %q", firstBody, response.Body.String())
			}
		})
	}
}

func TestLoginDoesNotCreateSessionWhenSuccessfulAuditCannotBeStored(t *testing.T) {
	password := "correct-horse-battery"
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	repository := &authRepositoryStub{
		user: db.GetActiveUserByEmailRow{
			ID:           uuid.New(),
			Email:        "ada@example.com",
			PasswordHash: string(passwordHash),
		},
		authAuditErr: errors.New("audit store unavailable"),
	}
	router := newAuthTestRouter(repository, false)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"ada@example.com","password":"`+password+`"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("expected status %d when successful audit storage fails, got %d: %s", http.StatusInternalServerError, response.Code, response.Body.String())
	}
	if len(response.Result().Cookies()) != 0 || repository.createSessionCalls != 1 || repository.revokeSessionCalls != 1 {
		t.Fatal("login must revoke the unissued session when its success audit cannot be stored")
	}
	if string(repository.revokedSessionToken) != string(repository.createSessionParams.TokenHash) {
		t.Fatal("login did not revoke the session whose audit could not be stored")
	}
}

func TestLoginAuditsMalformedRequest(t *testing.T) {
	repository := &authRepositoryStub{}
	router := newAuthTestRouter(repository, false)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader("{"))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected status %d, got %d: %s", http.StatusBadRequest, response.Code, response.Body.String())
	}
	if repository.authAuditCalls != 1 || repository.authAuditParams.Outcome != "failure" || repository.authAuditParams.FailureReason == nil || *repository.authAuditParams.FailureReason != "invalid_request" {
		t.Fatalf("expected invalid-request audit, got %+v", repository.authAuditParams)
	}
	if repository.authAuditParams.Email != nil || repository.authAuditParams.UserID.Valid {
		t.Fatalf("malformed request audit should not associate an account: %+v", repository.authAuditParams)
	}
}

func TestSessionWithoutCookieReturnsUnauthorized(t *testing.T) {
	repository := &authRepositoryStub{}
	router := newAuthTestRouter(repository, false)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil))

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, response.Code)
	}
	if !strings.Contains(response.Body.String(), "authentication required") {
		t.Fatalf("session endpoint returned an inappropriate error: %s", response.Body.String())
	}
	if len(repository.lookedUpSessionToken) != 0 {
		t.Fatal("missing cookie should not reach the session repository")
	}
}

func TestInvalidSessionReturnsSessionSpecificUnauthorizedAndClearsCookie(t *testing.T) {
	repository := &authRepositoryStub{sessionErr: sql.ErrNoRows}
	router := newAuthTestRouter(repository, false)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "expired-session-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "invalid or expired session") {
		t.Fatalf("expected session-specific unauthorized response, got %d: %s", response.Code, response.Body.String())
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName || cookies[0].MaxAge != -1 {
		t.Fatalf("expired session cookie was not cleared: %+v", cookies)
	}
}

func TestLogoutRetainsCookieWhenRevocationFails(t *testing.T) {
	repository := &authRepositoryStub{revokeSessionErr: errors.New("database unavailable")}
	router := newAuthTestRouter(repository, false)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("expected logout status %d, got %d", http.StatusInternalServerError, response.Code)
	}
	if got := response.Header().Get("Set-Cookie"); got != "" {
		t.Fatalf("failed revocation must retain the session cookie for retry, got Set-Cookie %q", got)
	}
}

func TestLoginRateLimiterRejectsAndFailsClosed(t *testing.T) {
	tests := []struct {
		name       string
		limiter    *loginLimiterStub
		wantStatus int
		wantReason string
	}{
		{name: "limited", limiter: &loginLimiterStub{allowed: false}, wantStatus: http.StatusTooManyRequests, wantReason: "rate_limited"},
		{name: "limiter unavailable", limiter: &loginLimiterStub{err: errors.New("Dragonfly unavailable")}, wantStatus: http.StatusServiceUnavailable, wantReason: "rate_limiter_unavailable"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repository := &authRepositoryStub{}
			router := newAuthTestRouterWithLimiter(repository, false, test.limiter, nil)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"ada@example.com","password":"wrong-password"}`))
			request.Header.Set("Content-Type", "application/json")
			request.RemoteAddr = "198.51.100.40:1234"
			request.Header.Set("X-Forwarded-For", "203.0.113.99")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("expected status %d, got %d: %s", test.wantStatus, response.Code, response.Body.String())
			}
			if test.limiter.calls != 1 || test.limiter.limit != loginLimit || test.limiter.window != loginWindow {
				t.Fatalf("login limiter received unexpected settings: %+v", test.limiter)
			}
			if test.limiter.clientIP != "198.51.100.40" {
				t.Fatalf("login limiter used %q instead of the request peer address", test.limiter.clientIP)
			}
			if repository.lookedUpEmail != "" {
				t.Fatal("rate-limited login request reached the user repository")
			}
			if repository.authAuditCalls != 1 || repository.authAuditParams.Outcome != "failure" || repository.authAuditParams.FailureReason == nil || *repository.authAuditParams.FailureReason != test.wantReason {
				t.Fatalf("expected %q audit, got %+v", test.wantReason, repository.authAuditParams)
			}
			if test.wantStatus == http.StatusTooManyRequests && response.Header().Get("Retry-After") != "900" {
				t.Fatalf("expected Retry-After 900, got %q", response.Header().Get("Retry-After"))
			}
		})
	}
}

func TestChangePasswordClearsForcedChangeFlagAndKeepsCurrentSession(t *testing.T) {
	userID := uuid.New()
	displayName := "Ada Lovelace"
	oldPassword := "temporary-password"
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(oldPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	repository := &authRepositoryStub{
		passwordHash:     string(passwordHash),
		changePasswordID: userID,
		session: db.GetActiveUserSessionRow{
			ID:                 userID,
			Email:              "ada@example.com",
			DisplayName:        &displayName,
			MustChangePassword: true,
			ExpiresAt:          time.Now().UTC().Add(sessionTTL),
		},
	}
	cache := &userCacheStub{entries: map[string]string{"users:v1:" + userID.String(): "cached"}}
	router := newAuthTestRouterWithLimiter(repository, false, nil, cache)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/password", strings.NewReader(`{"currentPassword":"`+oldPassword+`","newPassword":"correct-horse-battery"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "active-session-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, response.Code, response.Body.String())
	}
	if repository.changePasswordParams.UserID != userID || string(repository.changePasswordParams.SessionTokenHash) != string(hashSessionToken("active-session-token")) {
		t.Fatalf("password change did not target the current user/session: %+v", repository.changePasswordParams)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(repository.changePasswordParams.NewPasswordHash), []byte("correct-horse-battery")); err != nil {
		t.Fatalf("stored replacement password hash is invalid: %v", err)
	}
	if repository.changePasswordParams.CurrentPasswordHash != string(passwordHash) {
		t.Fatal("password update did not guard against a concurrently changed password")
	}
	if _, exists := cache.entries["users:v1:"+userID.String()]; exists {
		t.Fatal("password change did not invalidate the user's cached representation")
	}
	var result AuthResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode password-change response: %v", err)
	}
	if result.User.MustChangePassword || result.User.DisplayName == nil || *result.User.DisplayName != displayName {
		t.Fatalf("password change response did not reflect the updated user: %+v", result.User)
	}
}

func TestChangePasswordRejectsIncorrectCurrentPassword(t *testing.T) {
	userID := uuid.New()
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("temporary-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	repository := &authRepositoryStub{
		passwordHash: string(passwordHash),
		session: db.GetActiveUserSessionRow{
			ID:                 userID,
			MustChangePassword: true,
			ExpiresAt:          time.Now().UTC().Add(sessionTTL),
		},
	}
	cacheKey := "users:v1:" + userID.String()
	cache := &userCacheStub{entries: map[string]string{cacheKey: "cached"}}
	router := newAuthTestRouterWithLimiter(repository, false, nil, cache)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/password", strings.NewReader(`{"currentPassword":"incorrect-password","newPassword":"correct-horse-battery"}`))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "active-session-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), "current password is incorrect") {
		t.Fatalf("expected incorrect-current-password response, got %d: %s", response.Code, response.Body.String())
	}
	if repository.changePasswordParams.UserID != uuid.Nil {
		t.Fatal("incorrect current password reached the password update query")
	}
	if _, exists := cache.entries[cacheKey]; !exists {
		t.Fatal("incorrect current password invalidated the user's cached representation")
	}
}

func TestProtectedOperationsRequirePasswordChangeFirst(t *testing.T) {
	repository := &authRepositoryStub{session: db.GetActiveUserSessionRow{MustChangePassword: true}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(logger, readinessStub{})
	protected := RegisterAuthRoutes(router, logger, repository, false, nil, nil)
	router.GET("/protected", protected, func(c *gin.Context) { c.Status(http.StatusNoContent) })
	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "active-session-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "password change required") {
		t.Fatalf("expected forced password change to block protected operation, got %d: %s", response.Code, response.Body.String())
	}
}

func passwordHashString(hash []byte) string {
	return string(hash)
}
