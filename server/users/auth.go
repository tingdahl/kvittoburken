package users

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"bokforing/observability"

	"github.com/coreos/go-oidc/v3/oidc"
)

// initOIDCProvider sets up the OIDC provider (auto-discovers JWKS keys from issuer URL)
func InitOIDCProvider(ctx context.Context, issuer string) (*oidc.Provider, error) {
	if issuer == "" {
		return nil, fmt.Errorf("OIDC issuer string cannot be empty")
	}

	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, fmt.Errorf("error initializing OIDC provider from %s: %w", issuer, err)
	}

	slog.Info("Successfully initialized OIDC Provider", "issuer", issuer)
	return provider, nil
}

type contextKey string

const userContextKey contextKey = "user"

func upsertUser(token *oidc.IDToken) (*User, error) {
	var claims struct {
		Email         string `json:"email"`
		EmailVerified *bool  `json:"email_verified"`
		Name          string `json:"name"`
	}

	if err := token.Claims(&claims); err != nil {
		return nil, fmt.Errorf("failed to parse claims: %w", err)
	}

	if claims.Email == "" {
		return nil, fmt.Errorf("token payload missing email claim")
	}

	if claims.EmailVerified != nil && !*claims.EmailVerified {
		return nil, fmt.Errorf("email address %q is not verified by provider", claims.Email)
	}

	subjectID := token.Subject
	if subjectID == "" {
		return nil, fmt.Errorf("token payload missing sub (subject ID) claim")
	}

	usersAPI := GetUsers()

	var user *User
	// 1. Check if ID is present
	if existingUser := usersAPI.GetUserByID(subjectID); existingUser != nil {
		// Found by ID. Ensure email matches
		if existingUser.Email != claims.Email {
			if err := usersAPI.UpdateUserEmail(subjectID, claims.Email); err != nil {
				return nil, fmt.Errorf("failed to update user email: %w", err)
			}
			user = usersAPI.GetUserByID(subjectID)
		} else {
			user = existingUser
		}
	} else if existingUser := usersAPI.GetUserByEmail(claims.Email); existingUser != nil {
		// 2. ID not found, check if email is present
		// If the user's explicit ID was not previously set, attach the Google sub identity securely
		if existingUser.ID == "" {
			if err := usersAPI.UpdateUserID(claims.Email, subjectID); err != nil {
				return nil, fmt.Errorf("failed to update user ID: %w", err)
			}
			user = usersAPI.GetUserByID(subjectID)
		} else {
			// If ID diverges but email matches, gracefully return the active entity mapped to that email
			user = existingUser
		}
	} else {
		// 3. Neither ID nor Email is found. Create new identity.
		if err := usersAPI.AddUser(claims.Email, subjectID); err != nil {
			return nil, fmt.Errorf("could not insert new user: %w", err)
		}
		user = usersAPI.GetUserByID(subjectID)
	}

	if user != nil {
		user.Name = claims.Name
		user.Issuer = token.Issuer
	}

	return user, nil
}

// AuthMiddleware requires a valid OIDC Bearer token and injects the UserProtoRow struct downstream.
func AuthMiddleware(auditLogger *slog.Logger, provider *oidc.Provider, clientID string) func(http.Handler) http.Handler {
	verifier := provider.Verifier(&oidc.Config{ClientID: clientID})

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			idTokenString := strings.TrimPrefix(authHeader, "Bearer ")
			token, err := verifier.Verify(r.Context(), idTokenString)
			if err != nil {
				slog.ErrorContext(r.Context(), "Token verification failed", "error", err)
				http.Error(w, "Unauthorized: Invalid Token", http.StatusUnauthorized)
				return
			}

			// Validate and securely resolve/insert the user mapping
			user, err := upsertUser(token)
			if err != nil {
				slog.ErrorContext(r.Context(), "User resolution failed", "error", err)
				http.Error(w, "Internal Server Error syncing user identity", http.StatusInternalServerError)
				return
			}

			// Embed structured User back into native routing Context and observability context
			ctx := observability.WithUser(r.Context(), user.ID, user.Email)
			ctx = WithUser(ctx, user)
			auditLogger.InfoContext(ctx, "User authenticated")
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// GetUser is a utility for HTTP handlers to rapidly extract the authenticated user.
func GetUser(ctx context.Context) *User {
	u, _ := ctx.Value(userContextKey).(*User)
	return u
}

// WithUser injects an authenticated User into the context
func WithUser(ctx context.Context, u *User) context.Context {
	if u != nil {
		ctx = observability.WithUserMetadata(ctx, u.ID, u.Email, u.Name, u.Issuer)
	}
	return context.WithValue(ctx, userContextKey, u)
}
