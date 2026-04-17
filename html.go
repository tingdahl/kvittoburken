package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"bokforing/companies"
	"bokforing/transactions"
	"bokforing/users"

	"github.com/coreos/go-oidc/v3/oidc"
)

// setupRoutes initializes all HTTP handlers and static file serving for the application
func setupRoutes(oidcProvider *oidc.Provider, oidcIssuer, oidcClientID, oidcClientSecret string) {
	// Provide Frontend Configuration safely
	http.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Outputting the OIDC web configuration
		fmt.Fprintf(w, `{"authority": "%s", "client_id": "%s", "client_secret": "%s"}`,
			oidcIssuer,
			oidcClientID,
			oidcClientSecret,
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

	// Wrap the file server to serve {path}.html for extensionless paths
	// (e.g. /companies → companies.html, /user → index.html fallback).
	// This avoids needing to register each SPA page individually.
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Try serving a matching .html file for clean/extensionless URLs
		if path != "/" && !strings.Contains(path, ".") && !strings.HasPrefix(path, "/api/") {
			htmlPath := publicDir + path + ".html"
			if _, err := os.Stat(htmlPath); err == nil {
				http.ServeFile(w, r, htmlPath)
				return
			}
			// Fallback: serve index.html for unmatched SPA routes
			http.ServeFile(w, r, publicDir+"/index.html")
			return
		}

		// Block TypeScript source files from being served
		if strings.HasSuffix(path, ".ts") {
			http.NotFound(w, r)
			return
		}

		// Default: serve static files (JS, CSS, images, etc.)
		fs.ServeHTTP(w, r)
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
