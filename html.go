package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"

	"firebase.google.com/go/v4/auth"
)

// setupRoutes initializes all HTTP handlers and static file serving for the application
func setupRoutes(db *sql.DB, authClient *auth.Client) {
	// Provide Frontend Configuration safely
	http.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Outputting the Firebase web configuration
		fmt.Fprintf(w, `{"projectId": "%s", "apiKey": "%s", "authDomain": "%s"}`,
			os.Getenv("FIREBASE_PROJECT_ID"),
			os.Getenv("FIREBASE_API_KEY"),
			os.Getenv("FIREBASE_AUTH_DOMAIN"),
		)
	})

	http.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"status": "ok"}`)
	})

	// Wrap specific authenticated routes under Firebase Identity protocol
	jwtAuth := AuthMiddleware(authClient, db)
	handleCompaniesRoutes(http.DefaultServeMux, db, jwtAuth)
	handleUsersRoutes(http.DefaultServeMux, db, jwtAuth)

	// Serve the statically compiled frontend HTML/JS/CSS UI
	// Attempt to use absolute path for Rockcraft/Docker containers, fallback to local path otherwise
	publicDir := "./client/public"
	if _, err := os.Stat("/app/client/public"); err == nil {
		publicDir = "/app/client/public"
	}
	
	fs := http.FileServer(http.Dir(publicDir))
	http.Handle("/", fs)

	// Single Page Application explicit path bypasses
	http.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, publicDir+"/index.html")
	})
}
