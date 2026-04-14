package main

import (
	"fmt"
	"net/http"
	"os"

	"bokforing/companies"
	"bokforing/transactions"
	"bokforing/users"
	"github.com/coreos/go-oidc/v3/oidc"
)

// setupRoutes initializes all HTTP handlers and static file serving for the application
func setupRoutes(oidcProvider *oidc.Provider, oidcClientID string) {
	// Provide Frontend Configuration safely
	http.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Outputting the OIDC web configuration
		fmt.Fprintf(w, `{"authority": "%s", "client_id": "%s"}`,
			os.Getenv("OIDC_ISSUER_URL"),
			os.Getenv("OIDC_CLIENT_ID"),
		)
	})

	http.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"status": "ok"}`)
	})

	// Wrap specific authenticated routes under OIDC validation
	jwtAuth := users.AuthMiddleware(oidcProvider, oidcClientID)
	companies.HandleRoutes(http.DefaultServeMux, jwtAuth)
	transactions.HandleRoutes(http.DefaultServeMux, jwtAuth)
	users.HandleRoutes(http.DefaultServeMux, jwtAuth)

	// Serve the statically compiled frontend HTML/JS/CSS UI
	// Attempt to use absolute path for Rockcraft/Docker containers, fallback to local path otherwise
	publicDir := "./client/public"
	if _, err := os.Stat("/app/client/public"); err == nil {
		publicDir = "/app/client/public"
	}
	
	fs := http.FileServer(http.Dir(publicDir))
	http.Handle("/", fs)

	// Single Page Application explicit path bypasses
	http.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, publicDir+"/index.html")
	})
}

// corsMiddleware intercepts requests and handles pre-flight OPTIONS requests 
// as well as injecting the appropriate CORS headers for all incoming requests.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}
