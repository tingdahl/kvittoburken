package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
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

// RuntimeMode selects the execution profile of the bokforing runtime.
type RuntimeMode int

const (
	// ModeServer runs the standard multi-user HTTP/container runtime with OIDC authentication.
	ModeServer RuntimeMode = iota
	// ModeDesktopLocal runs the single-user local desktop runtime without OIDC or multi-user routes.
	ModeDesktopLocal
)

// LocalStorageStatus describes the currently active desktop storage file.
type LocalStorageStatus struct {
	Configured bool   `json:"configured"`
	Path       string `json:"path"`
	SizeBytes  int64  `json:"size_bytes"`
}

// LocalStorageController manages single-file storage selection, switching, and
// Save-As operations in desktop mode.
type LocalStorageController interface {
	Status(ctx context.Context) LocalStorageStatus
	PickAndOpen(ctx context.Context) (LocalStorageStatus, bool, error)
	PickAndCreate(ctx context.Context) (LocalStorageStatus, bool, error)
	PickAndSaveAs(ctx context.Context) (LocalStorageStatus, bool, error)
}

// Options configures the bokforing server runtime and allows commercial or
// hosted extensions to inject access policies, custom routes, and CSP entries.
type Options struct {
	// Mode selects between multi-user server mode (default) and local single-user desktop mode.
	Mode RuntimeMode

	// StaticFS optionally supplies an embedded or custom filesystem containing the
	// compiled frontend assets (equivalent to client/public). When nil, assets are
	// served from ./client/public or /app/client/public on disk.
	StaticFS fs.FS

	// LocalStorage optionally provides native file-picker and runtime storage-switching
	// support in ModeDesktopLocal.
	LocalStorage LocalStorageController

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
	// the HTTP handler starts serving.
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

var (
	fallbackS3Init     func() error
	storageRouteMounters []StorageRouteMounter
)

// StorageRouteMounter optionally mounts HTTP routes for an active storage backend
// (such as local directory or SQLite /_storage handlers) onto mainMux.
// It returns true if the StorageClient matched and was handled.
type StorageRouteMounter func(mainMux *http.ServeMux, sc storage.StorageClient, authMW func(http.Handler) http.Handler) bool

// RegisterFallbackS3Init registers a fallback S3 storage initializer used when
// no explicit storage driver env var is set.
func RegisterFallbackS3Init(fn func() error) {
	fallbackS3Init = fn
}

// RegisterStorageRouteMounter registers a StorageRouteMounter so optional storage backends
// (like local directory or SQLite) can expose their /_storage endpoints without coupling server/app.
func RegisterStorageRouteMounter(fn StorageRouteMounter) {
	if fn != nil {
		storageRouteMounters = append(storageRouteMounters, fn)
	}
}

func assertRequiredConfigString(key string) error {
	val := strings.TrimSpace(common.Config().GetConfigString(key))
	if val == "" {
		return fmt.Errorf("%s environment variable must be configured", key)
	}
	return nil
}

func validateStartupEnv(mode RuntimeMode) error {
	if len(storage.AvailableDrivers()) == 0 {
		return errors.New("no storage driver compiled into this binary")
	}

	if mode == ModeDesktopLocal {
		if strings.TrimSpace(common.Config().GetConfigString("DEFAULT_TIMEZONE")) == "" {
			_ = os.Setenv("DEFAULT_TIMEZONE", "Europe/Stockholm")
		}
		return nil
	}

	for _, key := range []string{"PORT", "ENVIRONMENT", "DEFAULT_TIMEZONE"} {
		if err := assertRequiredConfigString(key); err != nil {
			return err
		}
	}

	appURL := strings.TrimSpace(common.Config().GetConfigString("APP_URL"))
	if appURL == "" {
		return errors.New("APP_URL environment variable must be configured")
	}

	// Allow API_URL to not be set; if unset, default API_URL to APP_URL.
	apiURL := strings.TrimSpace(common.Config().GetConfigString("API_URL"))
	if apiURL == "" {
		_ = os.Setenv("API_URL", appURL)
	}

	for _, key := range []string{"HEALTHCHECK_API_KEY", "CRON_SECRET", "SESSION_JWT_SECRET"} {
		if err := assertRequiredConfigString(key); err != nil {
			return err
		}
	}

	if loadOIDCConfigJSON() == "" {
		return errors.New("OIDC_PROVIDERS_CONFIG environment variable or oidc-config.json must be configured")
	}
	return nil
}

// BuildHandler initializes configuration, storage, domain packages, and HTTP routes
// and returns the root http.Handler without opening a TCP listener.
func BuildHandler(opts Options) (http.Handler, error) {
	if opts.AccessChecker == nil {
		opts.AccessChecker = api.AllowAllAccessChecker{}
	}

	if err := validateStartupEnv(opts.Mode); err != nil {
		return nil, err
	}

	// Configure global slog with context-awareness
	slog.SetDefault(slog.New(&telemetry.ContextHandler{Next: slog.NewTextHandler(os.Stderr, nil)}))

	if err := common.Init(); err != nil {
		return nil, fmt.Errorf("common initialization failed: %w", err)
	}

	needsStorageInit := !(opts.Mode == ModeDesktopLocal && opts.LocalStorage != nil && !opts.LocalStorage.Status(context.Background()).Configured)
	if needsStorageInit {
		if err := storage.InitFromEnv(); err != nil {
			if opts.Mode == ModeServer && fallbackS3Init != nil {
				if s3Err := fallbackS3Init(); s3Err != nil {
					return nil, fmt.Errorf("storage driver initialization failed: %w (s3 fallback failed: %v)", err, s3Err)
				}
			} else {
				return nil, fmt.Errorf("storage driver initialization failed: %w", err)
			}
		}
		companies.Init()
	}

	files.Init()
	banking.Init()

	if opts.Mode != ModeDesktopLocal {
		users.Init()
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
	}

	ctx := context.Background()
	if opts.OnStartup != nil {
		if err := opts.OnStartup(ctx); err != nil {
			return nil, fmt.Errorf("extension startup hook failed: %w", err)
		}
	}

	var (
		oidcRegistry        *users.OIDCRegistry
		sessionTokenManager *auth.SessionTokenManager
	)
	if opts.Mode != ModeDesktopLocal {
		oidcConfigJSON := loadOIDCConfigJSON()
		var err error
		oidcRegistry, err = users.InitOIDCRegistry(ctx, oidcConfigJSON)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize OIDC Registry: %w", err)
		}

		sessionSecret := common.Config().GetConfigString("SESSION_JWT_SECRET")
		sessionTokenManager = auth.NewSessionTokenManager(sessionSecret)
	}

	auditHandler := slog.NewJSONHandler(os.Stdout, nil)
	auditLogger := slog.New(&telemetry.ContextHandler{Next: auditHandler})

	return setupRoutes(auditLogger, oidcRegistry, sessionTokenManager, opts), nil
}

// Run initializes configuration, storage, domain packages, HTTP routes, and
// starts the HTTP server using the provided Options.
func Run(opts Options) {
	handler, err := BuildHandler(opts)
	if err != nil {
		log.Fatalf("Fatal: %v", err)
	}

	port := common.Config().GetPort()
	slog.Info("Starting bokforing secure runtime", "port", port)
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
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
