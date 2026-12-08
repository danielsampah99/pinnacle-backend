package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type readinessStub struct {
	err error
}

func TestNewRouterPreservesConfiguredGinMode(t *testing.T) {
	originalMode := gin.Mode()
	defer gin.SetMode(originalMode)
	gin.SetMode(gin.TestMode)

	NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), readinessStub{})
	if gin.Mode() != gin.TestMode {
		t.Fatalf("NewRouter changed Gin mode to %q", gin.Mode())
	}
}

func (s readinessStub) Check(context.Context) error {
	return s.err
}

func TestHealthz(t *testing.T) {
	router := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), readinessStub{})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, response.Code)
	}
}

func TestReadyz(t *testing.T) {
	tests := []struct {
		name           string
		readinessError error
		wantStatus     int
	}{
		{name: "ready", wantStatus: http.StatusOK},
		{name: "not ready", readinessError: errors.New("dependency unavailable"), wantStatus: http.StatusServiceUnavailable},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), readinessStub{err: test.readinessError})
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/readyz", nil)

			router.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("expected status %d, got %d", test.wantStatus, response.Code)
			}
		})
	}
}

func TestAPIDocumentation(t *testing.T) {
	router := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), readinessStub{})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/docs", nil)

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, response.Code)
	}
	if response.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("unexpected content type: %q", response.Header().Get("Content-Type"))
	}
	if !strings.Contains(response.Body.String(), "@scalar/api-reference") || !strings.Contains(response.Body.String(), "/api/v1/openapi.json") {
		t.Fatalf("Scalar reference page does not point to the OpenAPI document: %s", response.Body.String())
	}
}

func TestOpenAPIDocumentation(t *testing.T) {
	router := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), readinessStub{})
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/openapi.json", nil)

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, response.Code)
	}
	var document struct {
		OpenAPI    string                     `json:"openapi"`
		Paths      map[string]json.RawMessage `json:"paths"`
		Components struct {
			SecuritySchemes map[string]struct {
				Type string `json:"type"`
				In   string `json:"in"`
				Name string `json:"name"`
			} `json:"securitySchemes"`
		} `json:"components"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatalf("decode OpenAPI document: %v", err)
	}
	if document.OpenAPI != "3.1.0" {
		t.Fatalf("expected OpenAPI 3.1.0, got %q", document.OpenAPI)
	}
	for _, path := range []string{
		"/healthz",
		"/readyz",
		"/api/v1/users",
		"/api/v1/users/{id}",
		"/api/v1/auth/login",
		"/api/v1/auth/logout",
		"/api/v1/auth/session",
		"/api/v1/auth/password",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("OpenAPI document is missing path %q", path)
		}
	}
	sessionCookie, ok := document.Components.SecuritySchemes["SessionCookie"]
	if !ok || sessionCookie.Type != "apiKey" || sessionCookie.In != "cookie" || sessionCookie.Name != sessionCookieName {
		t.Fatalf("OpenAPI document has an incorrect session cookie scheme: %+v", sessionCookie)
	}
	for _, protectedOperation := range []struct {
		path   string
		method string
	}{
		{path: "/api/v1/auth/session", method: "get"},
		{path: "/api/v1/auth/password", method: "post"},
		{path: "/api/v1/users/{id}", method: "get"},
	} {
		var path map[string]json.RawMessage
		if err := json.Unmarshal(document.Paths[protectedOperation.path], &path); err != nil {
			t.Fatalf("decode %s path: %v", protectedOperation.path, err)
		}
		var operation struct {
			Security []map[string][]string `json:"security"`
		}
		if err := json.Unmarshal(path[protectedOperation.method], &operation); err != nil {
			t.Fatalf("decode %s operation: %v", protectedOperation.path, err)
		}
		usesCookieScheme := false
		for _, requirement := range operation.Security {
			if _, ok := requirement["SessionCookie"]; ok {
				usesCookieScheme = true
				break
			}
		}
		if !usesCookieScheme {
			t.Errorf("%s %s does not require the session cookie security scheme", protectedOperation.method, protectedOperation.path)
		}
	}

	var createUserPath map[string]json.RawMessage
	if err := json.Unmarshal(document.Paths["/api/v1/users"], &createUserPath); err != nil {
		t.Fatalf("decode create-user path: %v", err)
	}
	var createUserOperation struct {
		Security []map[string][]string `json:"security"`
	}
	if err := json.Unmarshal(createUserPath["post"], &createUserOperation); err != nil {
		t.Fatalf("decode create-user operation: %v", err)
	}
	if len(createUserOperation.Security) > 0 {
		t.Fatal("create-user operation must remain unauthenticated")
	}
}
