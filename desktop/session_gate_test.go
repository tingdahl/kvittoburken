package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWrapLocalSessionGate(t *testing.T) {
	token, err := generateLaunchToken()
	if err != nil {
		t.Fatalf("generateLaunchToken failed: %v", err)
	}
	if len(token) != 64 {
		t.Fatalf("token length = %d, want 64", len(token))
	}

	const allowedOrigin = "http://127.0.0.1:18432"
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	handler := wrapLocalSessionGate(token, allowedOrigin, inner)

	// 1. Unauthenticated request returns 403, except GET /api/v1/status health probe
	recUnauth := httptest.NewRecorder()
	handler.ServeHTTP(recUnauth, httptest.NewRequest(http.MethodGet, "/", nil))
	if recUnauth.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated GET / status=%d, want 403", recUnauth.Code)
	}

	recStatus := httptest.NewRecorder()
	handler.ServeHTTP(recStatus, httptest.NewRequest(http.MethodGet, "/api/v1/status", nil))
	if recStatus.Code != http.StatusOK {
		t.Fatalf("unauthenticated GET /api/v1/status status=%d, want 200", recStatus.Code)
	}

	// 2. Wrong launch token returns 403
	recBadToken := httptest.NewRecorder()
	handler.ServeHTTP(recBadToken, httptest.NewRequest(http.MethodGet, localAuthPath+"?token=wrong", nil))
	if recBadToken.Code != http.StatusForbidden {
		t.Fatalf("wrong token GET auth status=%d, want 403", recBadToken.Code)
	}

	// 3. Valid launch token redirects to / with HttpOnly SameSite=Lax cookie
	recValidAuth := httptest.NewRecorder()
	handler.ServeHTTP(recValidAuth, httptest.NewRequest(http.MethodGet, localAuthPath+"?token="+token, nil))
	if recValidAuth.Code != http.StatusSeeOther || recValidAuth.Header().Get("Location") != "/" {
		t.Fatalf("valid token response status=%d location=%q", recValidAuth.Code, recValidAuth.Header().Get("Location"))
	}
	if recValidAuth.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control=%q, want no-store", recValidAuth.Header().Get("Cache-Control"))
	}
	cookies := recValidAuth.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != localSessionCookieName || cookies[0].Value != token || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected cookies set: %+v", cookies)
	}
	sessionCookie := cookies[0]

	// 4. Subsequent GET / with cookie succeeds
	reqAuthed := httptest.NewRequest(http.MethodGet, "/", nil)
	reqAuthed.AddCookie(sessionCookie)
	recAuthed := httptest.NewRecorder()
	handler.ServeHTTP(recAuthed, reqAuthed)
	if recAuthed.Code != http.StatusOK {
		t.Fatalf("authed GET / status=%d, want 200", recAuthed.Code)
	}

	// 5. Request with valid cookie + mismatched Origin returns 403
	reqBadOrigin := httptest.NewRequest(http.MethodPost, "/api/v1/companies", nil)
	reqBadOrigin.AddCookie(sessionCookie)
	reqBadOrigin.Header.Set("Origin", "https://evil.example")
	recBadOrigin := httptest.NewRecorder()
	handler.ServeHTTP(recBadOrigin, reqBadOrigin)
	if recBadOrigin.Code != http.StatusForbidden {
		t.Fatalf("mismatched Origin status=%d, want 403", recBadOrigin.Code)
	}

	// 6. Request with valid cookie + matching Origin succeeds
	reqGoodOrigin := httptest.NewRequest(http.MethodPost, "/api/v1/companies", nil)
	reqGoodOrigin.AddCookie(sessionCookie)
	reqGoodOrigin.Header.Set("Origin", allowedOrigin)
	recGoodOrigin := httptest.NewRecorder()
	handler.ServeHTTP(recGoodOrigin, reqGoodOrigin)
	if recGoodOrigin.Code != http.StatusOK {
		t.Fatalf("matching Origin status=%d, want 200", recGoodOrigin.Code)
	}
}

func TestListenLocalLoopback_FallsBackWhenBusy(t *testing.T) {
	// Occupy a port to verify listenLocalLoopbackWithPreferred falls back to :0
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind blocker listener: %v", err)
	}
	defer blocker.Close()

	busyAddr := blocker.Addr().String()
	ln, err := listenLocalLoopbackWithPreferred(busyAddr)
	if err != nil {
		t.Fatalf("listenLocalLoopbackWithPreferred failed: %v", err)
	}
	defer ln.Close()

	if ln.Addr().String() == busyAddr {
		t.Fatalf("expected fallback ephemeral port different from %s", busyAddr)
	}
}
