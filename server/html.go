package main

import (
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strings"

	"bokforing/api"
	"bokforing/observability"
	"bokforing/users"

	"github.com/coreos/go-oidc/v3/oidc"
)

func init() {
	_ = mime.AddExtensionType(".js", "application/javascript")
	_ = mime.AddExtensionType(".mjs", "application/javascript")
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	_ = mime.AddExtensionType(".json", "application/json")
	_ = mime.AddExtensionType(".css", "text/css")
}

type webServer struct {
	oidcIssuer       string
	oidcClientID     string
	oidcClientSecret string
	publicDir        string
}

// setupRoutes initializes all HTTP handlers and static file serving for the application
func setupRoutes(auditLogger *slog.Logger, oidcProvider *oidc.Provider, oidcIssuer, oidcClientID, oidcClientSecret string) {
	// Wrap specific authenticated routes under OIDC validation
	jwtAuth := users.AuthMiddleware(auditLogger, oidcProvider, oidcClientID)

	// Determine public directory once
	publicDir := "./client/public"
	if _, err := os.Stat("/app/client/public"); err == nil {
		publicDir = "/app/client/public"
	}

	srv := &webServer{
		oidcIssuer:       oidcIssuer,
		oidcClientID:     oidcClientID,
		oidcClientSecret: oidcClientSecret,
		publicDir:        publicDir,
	}

	// Wrap all routes with TraceMiddleware for correlation
	mainMux := http.NewServeMux()
	api.HandleCompanyRoutes(mainMux, jwtAuth, auditLogger)
	api.HandleAccountingRoutes(mainMux, jwtAuth)
	api.HandleBankingRoutes(mainMux, jwtAuth)
	api.HandleFilesRoutes(mainMux, jwtAuth)
	api.HandleUserRoutes(mainMux, jwtAuth)
	api.HandleCronRoutes(mainMux)

	// Register system and UI routes
	mainMux.HandleFunc("/api/v1/config", srv.handleConfig)
	mainMux.HandleFunc("/api/v1/status", srv.handleStatus)
	mainMux.HandleFunc("/", srv.handleSPA)

	// Final chain: CORS -> Trace -> Routing
	finalHandler := observability.TraceMiddleware(mainMux)
	finalHandler = corsMiddleware(finalHandler)

	http.Handle("/", finalHandler)
}

func (s *webServer) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"authority": "%s", "client_id": "%s", "client_secret": "%s"}`,
		s.oidcIssuer, s.oidcClientID, s.oidcClientSecret)
}

func (s *webServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"status": "ok"}`)
}

func getSessionAndTraceFromRequest(r *http.Request) (string, string) {
	sessionID := observability.GetSessionID(r.Context())
	traceID := observability.GetTraceID(r.Context())
	return sessionID, traceID
}

func (s *webServer) handleSPA(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	fs := http.FileServer(http.Dir(s.publicDir))

	// Handle dedicated file viewer routes (/viewfile, /viewfile/{companyId}/{fileId})
	if path == "/viewfile" || strings.HasPrefix(path, "/viewfile/") {
		http.ServeFile(w, r, s.publicDir+"/viewfile.html")
		return
	}

	// Try serving a matching .html file for clean/extensionless URLs
	if path != "/" && !strings.Contains(path, ".") && !strings.HasPrefix(path, "/api/") {
		htmlPath := s.publicDir + path + ".html"
		if _, err := os.Stat(htmlPath); err == nil {
			http.ServeFile(w, r, htmlPath)
			return
		}
		// Fallback: serve index.html for unmatched SPA routes
		http.ServeFile(w, r, s.publicDir+"/index.html")
		return
	}

	// Block TypeScript source files from being served
	if strings.HasSuffix(path, ".ts") {
		http.NotFound(w, r)
		return
	}

	// Default: serve static files (JS, CSS, images, etc.)
	fs.ServeHTTP(w, r)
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
