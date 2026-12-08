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
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
)

type userRepositoryStub struct {
	createParams db.CreateUserParams
	createResult db.CreateUserRow
	createErr    error
	createCalls  int
	getResult    db.GetActiveUserByIDRow
	getErr       error
	getCalls     int
}

func (s *userRepositoryStub) CreateUser(_ context.Context, params db.CreateUserParams) (db.CreateUserRow, error) {
	s.createCalls++
	s.createParams = params
	return s.createResult, s.createErr
}

func (s *userRepositoryStub) GetActiveUserByID(_ context.Context, _ uuid.UUID) (db.GetActiveUserByIDRow, error) {
	s.getCalls++
	return s.getResult, s.getErr
}

type userCacheStub struct {
	entries   map[string]string
	getErr    error
	setErr    error
	deleteErr error
	setTTL    time.Duration
}

func (s *userCacheStub) Get(_ context.Context, key string) (string, bool, error) {
	if s.getErr != nil {
		return "", false, s.getErr
	}
	value, ok := s.entries[key]
	return value, ok, nil
}

func (s *userCacheStub) Set(_ context.Context, key, value string, ttl time.Duration) error {
	if s.setErr != nil {
		return s.setErr
	}
	if s.entries == nil {
		s.entries = make(map[string]string)
	}
	s.entries[key] = value
	s.setTTL = ttl
	return nil
}

func (s *userCacheStub) Delete(_ context.Context, key string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	delete(s.entries, key)
	return nil
}

func newUserTestRouter(repository UserRepository, cache UserCache) *gin.Engine {
	return newUserTestRouterWithPasswordChange(repository, cache, false)
}

func newUserTestRouterWithPasswordChange(repository UserRepository, cache UserCache, mustChangePassword bool) *gin.Engine {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(logger, readinessStub{})
	authRepository := &authRepositoryStub{session: db.GetActiveUserSessionRow{
		ID:                 uuid.New(),
		MustChangePassword: mustChangePassword,
		ExpiresAt:          time.Now().UTC().Add(sessionTTL),
	}}
	requireSession := RegisterAuthRoutes(router, logger, authRepository, false, nil, cache)
	RegisterUserRoutes(router, logger, repository, cache, requireSession)
	return router
}

func addTestSessionCookie(request *http.Request) {
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "test-session-token"})
}

func TestCreateUserValidatesAndHashesPassword(t *testing.T) {
	userID := uuid.New()
	branchID := uuid.New()
	name := "Ada Lovelace"
	repository := &userRepositoryStub{createResult: db.CreateUserRow{
		ID:                 userID,
		Email:              "ada@example.com",
		DisplayName:        &name,
		BranchID:           uuid.NullUUID{UUID: branchID, Valid: true},
		MustChangePassword: true,
		CreatedAt:          time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
	}}
	cache := &userCacheStub{}
	router := newUserTestRouter(repository, cache)
	body := `{"email":"ADA@Example.com","password":"correct-horse-battery","displayName":" Ada Lovelace ","branchId":"` + branchID.String() + `"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("expected status %d, got %d: %s", http.StatusCreated, response.Code, response.Body.String())
	}
	if repository.createCalls != 1 {
		t.Fatalf("expected one create call, got %d", repository.createCalls)
	}
	if repository.createParams.Email != "ada@example.com" {
		t.Fatalf("expected normalized email, got %q", repository.createParams.Email)
	}
	if repository.createParams.DisplayName == nil || *repository.createParams.DisplayName != name {
		t.Fatalf("unexpected display name: %+v", repository.createParams.DisplayName)
	}
	if !repository.createParams.BranchID.Valid || repository.createParams.BranchID.UUID != branchID {
		t.Fatalf("unexpected branch ID: %+v", repository.createParams.BranchID)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(repository.createParams.PasswordHash), []byte("correct-horse-battery")); err != nil {
		t.Fatalf("password was not hashed correctly: %v", err)
	}
	if strings.Contains(response.Body.String(), repository.createParams.PasswordHash) || strings.Contains(response.Body.String(), "password_hash") {
		t.Fatalf("response must not contain password hash: %s", response.Body.String())
	}
	if got := response.Header().Get("Location"); got != "/api/v1/users/"+userID.String() {
		t.Fatalf("unexpected Location header: %q", got)
	}
}

func TestCreateUserRejectsInvalidBodies(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: `{"email":`},
		{name: "unknown field", body: `{"email":"ada@example.com","password":"correct-horse-battery","password_hash":"bad"}`},
		{name: "invalid email", body: `{"email":"not-an-email","password":"correct-horse-battery"}`},
		{name: "short password", body: `{"email":"ada@example.com","password":"short"}`},
		{name: "invalid branch UUID", body: `{"email":"ada@example.com","password":"correct-horse-battery","branchId":"bad"}`},
		{name: "invalid department UUID", body: `{"email":"ada@example.com","password":"correct-horse-battery","departmentId":"bad"}`},
		{name: "zero branch UUID", body: `{"email":"ada@example.com","password":"correct-horse-battery","branchId":"00000000-0000-0000-0000-000000000000"}`},
		{name: "oversized bcrypt password", body: `{"email":"ada@example.com","password":"` + strings.Repeat("a", 73) + `"}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repository := &userRepositoryStub{}
			router := newUserTestRouter(repository, &userCacheStub{})
			request := httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("expected status %d, got %d: %s", http.StatusBadRequest, response.Code, response.Body.String())
			}
			if repository.createCalls != 0 {
				t.Fatalf("invalid body reached repository %d times", repository.createCalls)
			}
		})
	}
}

