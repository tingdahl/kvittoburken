package api

import (
	"bokforing/common"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleCron_Authentication(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	mux := http.NewServeMux()
	HandleCronRoutes(mux)

	secret := "test-secret-key-12345"
	SetCronSecretForTest(secret)
	defer SetCronSecretForTest("")

	// 1. Unauthenticated request without token should fail (401)
	reqNoAuth := httptest.NewRequest("GET", "/api/cron", nil)
	wNoAuth := httptest.NewRecorder()
	mux.ServeHTTP(wNoAuth, reqNoAuth)
	if wNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized without secret, got %d", wNoAuth.Code)
	}

	// 2. Request with invalid token should fail (401)
	reqBadAuth := httptest.NewRequest("GET", "/api/cron", nil)
	reqBadAuth.Header.Set(common.AuthorizationHeader, "Bearer wrong-secret")
	wBadAuth := httptest.NewRecorder()
	mux.ServeHTTP(wBadAuth, reqBadAuth)
	if wBadAuth.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized with wrong secret, got %d", wBadAuth.Code)
	}

	// 3. Request with valid Bearer token should succeed (200)
	reqBearer := httptest.NewRequest("GET", "/api/cron", nil)
	reqBearer.Header.Set("Authorization", common.BearerPrefix+secret)
	wBearer := httptest.NewRecorder()
	mux.ServeHTTP(wBearer, reqBearer)
	if wBearer.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK with Bearer token, got %d: %s", wBearer.Code, wBearer.Body.String())
	}

	// 4. Request with valid X-Cron-Key header should succeed (200)
	reqHeader := httptest.NewRequest("GET", "/api/cron", nil)
	reqHeader.Header.Set("X-Cron-Key", secret)
	wHeader := httptest.NewRecorder()
	mux.ServeHTTP(wHeader, reqHeader)
	if wHeader.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK with X-Cron-Key header, got %d: %s", wHeader.Code, wHeader.Body.String())
	}

	// 5. Request with ?key= query parameter should fail (401) as query params are no longer accepted for secrets
	reqQuery := httptest.NewRequest("GET", "/api/cron?key="+secret, nil)
	wQuery := httptest.NewRecorder()
	mux.ServeHTTP(wQuery, reqQuery)
	if wQuery.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized with ?key= query parameter, got %d: %s", wQuery.Code, wQuery.Body.String())
	}

	// 6. When secret is completely unset on server, request should fail-closed (401)
	SetCronSecretForTest("")
	reqNoSecretConfigured := httptest.NewRequest("GET", "/api/cron", nil)
	reqNoSecretConfigured.Header.Set("Authorization", common.BearerPrefix+secret)
	wNoSecret := httptest.NewRecorder()
	mux.ServeHTTP(wNoSecret, reqNoSecretConfigured)
	if wNoSecret.Code != http.StatusUnauthorized {
		t.Fatalf("Expected 401 Unauthorized when server has no secret configured, got %d", wNoSecret.Code)
	}
}
