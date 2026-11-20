package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"bokforing/banking"
	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
	"bokforing/siteadmin"
	"bokforing/users"

	"github.com/tingdahl/goutils/auth"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/telemetry"
)

var fallbackS3Init func() error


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

func main() {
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

	port := common.Config().GetPort()

	// Initialize Multi-Provider OIDC Registry from OIDC_PROVIDERS_CONFIG JSON or oidc-config.json file
	ctx := context.Background()
	oidcConfigJSON := loadOIDCConfigJSON()
	oidcRegistry, err := users.InitOIDCRegistry(ctx, oidcConfigJSON)
	if err != nil {
		log.Fatalf("Failed to initialize OIDC Registry: %v", err)
	}


	sessionSecret := common.Config().GetConfigString("SESSION_JWT_SECRET")
	sessionTokenManager := auth.NewSessionTokenManager(sessionSecret)

	auditHandler := slog.NewJSONHandler(os.Stdout, nil)
	auditLogger := slog.New(&telemetry.ContextHandler{Next: auditHandler})

	// Initialize all HTTP and HTML routing defined in html.go
	setupRoutes(auditLogger, oidcRegistry, sessionTokenManager)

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
