package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"net/http"
	"os"
)

func main() {
	var bootstrap bool
	flag.BoolVar(&bootstrap, "bootstrap", false, "Run the database bootstrap initialization sequence")
	flag.Parse()

	if bootstrap {
		log.Println("Initializing specific Bootstrap protocol...")
		adminURL := os.Getenv("ADMIN_DATABASE_URL")
		if adminURL == "" {
			log.Fatal("ADMIN_DATABASE_URL environment variable must be set to run bootstrap protocol.")
		}

		if err := bootstrapDatabase(adminURL); err != nil {
			log.Fatalf("Bootstrap execution failed: %v", err)
		}
		os.Exit(0)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Initialize Database Runtime Protocol
	var db *sql.DB
	var err error
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL != "" {
		db, err = initDB(dbURL)
		if err != nil {
			log.Fatalf("Failed to establish secure database connection. Is the database created? Consider running --bootstrap:\nRoot Cause: %v", err)
		}
		defer db.Close()

		if err := checkSchema(db); err != nil {
			log.Fatalf("Database Structural Desync Identified: %v", err)
		}
	} else {
		log.Println("WARNING: DATABASE_URL not set, skipping database context validation.")
	}

	// Initialize Firebase Auth
	ctx := context.Background()
	authClient, err := initFirebaseAuth(ctx, os.Getenv("FIREBASE_CREDENTIALS"))
	if err != nil {
		log.Printf("Failed to initialize Firebase Auth: %v\n", err)
	}

	// Initialize all HTTP and HTML routing defined in html.go
	setupRoutes(db, authClient)

	log.Printf("Starting bokforing secure runtime on port %s", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatal(err)
	}
}
