package app

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"bokforing/api"
	"bokforing/banking"
	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
	"bokforing/invitations"
	"bokforing/notifications"
	"bokforing/siteadmin"
	"bokforing/users"

	"github.com/tingdahl/goutils/auth"
	"github.com/tingdahl/goutils/email"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/telemetry"
)

// Options configures the bokforing server runtime and allows commercial or
// hosted extensions to inject access policies, custom routes, and CSP entries.
type Options struct {
	// AccessChecker enforces subscription/entitlement policies on mutations.
	// Defaults to api.AllowAllAccessChecker{} when nil.
	AccessChecker api.AccessChecker

	// OnCompanyCreated is an optional lifecycle hook invoked after a new company
	// is created or imported (e.g. to grant an automatic trial entitlement).
	OnCompanyCreated api.OnCompanyCreatedFunc

	// RegisterRoutes allows registering additional HTTP routes (e.g. billing APIs
	// and webhooks) on the main mux with access to the session auth middleware.
	RegisterRoutes func(mux *http.ServeMux, authMW func(http.Handler) http.Handler, auditLogger *slog.Logger)

	// OnStartup runs after storage and domain packages are initialized, before
	// the HTTP server starts listening.
	OnStartup func(ctx context.Context) error

	// ExtraCSPConnectSrc appends origins to the Content-Security-Policy connect-src directive.
	ExtraCSPConnectSrc []string
}

// DefaultOptions returns the standard open-source server configuration.
func DefaultOptions() Options {
	return Options{
		AccessChecker: api.AllowAllAccessChecker{},
	}
}

var fallbackS3Init func() error

// RegisterFallbackS3Init registers a fallback S3 storage initializer used when
// no explicit storage driver env var is set.
func RegisterFallbackS3Init(fn func() error) {
	fallbackS3Init = fn
}

func requireConfig(key string) string {
	val := strings.TrimSpace(common.Config().GetConfigString(key))
	if val == "" {
		log.Fatalf("Fatal: %s environment variable must be configured", key)
	}
	return val
}

func assertRequiredEnv() {
	requireConfig("PORT")
	requireConfig("ENVIRONMENT")
	requireConfig("DEFAULT_TIMEZONE")
	appURL := requireConfig("APP_URL")

	// Allow API_URL to not be set; if unset, default API_URL to APP_URL.
	apiURL := strings.TrimSpace(common.Config().GetConfigString("API_URL"))
	if apiURL == "" {
		apiURL = appURL
		os.Setenv("API_URL", apiURL)
	}

	requireConfig("HEALTHCHECK_API_KEY")
	requireConfig("CRON_SECRET")
	requireConfig("SESSION_JWT_SECRET")

	available := storage.AvailableDrivers()
	if len(available) == 0 {
		log.Fatalf("Fatal: no storage driver compiled into this binary")
	}

	if loadOIDCConfigJSON() == "" {
		log.Fatalf("Fatal: OIDC_PROVIDERS_CONFIG environment variable or oidc-config.json must be configured")
	}
}

// Run initializes configuration, storage, domain packages, HTTP routes, and
// starts the HTTP server using the provided Options.
func Run(opts Options) {
	assertRequiredEnv()

	// Configure global slog with context-awareness
	slog.SetDefault(slog.New(&telemetry.ContextHandler{Next: slog.NewTextHandler(os.Stderr, nil)}))

	if err := common.Init(); err != nil {
		log.Fatalf("Common initialization failed: %v", err)
	}

	if err := storage.InitFromEnv(); err != nil {
		if fallbackS3Init != nil {
			if s3Err := fallbackS3Init(); s3Err != nil {
				log.Fatalf("Storage driver initialization failed: %v (s3 fallback failed: %v)", err, s3Err)
			}
		} else {
			log.Fatalf("Storage driver initialization failed: %v", err)
		}
	}

	companies.Init()
	users.Init()
	files.Init()
	banking.Init()
	siteadmin.Init()
	if sc, scErr := storage.NewStorageClient(); scErr == nil && sc != nil {
		if invErr := invitations.Init(sc, "companies"); invErr != nil {
			slog.Warn("Failed to initialize invitations package", "error", invErr)
		}
		if emailErr := email.Init(sc, "companies"); emailErr != nil {
			slog.Warn("Failed to initialize email package", "error", emailErr)
		}
	}
	notifications.RegisterGeneratedTemplates()

	ctx := context.Background()
	if opts.OnStartup != nil {
		if err := opts.OnStartup(ctx); err != nil {
			log.Fatalf("Extension startup hook failed: %v", err)
		}
	}

	port := common.Config().GetPort()

	// Initialize Multi-Provider OIDC Registry from OIDC_PROVIDERS_CONFIG JSON or oidc-config.json file
	oidcConfigJSON := loadOIDCConfigJSON()
	oidcRegistry, err := users.InitOIDCRegistry(ctx, oidcConfigJSON)
	if err != nil {
		log.Fatalf("Failed to initialize OIDC Registry: %v", err)
	}

	sessionSecret := common.Config().GetConfigString("SESSION_JWT_SECRET")
	sessionTokenManager := auth.NewSessionTokenManager(sessionSecret)

	auditHandler := slog.NewJSONHandler(os.Stdout, nil)
	auditLogger := slog.New(&telemetry.ContextHandler{Next: auditHandler})

	// Initialize all HTTP and HTML routing defined in routes.go
	setupRoutes(auditLogger, oidcRegistry, sessionTokenManager, opts)

	slog.Info("Starting bokforing secure runtime", "port", port)
	srv := &http.Server{
		Addr:              ":" + port,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("Server failed", "error", err)
		os.Exit(1)
	}
}

func loadOIDCConfigJSON() string {
	if config := common.Config().GetOIDCProvidersConfig(); config != "" {
		slog.Info("Loaded OIDC configuration from environment variable " + common.EnvOIDCProvidersConfig)
		return config
	}

	searchPaths := []string{
		"oidc-config.json",
		"/app/oidc-config.json",
		"../oidc-config.json",
		"./server/oidc-config.json",
	}

	for _, p := range searchPaths {
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			slog.Info("Loaded OIDC configuration from file", "path", p)
			return string(data)
		}
	}

	return ""
}
