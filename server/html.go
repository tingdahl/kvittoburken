package main

import (
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bokforing/api"
	"bokforing/observability"
	"bokforing/users"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/time/rate"
)

func init() {
	_ = mime.AddExtensionType(".js", "application/javascript")
	_ = mime.AddExtensionType(".mjs", "application/javascript")
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	_ = mime.AddExtensionType(".json", "application/json")
	_ = mime.AddExtensionType(".css", "text/css")
}

type webServer struct {
	oidcProvider     *oidc.Provider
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
	cleanPublicDir := filepath.Clean(publicDir)

	srv := &webServer{
		oidcProvider:     oidcProvider,
		oidcIssuer:       oidcIssuer,
		oidcClientID:     oidcClientID,
		oidcClientSecret: oidcClientSecret,
		publicDir:        cleanPublicDir,
	}

	// Initialize API routing
	mainMux := http.NewServeMux()
	api.HandleCompanyRoutes(mainMux, jwtAuth, auditLogger)
	api.HandleAccountingRoutes(mainMux, jwtAuth)
	api.HandleBankingRoutes(mainMux, jwtAuth)
	api.HandleFilesRoutes(mainMux, jwtAuth)
	api.HandleUserRoutes(mainMux, jwtAuth)
	api.HandleCronRoutes(mainMux)

	// Register system and UI routes
	mainMux.HandleFunc("/api/v1/config", srv.handleConfig)
	mainMux.HandleFunc("/api/v1/auth/token", srv.handleAuthToken)
	mainMux.HandleFunc("/api/v1/status", srv.handleStatus)
	mainMux.HandleFunc("/", srv.handleSPA)

	// In-memory rate limiter: 30 requests/sec with burst of 60 per IP
	rateLimiter := observability.NewIPRateLimiter(rate.Limit(30), 60)

	// Final pipeline: RateLimit -> CORS -> SecurityHeaders -> Trace -> Routing
	var finalHandler http.Handler = mainMux
	finalHandler = observability.TraceMiddleware(finalHandler)
	finalHandler = securityHeadersMiddleware(finalHandler)
	finalHandler = corsMiddleware(finalHandler)
	finalHandler = rateLimiter.Middleware(finalHandler)

	http.Handle("/", finalHandler)
}

func (s *webServer) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"authority": "%s", "client_id": "%s"}`, s.oidcIssuer, s.oidcClientID)
}

func (s *webServer) handleAuthToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Failed to parse form", http.StatusBadRequest)
		return
	}

	code := r.FormValue("code")
	codeVerifier := r.FormValue("code_verifier")
	redirectURI := r.FormValue("redirect_uri")
	grantType := r.FormValue("grant_type")
	clientID := r.FormValue("client_id")
	if clientID == "" {
		clientID = s.oidcClientID
	}

	if code == "" {
		http.Error(w, "Missing code", http.StatusBadRequest)
		return
	}
	if grantType == "" {
		grantType = "authorization_code"
	}

	tokenURL := ""
	if s.oidcProvider != nil {
		tokenURL = s.oidcProvider.Endpoint().TokenURL
	}
	if tokenURL == "" {
		tokenURL = "https://oauth2.googleapis.com/token"
	}

	form := url.Values{}
	form.Set("grant_type", grantType)
	form.Set("code", code)
	form.Set("client_id", clientID)
	if s.oidcClientSecret != "" {
		form.Set("client_secret", s.oidcClientSecret)
	}
	if codeVerifier != "" {
		form.Set("code_verifier", codeVerifier)
	}
	if redirectURI != "" {
		form.Set("redirect_uri", redirectURI)
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		http.Error(w, "Failed to create upstream request", http.StatusInternalServerError)
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		slog.Error("Failed to proxy token request to OIDC provider", "error", err)
		http.Error(w, "Failed to connect to identity provider", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		http.Error(w, "Failed to read response from identity provider", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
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
	cleanPath := filepath.Clean(path)
	fullPath := filepath.Join(s.publicDir, cleanPath)

	// Ensure path stays within public directory
	if !strings.HasPrefix(fullPath, s.publicDir) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	// Block sensitive or backend file extensions from being served
	lower := strings.ToLower(cleanPath)
	blockedExts := []string{".ts", ".go", ".env", ".pb", ".git", ".bak", ".mod", ".sum", ".yaml", ".yml"}
	for _, ext := range blockedExts {
		if strings.HasSuffix(lower, ext) {
			http.NotFound(w, r)
			return
		}
	}

	// Handle dedicated file viewer routes (/viewfile, /viewfile/{companyId}/{fileId})
	if path == "/viewfile" || strings.HasPrefix(path, "/viewfile/") {
		http.ServeFile(w, r, filepath.Join(s.publicDir, "viewfile.html"))
		return
	}

	// Try serving a matching .html file for clean/extensionless URLs
	if path != "/" && !strings.Contains(path, ".") && !strings.HasPrefix(path, "/api/") {
		htmlPath := filepath.Join(s.publicDir, cleanPath+".html")
		if strings.HasPrefix(htmlPath, s.publicDir) {
			if fi, err := os.Stat(htmlPath); err == nil && !fi.IsDir() {
				http.ServeFile(w, r, htmlPath)
				return
			}
		}
		// Fallback: serve index.html for unmatched SPA routes
		http.ServeFile(w, r, filepath.Join(s.publicDir, "index.html"))
		return
	}

	// Default: serve static files (JS, CSS, images, etc.)
	fs := http.FileServer(http.Dir(s.publicDir))
	fs.ServeHTTP(w, r)
}

// isAllowedOrigin checks if the incoming request origin is allowed
func isAllowedOrigin(origin string, reqHost string) bool {
	if origin == "" {
		return false
	}
	if allowedEnv := os.Getenv("ALLOWED_ORIGIN"); allowedEnv != "" {
		for _, o := range strings.Split(allowedEnv, ",") {
			if strings.TrimSpace(o) == origin {
				return true
			}
		}
	}

	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}

	// Allow same host origin by default
	return strings.EqualFold(parsed.Host, reqHost)
}

// corsMiddleware intercepts requests and handles CORS headers tightly.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && isAllowedOrigin(origin, r.Host) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Session-ID, Trace-ID, X-Cron-Key")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// securityHeadersMiddleware injects modern defensive HTTP response headers.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-inline' 'unsafe-eval' 'wasm-unsafe-eval' https://cdn.jsdelivr.net; style-src 'self' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data: blob: https:; connect-src 'self' https:; frame-src 'self' blob:; worker-src 'self' blob:; object-src 'self' blob:; frame-ancestors 'self';")

		next.ServeHTTP(w, r)
	})
}
