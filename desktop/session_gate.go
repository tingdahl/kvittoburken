package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
)

const (
	localSessionCookieName = "kvittoburken_local_session"
	localAuthPath          = "/_local/auth"
)

func generateLaunchToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func tokensEqual(a, b string) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func wrapLocalSessionGate(token string, allowedOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == localAuthPath && r.Method == http.MethodGet {
			queryToken := r.URL.Query().Get("token")
			if !tokensEqual(queryToken, token) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     localSessionCookieName,
				Value:    token,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
			})
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}

		if origin := r.Header.Get("Origin"); origin != "" && origin != allowedOrigin {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		// Allow unauthenticated loopback health probes without a browser session cookie
		if r.URL.Path == "/api/v1/status" && r.Method == http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}

		cookie, err := r.Cookie(localSessionCookieName)
		if err != nil || !tokensEqual(cookie.Value, token) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}
