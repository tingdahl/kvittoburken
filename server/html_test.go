package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bokforing/storage"
	"bokforing/users"
)

func TestServeStaticAsset_BrotliAndHeaders(t *testing.T) {
	// Create temporary public directory
	tempDir, err := os.MkdirTemp("", "static_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	srv := &webServer{
		publicDir: tempDir,
	}

	// Create test JS file and its .br compressed version
	jsContent := []byte("console.log('test asset');")
	jsHashedName := "index-0a62fc415beadb352c3c4b1a.js"
	jsPath := filepath.Join(tempDir, jsHashedName)
	if err := os.WriteFile(jsPath, jsContent, 0644); err != nil {
		t.Fatalf("Failed to write js file: %v", err)
	}

	compressedBytes, err := storage.CompressBrotli(jsContent)
	if err != nil {
		t.Fatalf("Failed to compress: %v", err)
	}
	if err := os.WriteFile(jsPath+".br", compressedBytes, 0644); err != nil {
		t.Fatalf("Failed to write .br file: %v", err)
	}

	// Create test SVG image
	svgContent := []byte("<svg><circle r='10'/></svg>")
	svgName := "icon.svg"
	svgPath := filepath.Join(tempDir, svgName)
	if err := os.WriteFile(svgPath, svgContent, 0644); err != nil {
		t.Fatalf("Failed to write svg file: %v", err)
	}
	svgCompressed, err := storage.CompressBrotli(svgContent)
	if err != nil {
		t.Fatalf("Failed to compress svg: %v", err)
	}
	if err := os.WriteFile(svgPath+".br", svgCompressed, 0644); err != nil {
		t.Fatalf("Failed to write svg.br file: %v", err)
	}

	// 1. Client supporting Brotli requests hashed JS asset
	req := httptest.NewRequest(http.MethodGet, "/"+jsHashedName, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br, zstd")
	rec := httptest.NewRecorder()

	srv.handleSPA(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "br" {
		t.Errorf("Expected Content-Encoding: br, got %s", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("Expected Vary: Accept-Encoding, got %s", rec.Header().Get("Vary"))
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("Expected immutable Cache-Control, got %s", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("Content-Type") != "application/javascript" {
		t.Errorf("Expected Content-Type: application/javascript, got %s", rec.Header().Get("Content-Type"))
	}

	// 2. Client supporting Brotli requests SVG image asset
	req = httptest.NewRequest(http.MethodGet, "/"+svgName, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec = httptest.NewRecorder()

	srv.handleSPA(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "br" {
		t.Errorf("Expected Content-Encoding: br, got %s", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("Expected Content-Type: image/svg+xml, got %s", rec.Header().Get("Content-Type"))
	}

	// 3. Remove uncompressed files completely (production mode: only .br files exist)
	os.Remove(jsPath)
	os.Remove(svgPath)

	// 3a. Client supporting Brotli gets the .br directly
	req = httptest.NewRequest(http.MethodGet, "/"+jsHashedName, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec = httptest.NewRecorder()
	srv.handleSPA(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK for .br only, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "br" {
		t.Errorf("Expected Content-Encoding: br, got %s", rec.Header().Get("Content-Encoding"))
	}

	// 3b. Client without Brotli support requests asset when only .br exists (on-the-fly decompression)
	req = httptest.NewRequest(http.MethodGet, "/"+jsHashedName, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec = httptest.NewRecorder()
	srv.handleSPA(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK with on-the-fly decompression, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("Expected empty Content-Encoding, got %s", rec.Header().Get("Content-Encoding"))
	}
	if rec.Body.String() != string(jsContent) {
		t.Errorf("Expected decompressed body %q, got %q", string(jsContent), rec.Body.String())
	}

	// 4. Test initCSP with compressed .html.br file
	htmlContent := []byte(`<html><head><script type="importmap">{"imports":{}}</script></head><body></body></html>`)
	htmlCompressed, err := storage.CompressBrotli(htmlContent)
	if err != nil {
		t.Fatalf("Failed to compress html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "index.html.br"), htmlCompressed, 0644); err != nil {
		t.Fatalf("Failed to write index.html.br: %v", err)
	}
	initCSP(tempDir)
	if cspHeaderValue == "" {
		t.Errorf("Expected non-empty CSP header value from initCSP with .html.br")
	}
}

func TestHandleConfig_AuthProviders(t *testing.T) {
	registry := &users.OIDCRegistry{
		Providers: []users.RegisteredProvider{
			{
				Config: users.AuthProviderConfig{
					ID:           "microsoft",
					Name:         "Microsoft Entra ID",
					Icon:         "microsoft",
					Issuer:       "https://login.microsoftonline.com/common/v2.0",
					ClientID:     "ms-client-123",
					RedirectPath: "/auth/callback/microsoft",
				},
			},
			{
				Config: users.AuthProviderConfig{
					ID:           "google",
					Name:         "Google",
					Icon:         "google",
					Issuer:       "https://accounts.google.com",
					ClientID:     "google-client-456",
					RedirectPath: "/auth/callback/google",
				},
			},
		},
	}

	srv := &webServer{
		oidcRegistry: registry,
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/config", nil)
	rec := httptest.NewRecorder()
	srv.handleConfig(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK, got %d", rec.Code)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "auth_providers") {
		t.Errorf("Expected body to contain auth_providers, got %s", body)
	}
	if !strings.Contains(body, "ms-client-123") || !strings.Contains(body, "google-client-456") {
		t.Errorf("Expected client IDs in config response, got %s", body)
	}
}

func TestCORSOptions(t *testing.T) {
	handler := corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
