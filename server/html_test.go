package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tingdahl/goutils/httputil"
)

func TestCORSOptions(t *testing.T) {
	handler := httputil.CORSMiddleware(httputil.DefaultCORSOptions())(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 1. Allowed origin on OPTIONS should return 204 No Content
	reqAllowed := httptest.NewRequest(http.MethodOptions, "/api/v1/something", nil)
	reqAllowed.Host = "kvittoburken.se"
	reqAllowed.Header.Set("Origin", "https://kvittoburken.se")
	recAllowed := httptest.NewRecorder()
	handler.ServeHTTP(recAllowed, reqAllowed)
	if recAllowed.Code != http.StatusNoContent {
		t.Errorf("Expected 204 No Content for allowed origin OPTIONS, got %d", recAllowed.Code)
	}

	// 2. Disallowed origin on OPTIONS should return 403 Forbidden
	reqDisallowed := httptest.NewRequest(http.MethodOptions, "/api/v1/something", nil)
	reqDisallowed.Host = "kvittoburken.se"
	reqDisallowed.Header.Set("Origin", "https://evil.com")
	recDisallowed := httptest.NewRecorder()
	handler.ServeHTTP(recDisallowed, reqDisallowed)
	if recDisallowed.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for disallowed origin OPTIONS, got %d", recDisallowed.Code)
	}
}

func TestHandleStatus(t *testing.T) {
	srv := &webServer{}

	// 1. Loopback request to /api/v1/status should succeed (200 OK)
	reqLoopback := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	reqLoopback.RemoteAddr = "127.0.0.1:12345"
	recLoopback := httptest.NewRecorder()
	srv.handleStatus(recLoopback, reqLoopback)
	if recLoopback.Code != http.StatusOK {
		t.Errorf("Expected 200 OK for loopback /api/v1/status, got %d", recLoopback.Code)
	}

	// 2. External untrusted request to /api/v1/status should be rejected (403 Forbidden)
	reqExternal := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	reqExternal.RemoteAddr = "203.0.113.50:54321"
	recExternal := httptest.NewRecorder()
	srv.handleStatus(recExternal, reqExternal)
	if recExternal.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for external /api/v1/status, got %d", recExternal.Code)
	}
}
