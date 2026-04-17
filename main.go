package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"

	"bokforing/publicclouds/gcp"
	"bokforing/storage"
	"bokforing/users"
)

func main() {
	var bootstrap bool
	flag.BoolVar(&bootstrap, "bootstrap", false, "Run the database bootstrap initialization sequence")
	flag.Parse()

	if bootstrap {
		log.Println("Initializing specific Bootstrap protocol (Bucket layouts etc will go here)...")
		gcp.RunBootstrap()

		os.Exit(0)
	}

	if err := storage.Init(); err != nil {
		log.Fatalf("Storage initialization failed: %v", err)
	}

	if err := gcp.Init(); err != nil {
		log.Fatalf("GCP Backend initialization failed: %v", err)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Initialize OIDC Client
	ctx := context.Background()
	oidcIssuer := os.Getenv("OIDC_ISSUER_URL")
	oidcClientID := os.Getenv("OIDC_CLIENT_ID")
	oidcClientSecret := os.Getenv("OIDC_CLIENT_SECRET")
	if oidcIssuer == "" || oidcClientID == "" {
		log.Println("WARNING: OIDC_ISSUER_URL or OIDC_CLIENT_ID not set! Authentication will fail.")
	}

	oidcProvider, err := users.InitOIDCProvider(ctx, oidcIssuer)
	if err != nil {
		log.Printf("Failed to initialize OIDC Provider: %v\n", err)
	}

	// Initialize all HTTP and HTML routing defined in html.go
	setupRoutes(oidcProvider, oidcIssuer, oidcClientID, oidcClientSecret)

	log.Printf("Starting bokforing secure runtime on port %s", port)
	if err := http.ListenAndServe(":"+port, corsMiddleware(http.DefaultServeMux)); err != nil {
		log.Fatal(err)
	}
}
