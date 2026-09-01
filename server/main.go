package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"

	"bokforing/banking"
	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
	"bokforing/observability"
	"bokforing/publicclouds"
	"bokforing/secrets"
	"bokforing/siteadmin"
	"bokforing/storage"
	"bokforing/users"
)

const (
	EnvPublicCloud           = "PUBLIC_CLOUD"
	EnvPort                  = "PORT"
	EnvOIDCProvidersConfig   = "OIDC_PROVIDERS_CONFIG"
)

func main() {
	// Configure global slog with context-awareness
	slog.SetDefault(slog.New(&observability.ContextHandler{Next: slog.NewTextHandler(os.Stderr, nil)}))

	var bootstrap bool
	var publicCloud string
	flag.BoolVar(&bootstrap, "bootstrap", false, "Run the database bootstrap initialization sequence")
	flag.StringVar(&publicCloud, "public_cloud", "", "Public cloud to bootstrap (e.g. gcp, scaleway)")
	flag.Parse()

	if bootstrap {
		slog.Info("Initializing specific Bootstrap protocol (Bucket layouts etc will go here)...")

		targetCloud := publicCloud
		if targetCloud == "" {
			targetCloud = os.Getenv(EnvPublicCloud)
		}

		if err := publicclouds.RunBootstrap(targetCloud); err != nil {
			slog.Error("Bootstrap failed", "error", err)
			os.Exit(1)
		}

		os.Exit(0)
	}

	if err := common.Init(); err != nil {
		slog.Error("Common initialization failed", "error", err)
		os.Exit(1)
	}

	if err := storage.Init(); err != nil {
		slog.Error("Storage initialization failed", "error", err)
		os.Exit(1)
	}

	cloudBackend := os.Getenv(EnvPublicCloud)
	if err := publicclouds.InitBackend(cloudBackend); err != nil {
		slog.Error("Cloud Backend initialization failed", "error", err)
		os.Exit(1)
	}

	companies.Init()
	users.Init()
	files.Init()
	banking.Init()
	siteadmin.Init()

	port := os.Getenv(EnvPort)
	if port == "" {
		port = "80"
	}

	// Initialize Multi-Provider OIDC Registry from OIDC_PROVIDERS_CONFIG JSON or oidc-config.json file
	ctx := context.Background()
	oidcConfigJSON := loadOIDCConfigJSON()
	var oidcRegistry *users.OIDCRegistry
	if oidcConfigJSON != "" {
		var err error
		oidcRegistry, err = users.InitOIDCRegistry(ctx, oidcConfigJSON, secrets.GetSecret)
		if err != nil {
			slog.Error("Failed to initialize OIDC Registry", "error", err)
		}
	} else {
		slog.Warn("Neither OIDC_PROVIDERS_CONFIG nor oidc-config.json found! Authentication will be disabled.")
	}

	auditHandler := slog.NewJSONHandler(os.Stdout, nil)
	auditLogger := slog.New(&observability.ContextHandler{Next: auditHandler})

	// Initialize all HTTP and HTML routing defined in html.go
	setupRoutes(auditLogger, oidcRegistry)

	slog.Info("Starting bokforing secure runtime", "port", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		slog.Error("Server failed", "error", err)
		os.Exit(1)
	}
}

func loadOIDCConfigJSON() string {
	if config := os.Getenv(EnvOIDCProvidersConfig); config != "" {
		slog.Info("Loaded OIDC configuration from environment variable " + EnvOIDCProvidersConfig)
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
