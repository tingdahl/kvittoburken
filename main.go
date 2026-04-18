package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"

	"bokforing/companies"
	"bokforing/observability"
	"bokforing/publicclouds/gcp"
	"bokforing/secrets"
	"bokforing/storage"
	"bokforing/users"
)

func main() {
	// Configure global slog with context-awareness
	slog.SetDefault(slog.New(&observability.ContextHandler{Next: slog.NewTextHandler(os.Stderr, nil)}))

	var bootstrap bool
	flag.BoolVar(&bootstrap, "bootstrap", false, "Run the database bootstrap initialization sequence")
	flag.Parse()

	if bootstrap {
		slog.Info("Initializing specific Bootstrap protocol (Bucket layouts etc will go here)...")
		gcp.RunBootstrap()

		os.Exit(0)
	}

	if err := storage.Init(); err != nil {
		slog.Error("Storage initialization failed", "error", err)
		os.Exit(1)
	}

	if err := gcp.Init(); err != nil {
		slog.Error("GCP Backend initialization failed", "error", err)
		os.Exit(1)
	}

	companies.Init()
	users.Init()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Initialize OIDC Client
	ctx := context.Background()
	oidcIssuer := os.Getenv("OIDC_ISSUER_URL")
	oidcClientID := os.Getenv("OIDC_CLIENT_ID")
	oidcClientSecret, err := secrets.GetSecret(ctx, "OIDC_CLIENT_SECRET")
	if err != nil {
		slog.Error("Failed to get OIDC_CLIENT_SECRET from secrets", "error", err)
		os.Exit(1)
	}
	if oidcIssuer == "" || oidcClientID == "" || oidcClientSecret == "" {
		slog.Warn("OIDC_ISSUER_URL or OIDC_CLIENT_ID or OIDC_CLIENT_SECRET not set! Authentication will fail.")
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
	if err := http.ListenAndServe(":"+port, corsMiddleware(http.DefaultServeMux)); err != nil {
		slog.Error("Server failed", "error", err)
		os.Exit(1)
	}
}
