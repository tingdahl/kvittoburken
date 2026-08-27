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
	"bokforing/publicclouds/gcp"
	"bokforing/publicclouds/scaleway"
	"bokforing/secrets"
	"bokforing/storage"
	"bokforing/users"
)

const (
	EnvPublicCloud      = "PUBLIC_CLOUD"
	EnvPort             = "PORT"
	EnvOIDCIssuerURL    = "OIDC_ISSUER_URL"
	EnvOIDCClientID     = "OIDC_CLIENT_ID"
	EnvOIDCClientSecret = "OIDC_CLIENT_SECRET"
)

func main() {
	// Configure global slog with context-awareness
	slog.SetDefault(slog.New(&observability.ContextHandler{Next: slog.NewTextHandler(os.Stderr, nil)}))

	var bootstrap bool
	var publicCloud string
	flag.BoolVar(&bootstrap, "bootstrap", false, "Run the database bootstrap initialization sequence")
	flag.StringVar(&publicCloud, "public_cloud", "", "Public cloud to bootstrap (gcp or scaleway)")
	flag.Parse()

	if bootstrap {
		slog.Info("Initializing specific Bootstrap protocol (Bucket layouts etc will go here)...")

		targetCloud := publicCloud
		if targetCloud == "" {
			targetCloud = os.Getenv(EnvPublicCloud)
		}

		switch targetCloud {
		case gcp.ProviderName:
			gcp.RunBootstrap()
		case scaleway.ProviderName:
			scaleway.RunBootstrap()
		default:
			slog.Error("Invalid public cloud specified for bootstrap", "cloud", targetCloud)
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
	switch cloudBackend {
	case gcp.ProviderName:
		if err := gcp.Init(); err != nil {
			slog.Error("GCP Backend initialization failed", "error", err)
			os.Exit(1)
		}
	case scaleway.ProviderName:
		if err := scaleway.Init(); err != nil {
			slog.Error("Scaleway Backend initialization failed", "error", err)
			os.Exit(1)
		}
	default:
		slog.Error("Invalid PUBLIC_CLOUD specified", "cloudBackend", cloudBackend)
		os.Exit(1)
	}

	companies.Init()
	users.Init()
	files.Init()
	banking.Init()

	port := os.Getenv(EnvPort)
	if port == "" {
		port = "8080"
	}

	// Initialize OIDC Client
	ctx := context.Background()
	oidcIssuer := os.Getenv(EnvOIDCIssuerURL)
	oidcClientID := os.Getenv(EnvOIDCClientID)
	
	// Load OIDC_CLIENT_SECRET from Secret Manager (Vault/Scaleway/GCP), fallback to env
	oidcClientSecret := os.Getenv(EnvOIDCClientSecret)
	if secretVal, err := secrets.GetSecret(ctx, EnvOIDCClientSecret); err == nil && secretVal != "" {
		oidcClientSecret = secretVal
		slog.Info("Successfully retrieved OIDC_CLIENT_SECRET from Secret Manager")
	}

	if oidcIssuer == "" || oidcClientID == "" {
		slog.Warn("OIDC_ISSUER_URL or OIDC_CLIENT_ID not set! Authentication will fail.")
	}
	if oidcClientSecret == "" {
		slog.Warn("OIDC_CLIENT_SECRET not set! Code exchange with identity providers will fail.")
	}

	oidcProvider, err := users.InitOIDCProvider(ctx, oidcIssuer)
	if err != nil {
		slog.Error("Failed to initialize OIDC Provider", "error", err)
	}

	auditHandler := slog.NewJSONHandler(os.Stdout, nil)
	auditLogger := slog.New(&observability.ContextHandler{Next: auditHandler})

	// Initialize all HTTP and HTML routing defined in html.go
	setupRoutes(auditLogger, oidcProvider, oidcIssuer, oidcClientID, oidcClientSecret)

	slog.Info("Starting bokforing secure runtime", "port", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		slog.Error("Server failed", "error", err)
		os.Exit(1)
	}
}
