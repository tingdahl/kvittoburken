package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"bokforing/api"
	"bokforing/common"
	"bokforing/storage"
	"bokforing/telemetry"
	"bokforing/users"

	"golang.org/x/time/rate"
)

func init() {
	_ = mime.AddExtensionType(".js", common.ContentTypeApplicationJavascript)
	_ = mime.AddExtensionType(".mjs", common.ContentTypeApplicationJavascript)
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	_ = mime.AddExtensionType(".json", common.ContentTypeApplicationJson)
	_ = mime.AddExtensionType(".css", "text/css")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
}

type webServer struct {
	oidcRegistry *users.OIDCRegistry
	publicDir    string
}

// setupRoutes initializes all HTTP handlers and static file serving for the application
func setupRoutes(auditLogger *slog.Logger, oidcRegistry *users.OIDCRegistry) {
	// Wrap specific authenticated routes under OIDC validation
	jwtAuth := users.AuthMiddleware(auditLogger, oidcRegistry)

	// Determine public directory once
	publicDir := "./client/public"
	if _, err := os.Stat("/app/client/public"); err == nil {
		publicDir = "/app/client/public"
	}
	cleanPublicDir := filepath.Clean(publicDir)
	initCSP(cleanPublicDir)

	srv := &webServer{
		oidcRegistry: oidcRegistry,
		publicDir:    cleanPublicDir,
	}

	// Initialize API routing
	mainMux := http.NewServeMux()
	api.HandleCompanyRoutes(mainMux, jwtAuth, auditLogger)
	api.HandleAccountingRoutes(mainMux, jwtAuth)
	api.HandleBankingRoutes(mainMux, jwtAuth)
	api.HandleFilesRoutes(mainMux, jwtAuth)
	api.HandleUserRoutes(mainMux, jwtAuth)
	api.HandleSiteAdminRoutes(mainMux, jwtAuth)
	api.HandleCronRoutes(mainMux)
	api.HandleHealthRoutes(mainMux)

	// Register system and UI routes
	mainMux.HandleFunc("GET /api/v1/config", srv.handleConfig)
	mainMux.HandleFunc("POST /api/v1/auth/token", srv.handleAuthToken)
	mainMux.HandleFunc("GET /api/v1/status", srv.handleStatus)
	mainMux.HandleFunc("/", srv.handleSPA)

	// In-memory rate limiter: 30 requests/sec with burst of 60 per IP
	rateLimiter := telemetry.NewIPRateLimiter(rate.Limit(30), 60)

	// Cache-Control middleware for API endpoints: prevent sensitive financial data caching
	apiCacheControl := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, private")
				w.Header().Set("Pragma", "no-cache")
			}
			next.ServeHTTP(w, r)
		})
	}

	// Final pipeline: RateLimit -> CORS -> SecurityHeaders -> ApiCacheControl -> Trace -> Routing
	var finalHandler http.Handler = mainMux
	finalHandler = telemetry.TraceMiddleware(finalHandler)
	finalHandler = apiCacheControl(finalHandler)
	finalHandler = securityHeadersMiddleware(finalHandler)
	finalHandler = corsMiddleware(finalHandler)
	finalHandler = rateLimiter.Middleware(finalHandler)

	http.Handle("/", finalHandler)
}

type AuthProviderPublic struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Icon         string `json:"icon,omitempty"`
	Authority    string `json:"authority"`
	ClientID     string `json:"client_id"`
	RedirectPath string `json:"redirect_path,omitempty"`
}

type ConfigResponse struct {
	AuthProviders []AuthProviderPublic `json:"auth_providers"`
}

