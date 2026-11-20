//go:build !exclude_static && !no_static

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tingdahl/goutils/storage"
)

func TestServeStaticAsset_ZstdAndHeaders(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "static_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	srv := &webServer{
		publicDir: tempDir,
	}

	jsContent := []byte("console.log('test asset');")
	jsHashedName := "index-0a62fc415beadb352c3c4b1a.js"
	jsPath := filepath.Join(tempDir, jsHashedName)
	if err := os.WriteFile(jsPath, jsContent, 0644); err != nil {
		t.Fatalf("Failed to write js file: %v", err)
	}

	compressedBytes, err := storage.CompressZstd(jsContent)
	if err != nil {
		t.Fatalf("Failed to compress: %v", err)
	}
	if err := os.WriteFile(jsPath+".zst", compressedBytes, 0644); err != nil {
		t.Fatalf("Failed to write .zst file: %v", err)
	}

	svgContent := []byte("<svg><circle r='10'/></svg>")
	svgName := "icon.svg"
	svgPath := filepath.Join(tempDir, svgName)
	if err := os.WriteFile(svgPath, svgContent, 0644); err != nil {
		t.Fatalf("Failed to write svg file: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/"+jsHashedName, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, zstd")
	rec := httptest.NewRecorder()
	srv.handleSPA(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "zstd" {
		t.Errorf("Expected Content-Encoding: zstd, got %s", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("Expected immutable Cache-Control for hashed asset, got %s", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("Content-Type") != "application/javascript" {
		t.Errorf("Expected application/javascript, got %s", rec.Header().Get("Content-Type"))
	}

	req = httptest.NewRequest(http.MethodGet, "/"+svgName, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec = httptest.NewRecorder()
	srv.handleSPA(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK for SVG, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("Expected empty Content-Encoding for uncompressed SVG, got %s", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=3600" {
		t.Errorf("Expected 1hr Cache-Control for standard asset, got %s", rec.Header().Get("Cache-Control"))
	}

	os.Remove(jsPath)
	os.Remove(svgPath)

	req = httptest.NewRequest(http.MethodGet, "/"+jsHashedName, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, zstd")
	rec = httptest.NewRecorder()
	srv.handleSPA(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200 OK for .zst only, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "zstd" {
		t.Errorf("Expected Content-Encoding: zstd, got %s", rec.Header().Get("Content-Encoding"))
	}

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

	htmlContent := []byte(`<html><head><script type="importmap">{"imports":{}}</script></head><body></body></html>`)
	htmlCompressed, err := storage.CompressZstd(htmlContent)
	if err != nil {
		t.Fatalf("Failed to compress html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "index.html.zst"), htmlCompressed, 0644); err != nil {
		t.Fatalf("Failed to write index.html.zst: %v", err)
	}
	initCSP(tempDir)
	if cspHeaderValue == "" {
		t.Errorf("Expected non-empty CSP header value from initCSP with .html.zst")
	}
	if !strings.Contains(cspHeaderValue, "'wasm-unsafe-eval'") {
		t.Errorf("Expected CSP header to allow WebAssembly via 'wasm-unsafe-eval', got: %s", cspHeaderValue)
	}
}
