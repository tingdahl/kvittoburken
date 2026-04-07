package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
)

func initFirebaseAuth(ctx context.Context, credentialsFile string) (*auth.Client, error) {
	var opts []option.ClientOption

	// Support direct JSON string injection (best for production containers/secrets)
	if credsJSON := os.Getenv("FIREBASE_CREDENTIALS_JSON"); credsJSON != "" {
		opts = append(opts, option.WithCredentialsJSON([]byte(credsJSON)))
	} else if credentialsFile != "" {
		// Fallback to file path (best for local development/volume mounts)
		opts = append(opts, option.WithCredentialsFile(credentialsFile))
	}

	app, err := firebase.NewApp(ctx, nil, opts...)
	if err != nil {
		return nil, fmt.Errorf("error initializing firebase app: %w", err)
	}

	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("error getting firebase auth client: %w", err)
	}

	log.Println("Successfully initialized Firebase Auth.")
	return client, nil
}

type contextKey string

const userContextKey contextKey = "user"

// upsertUser extracts the email from the decoded token, then checks Postgres.
// If it doesn't exist, it performs an INSERT inside Postgres, utilizing Postgres' native UUID generation.
func upsertUser(db *sql.DB, token *auth.Token) (*User, error) {
	emailInterface, ok := token.Claims["email"]
	if !ok {
		return nil, fmt.Errorf("token payload missing email claim")
	}
	email := emailInterface.(string)

	var u User
	err := db.QueryRow("SELECT id, email, created_at, updated_at FROM users WHERE email = $1", email).
		Scan(&u.ID, &u.Email, &u.CreatedAt, &u.UpdatedAt)

	if err != nil {
		if err == sql.ErrNoRows {
			// Insert new
			err = db.QueryRow(
				"INSERT INTO users (email) VALUES ($1) RETURNING id, email, created_at, updated_at",
				email,
			).Scan(&u.ID, &u.Email, &u.CreatedAt, &u.UpdatedAt)
			if err != nil {
				return nil, fmt.Errorf("could not insert new user: %w", err)
			}
			return &u, nil
		}
		return nil, fmt.Errorf("could not query user by email: %w", err)
	}
	return &u, nil
}

// AuthMiddleware requires a valid Firebase Bearer token and injects the User struct downstream.
func AuthMiddleware(authClient *auth.Client, db *sql.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			idToken := strings.TrimPrefix(authHeader, "Bearer ")
			token, err := authClient.VerifyIDToken(r.Context(), idToken)
			if err != nil {
				http.Error(w, "Unauthorized: Invalid Token", http.StatusUnauthorized)
				return
			}

			// Validate and securely resolve/insert the physical Postgres User mapping
			user, err := upsertUser(db, token)
			if err != nil {
				log.Printf("User resolution failed: %v", err)
				http.Error(w, "Internal Server Error syncing user identity", http.StatusInternalServerError)
				return
			}

			// Embed structured User back into native routing Context
			ctx := context.WithValue(r.Context(), userContextKey, user)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// GetContextUser is a utility for HTTP handlers to rapidly extract the authenticated user.
func GetContextUser(ctx context.Context) *User {
	u, _ := ctx.Value(userContextKey).(*User)
	return u
}