func (s *webServer) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, common.MethodNotAllowed, http.StatusMethodNotAllowed)
		return
	}
	var publicProviders []AuthProviderPublic
	if s.oidcRegistry != nil {
		for _, p := range s.oidcRegistry.Providers {
			icon := p.Config.Icon
			if icon == "" {
				icon = p.Config.ID
			}
			redirectPath := p.Config.RedirectPath
			if redirectPath == "" {
				redirectPath = "/"
			}
			publicProviders = append(publicProviders, AuthProviderPublic{
				ID:           p.Config.ID,
				Name:         p.Config.Name,
				Icon:         icon,
				Authority:    p.Config.Issuer,
				ClientID:     p.Config.ClientID,
				RedirectPath: redirectPath,
			})
		}
	}
	resp := ConfigResponse{AuthProviders: publicProviders}
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *webServer) handleAuthToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, common.MethodNotAllowed, http.StatusMethodNotAllowed)
		return
	}

	// Guard against payload DoS by limiting token exchange form body to 64 KB
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Failed to parse form", http.StatusBadRequest)
		return
	}

	code := r.FormValue("code")
	codeVerifier := r.FormValue("code_verifier")
	redirectURI := r.FormValue("redirect_uri")
	grantType := r.FormValue("grant_type")
	clientID := r.FormValue("client_id")
	providerID := r.FormValue("provider_id")

	if code == "" {
		http.Error(w, "Missing code", http.StatusBadRequest)
		return
	}
	if grantType == "" {
		grantType = "authorization_code"
	}

	var matchedProvider *users.RegisteredProvider
	if s.oidcRegistry != nil {
		if providerID != "" {
			matchedProvider = s.oidcRegistry.GetProviderByID(providerID)
		}
		if matchedProvider == nil && clientID != "" {
			matchedProvider = s.oidcRegistry.GetProviderByClientID(clientID)
		}
		if matchedProvider == nil && len(s.oidcRegistry.Providers) == 1 {
			matchedProvider = &s.oidcRegistry.Providers[0]
		}
	}

	tokenURL := ""
	clientSecret := ""
	if matchedProvider != nil {
		if matchedProvider.Provider != nil {
			tokenURL = matchedProvider.Provider.Endpoint().TokenURL
		}
		if clientID == "" {
			clientID = matchedProvider.Config.ClientID
		}
		clientSecret = matchedProvider.ClientSecret
	}

	if tokenURL == "" {
		http.Error(w, "Unable to resolve identity provider token endpoint", http.StatusBadRequest)
		return
	}

	form := url.Values{}
	form.Set("grant_type", grantType)
	form.Set("code", code)
	form.Set("client_id", clientID)
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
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
	req.Header.Set(common.ContentTypeString, "application/x-www-form-urlencoded")
	req.Header.Set("Accept", common.ContentTypeApplicationJson)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		slog.Error("Failed to proxy token request to OIDC provider", "error", err)
		http.Error(w, "Failed to connect to identity provider", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// Guard against unbounded response body from upstream identity provider (limit to 1 MB)
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		http.Error(w, "Failed to read response from identity provider", http.StatusInternalServerError)
		return
	}

	if !json.Valid(body) {
		slog.ErrorContext(r.Context(), "Identity provider returned non-JSON payload", "status", resp.StatusCode)
		w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
		w.WriteHeader(http.StatusBadGateway)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error":             "invalid_response",
			"error_description": "Identity provider returned an invalid response",
		})
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	w.WriteHeader(resp.StatusCode)
	w.Write(body)
}

func (s *webServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, common.MethodNotAllowed, http.StatusMethodNotAllowed)
		return
	}

	// Restrict to trusted internal callers (loopback or private network IPs)
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || net.ParseIP(host) == nil {
		host = r.RemoteAddr
	}
	if !telemetry.IsTrustedProxy(host) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	fmt.Fprintf(w, `{"status": "ok"}`)
}

func getSessionAndTraceFromRequest(r *http.Request) (string, string) {
	sessionID := telemetry.GetSessionID(r.Context())
	traceID := telemetry.GetTraceID(r.Context())
	return sessionID, traceID
}

var hashedAssetRegex = regexp.MustCompile(`[-.][0-9a-f]{24}\.(js|mjs|css|svg|json|js\.map|mjs\.map)$`)

func (s *webServer) serveStaticAsset(w http.ResponseWriter, r *http.Request, filePath string) {
	// Check if client accepts Brotli compression
	acceptEncoding := r.Header.Get("Accept-Encoding")
	supportsBr := strings.Contains(acceptEncoding, "br")

	brPath := filePath + ".br"
	hasBr := false
	if fi, err := os.Stat(brPath); err == nil && !fi.IsDir() {
		hasBr = true
	}

	hasUncompressed := false
	if fi, err := os.Stat(filePath); err == nil && !fi.IsDir() {
		hasUncompressed = true
	}

	if !hasBr && !hasUncompressed {
		http.NotFound(w, r)
		return
	}

	// Always set Vary: Accept-Encoding for static assets
	w.Header().Set("Vary", "Accept-Encoding")

	// Set Cache-Control header
	base := filepath.Base(filePath)
	if hashedAssetRegex.MatchString(base) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if strings.HasSuffix(base, ".html") {
		w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}

	// Set Content-Type header based on original file extension
	ext := filepath.Ext(filePath)
	ctype := mime.TypeByExtension(ext)
	if ctype == "" {
		switch ext {
		case ".js", ".mjs":
			ctype = common.ContentTypeApplicationJavascript
		case ".json":
			ctype = common.ContentTypeApplicationJson
		case ".css":
			ctype = "text/css"
		case ".html":
			ctype = "text/html; charset=utf-8"
		case ".svg":
			ctype = "image/svg+xml"
		case ".wasm":
			ctype = "application/wasm"
		case ".map":
			ctype = common.ContentTypeApplicationJson
		default:
			ctype = "application/octet-stream"
		}
	}
	w.Header().Set(common.ContentTypeString, ctype)

	if supportsBr && hasBr {
		w.Header().Set("Content-Encoding", "br")
		http.ServeFile(w, r, brPath)
		return
	}

	if hasUncompressed {
		http.ServeFile(w, r, filePath)
		return
	}

	// If only .br exists but client doesn't support br, decompress on the fly
	if hasBr {
		compressedBytes, err := os.ReadFile(brPath)
		if err == nil {
			decompressed, err := storage.DecompressBrotli(compressedBytes)
			if err == nil {
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(decompressed)))
				w.Write(decompressed)
				return
			}
		}
	}

	http.NotFound(w, r)
}

