package main

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"bokforing/api"
	"bokforing/common"
	"bokforing/users"

	"github.com/tingdahl/goutils/auth"
	"github.com/tingdahl/goutils/httputil"
	"github.com/tingdahl/goutils/telemetry"
	"golang.org/x/time/rate"
)

type webServer struct {
	oidcRegistry *users.OIDCRegistry
	publicDir    string
}

// setupRoutes initializes all HTTP handlers and routing for the application
func setupRoutes(auditLogger *slog.Logger, oidcRegistry *users.OIDCRegistry, sessionTokenManager *auth.SessionTokenManager) {
	// Wrap specific authenticated routes under combined session + OIDC validation
	jwtAuth := users.CombinedAuthMiddleware(auditLogger, sessionTokenManager, oidcRegistry)

	srv := &webServer{
		oidcRegistry: oidcRegistry,
	}
	initStatic(srv)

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

	// Register OIDC login and callback routes if registry is configured
	if oidcRegistry != nil && len(oidcRegistry.Providers) > 0 {
		appURL := common.Config().GetConfigString("APP_URL")
		authOpts := &auth.AuthRoutesOptions{
			PathPrefix:      "/api/v1/auth",
			DefaultReturnTo: "/",
			OnSuccess: func(w http.ResponseWriter, req *http.Request, p *auth.RegisteredProvider, rawIDToken string, returnTo string) {
				target := auth.SanitizeReturnTo(returnTo, appURL, "/")

				var rawClaims map[string]interface{}
				token, err := p.Verifier.Verify(req.Context(), rawIDToken)
				if err != nil {
					slog.Error("Failed to verify raw ID token in callback", "error", err)
					http.Redirect(w, req, auth.BuildAuthErrorRedirect(target, "invalid_token", p.Config.ID, ""), http.StatusFound)
					return
				}
				if err := token.Claims(&rawClaims); err != nil {
					slog.Error("Failed to extract claims in callback", "error", err)
					http.Redirect(w, req, auth.BuildAuthErrorRedirect(target, "invalid_claims", p.Config.ID, ""), http.StatusFound)
					return
				}
				identity := auth.IdentityFromClaims(p.Config.ID, token.Issuer, token.Subject, rawClaims)
				resolvedCtx, err := users.GetResolver().ResolveIdentity(req.Context(), identity)
				if err != nil {
					slog.Warn("Identity resolution failed in callback", "error", err, "email", identity.Email)
					http.Redirect(w, req, auth.BuildAuthErrorRedirect(target, "resolution_failed", identity.ProviderID, identity.Email), http.StatusFound)
					return
				}
				user := users.GetUser(resolvedCtx)
				if user == nil {
					slog.Error("User not found after identity resolution in callback", "email", identity.Email)
					http.Redirect(w, req, auth.BuildAuthErrorRedirect(target, "user_not_found", identity.ProviderID, identity.Email), http.StatusFound)
					return
				}

				if sessionTokenManager != nil {
					sessionToken, err := sessionTokenManager.MintUserSessionToken(user.ID, identity.ProviderID)
					if err != nil {
						slog.Error("Failed to mint session token", "error", err, "user_id", user.ID)
						http.Redirect(w, req, auth.BuildAuthErrorRedirect(target, "token_mint_failed", identity.ProviderID, identity.Email), http.StatusFound)
						return
					}
					slog.Info("Successfully issued user application session token", "user_id", user.ID, "email", user.Email, "provider", identity.ProviderID)
					http.Redirect(w, req, auth.BuildSessionRedirect(target, sessionToken), http.StatusFound)
					return
				}

				http.Redirect(w, req, auth.BuildSessionRedirect(target, rawIDToken), http.StatusFound)
			},
		}

		loginHandler := oidcRegistry.LoginHandler(authOpts)
		callbackHandler := oidcRegistry.CallbackHandler(authOpts)

		mainMux.HandleFunc("GET /api/v1/auth/{id}/login", loginHandler)
		mainMux.HandleFunc("GET /api/v1/auth/{id}/callback", callbackHandler)
		mainMux.HandleFunc("GET /api/v1/auth/callback/{id}", callbackHandler)
		mainMux.HandleFunc("GET /auth/{id}/login", loginHandler)
		mainMux.HandleFunc("GET /auth/{id}/callback", callbackHandler)
		mainMux.HandleFunc("GET /auth/callback/{id}", callbackHandler)
	}

	// Register system and UI routes
	mainMux.Handle("GET /robots.txt", httputil.RestrictiveRobotsTxtHandler())
	mainMux.HandleFunc("POST /api/v1/auth/token", srv.handleAuthToken)
	mainMux.HandleFunc("GET /api/v1/status", srv.handleStatus)

	registerStaticRoutes(mainMux, srv)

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

	secCfg := httputil.DefaultSecurityHeadersConfig()
	secCfg.CSP = getCSPHeader()

	corsOpts := httputil.DefaultCORSOptions()
	if appURL := common.Config().GetConfigString("APP_URL"); appURL != "" {
		corsOpts.AllowedOrigins = append(corsOpts.AllowedOrigins, appURL)
	}
	if apiURL := common.Config().GetConfigString("API_URL"); apiURL != "" {
		corsOpts.AllowedOrigins = append(corsOpts.AllowedOrigins, apiURL)
	}

	// Final pipeline: RateLimit -> CORS -> SecurityHeaders -> ApiCacheControl -> Trace -> Routing
	var finalHandler http.Handler = mainMux
	finalHandler = telemetry.TraceMiddleware(finalHandler)
	finalHandler = apiCacheControl(finalHandler)
	finalHandler = httputil.SecurityHeadersMiddleware(secCfg)(finalHandler)
	finalHandler = httputil.CORSMiddleware(corsOpts)(finalHandler)
	finalHandler = rateLimiter.Middleware(finalHandler)

	http.Handle("/", finalHandler)
}


func (s *webServer) handleAuthToken(w http.ResponseWriter, r *http.Request) {
	if s.oidcRegistry == nil || len(s.oidcRegistry.Providers) == 0 {
		http.Error(w, "Unable to resolve identity provider token endpoint", http.StatusBadRequest)
		return
	}
	s.oidcRegistry.TokenHandler().ServeHTTP(w, r)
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