func TestCreateUserAllowsOmittedOrNullOptionalUUIDAssignments(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "omitted",
			body: `{"email":"ada@example.com","password":"correct-horse-battery"}`,
		},
		{
			name: "null",
			body: `{"email":"ada@example.com","password":"correct-horse-battery","branchId":null,"departmentId":null}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repository := &userRepositoryStub{createResult: db.CreateUserRow{ID: uuid.New()}}
			router := newUserTestRouter(repository, &userCacheStub{})
			request := httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != http.StatusCreated {
				t.Fatalf("expected status %d, got %d: %s", http.StatusCreated, response.Code, response.Body.String())
			}
			if repository.createParams.BranchID.Valid || repository.createParams.DepartmentID.Valid {
				t.Fatalf("expected optional assignments to remain unset, got branch=%+v department=%+v", repository.createParams.BranchID, repository.createParams.DepartmentID)
			}
		})
	}
}

func TestCreateUserDuplicateEmailReturnsConflict(t *testing.T) {
	repository := &userRepositoryStub{createErr: &pgconn.PgError{
		Code:           "23505",
		ConstraintName: "users_active_email_lower_unique_idx",
	}}
	router := newUserTestRouter(repository, &userCacheStub{})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(`{"email":"ada@example.com","password":"correct-horse-battery"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusConflict {
		t.Fatalf("expected status %d, got %d: %s", http.StatusConflict, response.Code, response.Body.String())
	}
}

func TestGetUserUsesCacheAndFallsBackToDatabase(t *testing.T) {
	userID := uuid.New()
	cacheResponse := CreateUserResponse{ID: userID, Email: "cached@example.com", CreatedAt: time.Now().UTC()}
	encoded, err := json.Marshal(cacheResponse)
	if err != nil {
		t.Fatal(err)
	}
	cache := &userCacheStub{entries: map[string]string{"users:v1:" + userID.String(): string(encoded)}}
	repository := &userRepositoryStub{}
	router := newUserTestRouter(repository, cache)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/users/"+userID.String(), nil)
	addTestSessionCookie(request)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, response.Code)
	}
	if repository.getCalls != 0 {
		t.Fatalf("expected cache hit to skip database, got %d database calls", repository.getCalls)
	}

	cache.entries = make(map[string]string)
	repository.getResult = db.GetActiveUserByIDRow{
		ID:        userID,
		Email:     "database@example.com",
		CreatedAt: time.Now().UTC(),
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/users/"+userID.String(), nil)
	addTestSessionCookie(request)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d after cache miss, got %d: %s", http.StatusOK, response.Code, response.Body.String())
	}
	if repository.getCalls != 1 {
		t.Fatalf("expected one database fallback, got %d", repository.getCalls)
	}
	if cache.setTTL != userCacheTTL {
		t.Fatalf("expected cache TTL %s, got %s", userCacheTTL, cache.setTTL)
	}
	if !strings.Contains(cache.entries["users:v1:"+userID.String()], "database@example.com") {
		t.Fatalf("database result was not cached: %q", cache.entries["users:v1:"+userID.String()])
	}
}