func (s *webServer) handleSPA(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	// Reject null bytes
	if strings.Contains(path, "\x00") {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}

	cleanPath := filepath.Clean(path)
	fullPath := filepath.Join(s.publicDir, cleanPath)

	// Ensure path stays within public directory
	if !strings.HasPrefix(fullPath, s.publicDir) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	// Block hidden dotfiles and dot-directories (e.g. /.git, /.env, /.DS_Store)
	for _, segment := range strings.Split(cleanPath, "/") {
		if strings.HasPrefix(segment, ".") && segment != "." && segment != ".." {
			http.NotFound(w, r)
			return
		}
	}

	// Block sensitive or backend file extensions from being served
	lower := strings.ToLower(cleanPath)
	blockedExts := []string{".ts", ".go", ".env", ".pb", ".git", ".bak", ".mod", ".sum", ".yaml", ".yml", ".toml", ".sh", ".sql"}
	for _, ext := range blockedExts {
		if strings.HasSuffix(lower, ext) {
			http.NotFound(w, r)
			return
		}
	}

	// Try serving a matching .html file for clean/extensionless URLs
	if path != "/" && !strings.Contains(path, ".") && !strings.HasPrefix(path, "/api/") {
		htmlPath := filepath.Join(s.publicDir, cleanPath+".html")
		if strings.HasPrefix(htmlPath, s.publicDir) {
			if fi, err := os.Stat(htmlPath); err == nil && !fi.IsDir() {
				s.serveStaticAsset(w, r, htmlPath)
				return
			}
			if fi, err := os.Stat(htmlPath + ".br"); err == nil && !fi.IsDir() {
				s.serveStaticAsset(w, r, htmlPath)
				return
			}
		}
		// Fallback: serve index.html for unmatched SPA routes
		s.serveStaticAsset(w, r, filepath.Join(s.publicDir, "index.html"))
		return
	}

	if path == "/" {
		s.serveStaticAsset(w, r, filepath.Join(s.publicDir, "index.html"))
		return
	}

	// Default: serve static files (JS, CSS, images, etc.)
	s.serveStaticAsset(w, r, fullPath)
}

// isAllowedOrigin checks if the incoming request origin is allowed and whether credentials should be permitted.
func isAllowedOrigin(origin string, reqHost string) (allowed bool, allowCredentials bool) {
	if origin == "" {
		return false, false
	}
	allowedEnv := os.Getenv("CORS_ALLOWED_ORIGINS")
	if allowedEnv == "" {
		allowedEnv = os.Getenv("ALLOWED_ORIGIN")
	}
	if allowedEnv != "" {
		for _, o := range strings.Split(allowedEnv, ",") {
			trimmed := strings.TrimSpace(o)
			if trimmed == "*" {
				return true, false
			}
			if trimmed == origin {
				return true, true
			}
		}
	}

	if appDomain := os.Getenv("APP_DOMAIN"); appDomain != "" {
		if origin == "https://"+appDomain || origin == "http://"+appDomain {
			return true, true
		}
	}

	parsed, err := url.Parse(origin)
	if err != nil {
		return false, false
	}

	// Allow same host origin by default
	if strings.EqualFold(parsed.Host, reqHost) {
		return true, true
	}
	return false, false
}

