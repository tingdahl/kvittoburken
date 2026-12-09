package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"bokforing/api"
	"bokforing/common"
	"bokforing/invitations"
	"bokforing/users"

	"github.com/gorilla/mux"
	"github.com/tingdahl/goutils/auth"
	"github.com/tingdahl/goutils/httputil"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/telemetry"
	"golang.org/x/time/rate"
)

type webServer struct {
	oidcRegistry *users.OIDCRegistry
	publicDir    string
	staticFS     fs.FS
}

type capabilitiesResponse struct {
	Mode              string `json:"mode"`
	MultiUser         bool   `json:"multi_user"`
	AuthRequired      bool   `json:"auth_required"`
	StorageConfigured bool   `json:"storage_configured"`
	StorageManagement bool   `json:"storage_management"`
}

// setupRoutes initializes all HTTP handlers and routing for the application
// and returns the final root http.Handler.
func setupRoutes(auditLogger *slog.Logger, oidcRegistry *users.OIDCRegistry, sessionTokenManager *auth.SessionTokenManager, opts Options) http.Handler {
	api.SetAccessChecker(opts.AccessChecker)
	api.SetOnCompanyCreated(opts.OnCompanyCreated)

	isLocal := opts.Mode == ModeDesktopLocal

	var invSvc *invitations.Service
	if !isLocal && sessionTokenManager != nil {
		invTM := auth.NewInvitationTokenManager(sessionTokenManager.Secret)
		invSvc = invitations.NewService(invTM, users.GetUsersClient())
		api.SetInvitationService(invSvc)
	}

	var authMW func(http.Handler) http.Handler
	if isLocal {
		authMW = users.LocalSingleUserMiddleware()
	} else {
		authMW = users.SessionAuthMiddleware(auditLogger, sessionTokenManager)
	}

	srv := &webServer{
		oidcRegistry: oidcRegistry,
	}
	initStatic(srv, opts.StaticFS, opts.ExtraCSPConnectSrc...)

	// Initialize API routing
	mainMux := http.NewServeMux()
	api.HandleCompanyRoutes(mainMux, authMW, auditLogger)
	api.HandleAccountingRoutes(mainMux, authMW)
	api.HandleBankingRoutes(mainMux, authMW)
	api.HandleFilesRoutes(mainMux, authMW)
	api.HandleUserRoutes(mainMux, authMW)
	api.HandleHealthRoutes(mainMux)

	if !isLocal {
		api.HandleSiteAdminRoutes(mainMux, authMW)
		api.HandleCronRoutes(mainMux)
	}

	if opts.RegisterRoutes != nil {
		opts.RegisterRoutes(mainMux, authMW, auditLogger)
	}

	// Mount /_storage routes if backed by a registered StorageRouteMounter (e.g. local or sqlite)
	sc, scErr := storage.NewStorageClient()
	if (scErr == nil && sc != nil) || (isLocal && opts.LocalStorage != nil) {
		for _, mount := range storageRouteMounters {
			if mount(mainMux, sc, authMW) {
				break
			}
		}
	}

	// Public capabilities endpoint so the SPA adapts to server vs local desktop mode
	mainMux.HandleFunc("GET /api/v1/capabilities", func(w http.ResponseWriter, r *http.Request) {
		caps := capabilitiesResponse{
			Mode:              "server",
			MultiUser:         true,
			AuthRequired:      true,
			StorageConfigured: true,
			StorageManagement: false,
		}
		if isLocal {
			storageConfigured := true
			storageManagement := false
			if opts.LocalStorage != nil {
				storageConfigured = opts.LocalStorage.Status(r.Context()).Configured
				storageManagement = true
			}
			caps = capabilitiesResponse{
				Mode:              "local",
				MultiUser:         false,
				AuthRequired:      false,
				StorageConfigured: storageConfigured,
				StorageManagement: storageManagement,
			}
		}
		w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
		_ = json.NewEncoder(w).Encode(caps)
	})

	if isLocal && opts.LocalStorage != nil {
		type localStorageActionResponse struct {
			Cancelled bool               `json:"cancelled"`
			Status    LocalStorageStatus `json:"status"`
		}
		writeActionResp := func(w http.ResponseWriter, status LocalStorageStatus, cancelled bool, err error) {
			if err != nil {
				slog.Error("Local storage operation failed", "error", err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
			_ = json.NewEncoder(w).Encode(localStorageActionResponse{
				Cancelled: cancelled,
				Status:    status,
			})
		}

		mainMux.HandleFunc("GET /api/v1/local/storage", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
			_ = json.NewEncoder(w).Encode(opts.LocalStorage.Status(r.Context()))
		})
		mainMux.HandleFunc("POST /api/v1/local/storage/open", func(w http.ResponseWriter, r *http.Request) {
			st, cancelled, err := opts.LocalStorage.PickAndOpen(r.Context())
			writeActionResp(w, st, cancelled, err)
		})
		mainMux.HandleFunc("POST /api/v1/local/storage/new", func(w http.ResponseWriter, r *http.Request) {
			st, cancelled, err := opts.LocalStorage.PickAndCreate(r.Context())
			writeActionResp(w, st, cancelled, err)
		})
		mainMux.HandleFunc("POST /api/v1/local/storage/save-as", func(w http.ResponseWriter, r *http.Request) {
			st, cancelled, err := opts.LocalStorage.PickAndSaveAs(r.Context())
			writeActionResp(w, st, cancelled, err)
		})
	}

	// Register OIDC login and callback routes only in server mode
	if !isLocal {
		if oidcRegistry != nil && len(oidcRegistry.Providers) > 0 {
			appURL := common.Config().GetConfigString("APP_URL")
			authOpts := &auth.AuthRoutesOptions{
				PathPrefix:           "/api/v1/auth",
				DefaultReturnTo:      "/",
				EnablePKCETokenProxy: true,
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

					if sessionTokenManager == nil {
						slog.Error("Session token manager is not configured")
						http.Redirect(w, req, auth.BuildAuthErrorRedirect(target, "token_mint_failed", identity.ProviderID, identity.Email), http.StatusFound)
						return
					}

					sessionToken, err := sessionTokenManager.MintUserSessionToken(user.ID, identity.ProviderID)
					if err != nil {
						slog.Error("Failed to mint session token", "error", err, "user_id", user.ID)
						http.Redirect(w, req, auth.BuildAuthErrorRedirect(target, "token_mint_failed", identity.ProviderID, identity.Email), http.StatusFound)
						return
					}
					slog.Info("Successfully issued user application session token", "user_id", user.ID, "email", user.Email, "provider", identity.ProviderID)

					if invSvc != nil {
						if u, parseErr := url.Parse(target); parseErr == nil {
							if inviteToken := u.Query().Get(invitations.ParamInvite); inviteToken != "" {
								q := u.Query()
								q.Del(invitations.ParamInvite)
								res, acceptErr := invSvc.Accept(req.Context(), inviteToken, user.ID)
								switch {
								case acceptErr == nil:
									q.Set(invitations.ParamInviteResult, invitations.InviteResultAccepted)
									q.Set(invitations.ParamInviteCompany, strconv.FormatInt(res.TargetID, 10))
								case strings.Contains(acceptErr.Error(), invitations.ErrInvalidLink.Error()):
									q.Set(invitations.ParamInviteResult, invitations.InviteResultInvalid)
								default:
									q.Set(invitations.ParamInviteResult, invitations.InviteResultUsed)
								}
								u.RawQuery = q.Encode()
								target = u.String()
							}
						}
					}

					http.Redirect(w, req, auth.BuildSessionRedirect(target, sessionToken), http.StatusFound)
				},
			}

			authRouter := mux.NewRouter()
			oidcRegistry.RegisterRoutes(authRouter, authOpts)
			mainMux.Handle("/api/v1/auth/", authRouter)
		} else {
			mainMux.HandleFunc("POST /api/v1/auth/token", srv.handleAuthToken)
		}
	}

	// Register system and UI routes
	mainMux.Handle("GET /robots.txt", httputil.RestrictiveRobotsTxtHandler())
	mainMux.HandleFunc("GET /api/v1/status", srv.handleStatus)

	registerStaticRoutes(mainMux, srv)

	// Cache-Control middleware for API endpoints: prevent sensitive financial data caching
	apiCacheControl := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/_storage/") {
				w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, private")
				w.Header().Set("Pragma", "no-cache")
			}
			next.ServeHTTP(w, r)
		})
	}

	secCfg := httputil.DefaultSecurityHeadersConfig()
	secCfg.CSP = getCSPHeader(opts.ExtraCSPConnectSrc...)

	// Final pipeline: (RateLimit -> CORS ->) SecurityHeaders -> ApiCacheControl -> Trace -> Routing
	var finalHandler http.Handler = mainMux
	finalHandler = telemetry.TraceMiddleware(finalHandler)
	finalHandler = apiCacheControl(finalHandler)
	finalHandler = httputil.SecurityHeadersMiddleware(secCfg)(finalHandler)

	if !isLocal {
		corsOpts := httputil.DefaultCORSOptions()
		if appURL := common.Config().GetConfigString("APP_URL"); appURL != "" {
			corsOpts.AllowedOrigins = append(corsOpts.AllowedOrigins, appURL)
		}
		if apiURL := common.Config().GetConfigString("API_URL"); apiURL != "" {
			corsOpts.AllowedOrigins = append(corsOpts.AllowedOrigins, apiURL)
		}
		finalHandler = httputil.CORSMiddleware(corsOpts)(finalHandler)

		// In-memory rate limiter: 30 requests/sec with burst of 60 per IP
		rateLimiter := telemetry.NewIPRateLimiter(rate.Limit(30), 60)
		finalHandler = rateLimiter.Middleware(finalHandler)
	}

	return finalHandler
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
