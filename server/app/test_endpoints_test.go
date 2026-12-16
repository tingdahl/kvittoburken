//go:build testendpoints

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"bokforing/common"
)

func TestMockIDPTestEndpoints(t *testing.T) {
	t.Setenv("ENABLE_TEST_ENDPOINTS", "false")
	if isTestEndpointsEnabled() {
		t.Fatal("expected test endpoints disabled when ENABLE_TEST_ENDPOINTS=false")
	}
	if reg := initTestOIDCRegistry(context.Background(), nil); reg != nil {
		t.Fatal("expected nil registry when test endpoints disabled")
	}

	disabledMux := http.NewServeMux()
	registerTestEndpoints(disabledMux)
	recDisabled := httptest.NewRecorder()
	disabledMux.ServeHTTP(recDisabled, httptest.NewRequest(http.MethodGet, "/api/test/mock-idp/google/.well-known/openid-configuration", nil))
	if recDisabled.Code != http.StatusNotFound {
		t.Fatalf("disabled status=%d, want 404", recDisabled.Code)
	}

	t.Setenv("ENABLE_TEST_ENDPOINTS", "true")
	t.Setenv("APP_URL", "http://127.0.0.1:8080")
	t.Setenv("API_URL", "http://127.0.0.1:8080")
	t.Setenv("CRON_SECRET", "test-cron-secret")
	t.Setenv("SESSION_JWT_SECRET", "test-session-secret-0123456789abcdef")
	if err := common.Init(); err != nil {
		t.Fatalf("common.Init failed: %v", err)
	}

	mux := http.NewServeMux()
	registerTestEndpoints(mux)

	reg := initTestOIDCRegistry(context.Background(), nil)
	if reg == nil || len(reg.Providers) == 0 {
		t.Fatal("expected mock OIDC registry with providers")
	}
	foundGoogle := false
	for _, p := range reg.Providers {
		if p.Config.ID == "google" {
			foundGoogle = true
			break
		}
	}
	if !foundGoogle {
		t.Fatalf("expected google provider in mock registry, got %+v", reg.Providers)
	}

	// Wrong secret is rejected
	recBad := httptest.NewRecorder()
	mux.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "/api/test/mock-idp/google/start?email=a@example.com&secret=wrong", nil))
	if recBad.Code != http.StatusForbidden {
		t.Fatalf("wrong secret status=%d, want 403", recBad.Code)
	}

	// Discovery endpoint returns 200 OK
	recDisc := httptest.NewRecorder()
	mux.ServeHTTP(recDisc, httptest.NewRequest(http.MethodGet, "/api/test/mock-idp/google/.well-known/openid-configuration", nil))
	if recDisc.Code != http.StatusOK {
		t.Fatalf("discovery status=%d, want 200", recDisc.Code)
	}

	// Valid secret starts OIDC login redirect
	recStart := httptest.NewRecorder()
	mux.ServeHTTP(recStart, httptest.NewRequest(http.MethodGet, "/api/test/mock-idp/google/start?email=a@example.com&secret=test-cron-secret", nil))
	if recStart.Code != http.StatusFound {
		t.Fatalf("valid start status=%d, want 302", recStart.Code)
	}
}