// corsMiddleware intercepts requests and handles CORS headers tightly.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		var originAllowed bool
		if origin != "" {
			var allowCredentials bool
			if originAllowed, allowCredentials = isAllowedOrigin(origin, r.Host); originAllowed {
				if allowCredentials {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
				} else {
					w.Header().Set("Access-Control-Allow-Origin", "*")
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Session-ID, Trace-ID, X-Cron-Key, X-API-Key")
				w.Header().Set("Vary", "Origin")
			}
		}

		if r.Method == http.MethodOptions {
			if origin != "" && !originAllowed {
				http.Error(w, common.Forbidden, http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

var cspHeaderValue string

func initCSP(publicDir string) {
	reScript := regexp.MustCompile(`(?s)<script(?:\s+[^>]*)?>(.*?)</script>`)
	hashes := make(map[string]bool)

	// Scan HTML files in publicDir for inline scripts (e.g. importmap)
	files, err := os.ReadDir(publicDir)
	if err == nil {
		for _, f := range files {
			name := f.Name()
			var content []byte
			var err error
			if strings.HasSuffix(name, ".html") {
				content, err = os.ReadFile(filepath.Join(publicDir, name))
			} else if strings.HasSuffix(name, ".html.br") {
				raw, rErr := os.ReadFile(filepath.Join(publicDir, name))
				if rErr == nil {
					content, err = storage.DecompressBrotli(raw)
				} else {
					err = rErr
				}
			} else {
				continue
			}

			if err == nil {
				matches := reScript.FindAllSubmatch(content, -1)
				for _, m := range matches {
					if len(m) > 1 {
						scriptContent := string(m[1])
						if strings.TrimSpace(scriptContent) != "" {
							sum := sha256.Sum256([]byte(scriptContent))
							b64 := base64.StdEncoding.EncodeToString(sum[:])
							hashes[b64] = true
						}
					}
				}
			}
		}
	}

	var scriptSrcParts []string
	scriptSrcParts = append(scriptSrcParts, "'self'")

	// Add deterministic SHA-256 hashes of any inline scripts
	var sortedHashes []string
	for h := range hashes {
		sortedHashes = append(sortedHashes, h)
	}
	sort.Strings(sortedHashes)
	for _, h := range sortedHashes {
		scriptSrcParts = append(scriptSrcParts, fmt.Sprintf("'sha256-%s'", h))
	}

	cspHeaderValue = buildCSP(scriptSrcParts...)
}

// buildCSP constructs a Content Security Policy string from a slice of directives.
func buildCSP(scriptSources ...string) string {
	scriptSrc := "'self'"
	if len(scriptSources) > 0 {
		scriptSrc = strings.Join(scriptSources, " ")
	}

	styleSrc := "'self' https://fonts.googleapis.com"
	fontSrc := "'self' https://fonts.gstatic.com"
	imgSrc := "'self' data: blob: https://*.googleusercontent.com"
	connectSrc := "'self' https://accounts.google.com https://oauth2.googleapis.com https://login.microsoftonline.com https://*.scw.cloud https://*.storage.googleapis.com https://*.s3.nl-ams.scw.cloud"
	workerSrc := "'self' blob:"

	assetsBase := os.Getenv("ASSETS_URL")
	if assetsBase == "" {
		assetsBase = os.Getenv("ASSETS_BASE_URL")
	}
	if assetsBase != "" {
		scriptSrc += " " + assetsBase
		styleSrc += " " + assetsBase
		fontSrc += " " + assetsBase
		imgSrc += " " + assetsBase
		connectSrc += " " + assetsBase
		workerSrc += " " + assetsBase
	}

	if apiBase := os.Getenv("API_BASE_URL"); apiBase != "" {
		connectSrc += " " + apiBase
	}

	directives := []string{
		"default-src 'self'",
		fmt.Sprintf("script-src %s", scriptSrc),
		fmt.Sprintf("style-src %s", styleSrc),
		fmt.Sprintf("font-src %s", fontSrc),
		fmt.Sprintf("img-src %s", imgSrc),
		fmt.Sprintf("connect-src %s", connectSrc),
		"frame-src 'self' blob:",
		fmt.Sprintf("worker-src %s", workerSrc),
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'self'",
	}

	return strings.Join(directives, "; ") + ";"
}

// securityHeadersMiddleware injects modern defensive HTTP response headers.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin-allow-popups")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")

		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains; preload")
		}

		if cspHeaderValue != "" {
			w.Header().Set("Content-Security-Policy", cspHeaderValue)
		} else {
			w.Header().Set("Content-Security-Policy", buildCSP("'self'"))
		}

		next.ServeHTTP(w, r)
	})
}
