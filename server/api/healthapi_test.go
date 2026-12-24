package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"bokforing/common"

	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/version"
)

func TestHandleHealth_APIKeyAuthentication(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	mux := http.NewServeMux()
	HandleHealthRoutes(mux)

	apiKey := "test-healthcheck-api-key-999"
	t.Setenv(common.EnvHealthCheckAPIKey, apiKey)

	// 1. Unauthenticated request without auth header should return 401
	reqNoAuth := httptest.NewRequest("GET", "/api/v1/health", nil)
	wNoAuth := httptest.NewRecorder()
	mux.ServeHTTP(wNoAuth, reqNoAuth)
	if wNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized without auth header, got %d", wNoAuth.Code)
	}

	// 2. Request with invalid X-API-Key should return 401
	reqBadXKey := httptest.NewRequest("GET", "/api/v1/health", nil)
	reqBadXKey.Header.Set("X-API-Key", "wrong-api-key")
	wBadXKey := httptest.NewRecorder()
	mux.ServeHTTP(wBadXKey, reqBadXKey)
	if wBadXKey.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized with bad X-API-Key, got %d", wBadXKey.Code)
	}

	// 3. Request with valid X-API-Key should return 200
	reqValidXKey := httptest.NewRequest("GET", "/api/v1/health", nil)
	reqValidXKey.Header.Set("X-API-Key", apiKey)
	wValidXKey := httptest.NewRecorder()
	mux.ServeHTTP(wValidXKey, reqValidXKey)
	if wValidXKey.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK with valid X-API-Key, got %d", wValidXKey.Code)
	}

	// 4. Request with other auth headers like Authorization: Bearer should return 401
	reqBearer := httptest.NewRequest("GET", "/api/v1/health", nil)
	reqBearer.Header.Set(common.AuthorizationHeader, common.BearerPrefix+apiKey)
	wBearer := httptest.NewRecorder()
	mux.ServeHTTP(wBearer, reqBearer)
	if wBearer.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized with Bearer auth header (only X-API-Key supported), got %d", wBearer.Code)
	}

	// 5. When API key is not configured on server, request should fail-closed (401)
	t.Setenv(common.EnvHealthCheckAPIKey, "")
	reqNoServerKey := httptest.NewRequest("GET", "/api/v1/health", nil)
	reqNoServerKey.Header.Set("X-API-Key", apiKey)
	wNoServerKey := httptest.NewRecorder()
	mux.ServeHTTP(wNoServerKey, reqNoServerKey)
	if wNoServerKey.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized when key not configured on server, got %d", wNoServerKey.Code)
	}
}

func TestHandleHealth_Success(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	mux := http.NewServeMux()
	HandleHealthRoutes(mux)

	apiKey := "secret-monitor-key"
	t.Setenv(common.EnvHealthCheckAPIKey, apiKey)

	req := httptest.NewRequest("GET", "/api/v1/health", nil)
	req.Header.Set("X-API-Key", apiKey)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK with valid API key, got %d: %s", w.Code, w.Body.String())
	}

	if ct := w.Header().Get("Content-Type"); ct != common.ContentTypeApplicationJson {
		t.Errorf("Expected application/json Content-Type, got %q", ct)
	}

	var resp HealthResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to decode response JSON: %v", err)
	}

	if resp.Status != common.HealthStatusOK {
		t.Errorf("Expected status %q, got %q", common.HealthStatusOK, resp.Status)
	}
	if resp.Status != "ok" {
		t.Errorf("Expected lowercase status %q to match /api/v1/status, got %q", "ok", resp.Status)
	}

	if resp.Version != version.GetGitCommit() {
		t.Errorf("Expected version %q, got %q", version.GetGitCommit(), resp.Version)
	}

	if resp.Error != "" {
		t.Errorf("Expected empty error in healthy response, got %q", resp.Error)
	}
}

func TestHandleHealth_UnhealthyStorage(t *testing.T) {
	mux := http.NewServeMux()
	HandleHealthRoutes(mux)

	apiKey := "secret-monitor-key"
	t.Setenv(common.EnvHealthCheckAPIKey, apiKey)

	// Reset storage constructor to simulate uninitialized storage
	storage.SetStorageConstructor(nil)

	req := httptest.NewRequest("GET", "/api/v1/health", nil)
	req.Header.Set("X-API-Key", apiKey)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("Expected 503 Service Unavailable when storage uninitialized, got %d: %s", w.Code, w.Body.String())
	}

	var resp HealthResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to decode response JSON: %v", err)
	}

	if resp.Status != common.HealthStatusNOK {
		t.Errorf("Expected status %q, got %q", common.HealthStatusNOK, resp.Status)
	}

	if resp.Error == "" {
		t.Error("Expected error details in NOK response, got empty")
	}
}

func TestHandleHealth_EnvironmentKey(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	mux := http.NewServeMux()
	HandleHealthRoutes(mux)

	envKey := "env-stored-health-key-456"
	t.Setenv(common.EnvHealthCheckAPIKey, envKey)

	req := httptest.NewRequest("GET", "/api/v1/health", nil)
	req.Header.Set("X-API-Key", envKey)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK with key loaded from environment / Config, got %d: %s", w.Code, w.Body.String())
	}
}