func TestGetUserHandlesInvalidIDAndMissingUser(t *testing.T) {
	repository := &userRepositoryStub{getErr: sql.ErrNoRows}
	router := newUserTestRouter(repository, &userCacheStub{})

	badIDResponse := httptest.NewRecorder()
	badIDRequest := httptest.NewRequest(http.MethodGet, "/api/v1/users/not-a-uuid", nil)
	addTestSessionCookie(badIDRequest)
	router.ServeHTTP(badIDResponse, badIDRequest)
	if badIDResponse.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid ID status %d, got %d", http.StatusBadRequest, badIDResponse.Code)
	}
	if repository.getCalls != 0 {
		t.Fatalf("invalid ID reached repository %d times", repository.getCalls)
	}

	missingResponse := httptest.NewRecorder()
	missingRequest := httptest.NewRequest(http.MethodGet, "/api/v1/users/"+uuid.NewString(), nil)
	addTestSessionCookie(missingRequest)
	router.ServeHTTP(missingResponse, missingRequest)
	if missingResponse.Code != http.StatusNotFound {
		t.Fatalf("expected missing user status %d, got %d", http.StatusNotFound, missingResponse.Code)
	}
}

func TestCreateUserCacheFailureDoesNotAffectRead(t *testing.T) {
	cache := &userCacheStub{getErr: errors.New("cache unavailable")}
	userID := uuid.New()
	repository := &userRepositoryStub{getResult: db.GetActiveUserByIDRow{
		ID:        userID,
		Email:     "ada@example.com",
		CreatedAt: time.Now().UTC(),
	}}
	router := newUserTestRouter(repository, cache)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/users/"+userID.String(), nil)
	addTestSessionCookie(request)
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("cache error should fall back to database; expected %d, got %d", http.StatusOK, response.Code)
	}
}

func TestUserReadRequiresSessionAndCompletedForcedPasswordChange(t *testing.T) {
	repository := &userRepositoryStub{getResult: db.GetActiveUserByIDRow{ID: uuid.New()}}
	router := newUserTestRouterWithPasswordChange(repository, &userCacheStub{}, true)
	path := "/api/v1/users/" + uuid.NewString()

	unauthenticated := httptest.NewRecorder()
	router.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodGet, path, nil))
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthenticated read status %d, got %d", http.StatusUnauthorized, unauthenticated.Code)
	}

	forcedChangeRequest := httptest.NewRequest(http.MethodGet, path, nil)
	addTestSessionCookie(forcedChangeRequest)
	forcedChange := httptest.NewRecorder()
	router.ServeHTTP(forcedChange, forcedChangeRequest)
	if forcedChange.Code != http.StatusForbidden {
		t.Fatalf("expected forced-password-change status %d, got %d: %s", http.StatusForbidden, forcedChange.Code, forcedChange.Body.String())
	}
	if repository.getCalls != 0 {
		t.Fatal("protected user read reached the repository before required password change")
	}
}

func TestCreateUserRequiresJSONContentType(t *testing.T) {
	repository := &userRepositoryStub{}
	router := newUserTestRouter(repository, &userCacheStub{})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(`{}`)))

	if response.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected status %d, got %d", http.StatusUnsupportedMediaType, response.Code)
	}
}
