package users

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"bokforing/common"
	"bokforing/telemetry"

	"github.com/coreos/go-oidc/v3/oidc"
)

type AuthProviderConfig struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Icon         string   `json:"icon,omitempty"`
	Issuer       string   `json:"issuer"`
	ClientID     string   `json:"client_id"`
	SecretName   string   `json:"secret_name,omitempty"`
	ClientSecret string   `json:"client_secret,omitempty"`
	RedirectPath string   `json:"redirect_path,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
}

type OIDCConfigPayload struct {
	AuthProviders []AuthProviderConfig `json:"auth_providers"`
}

type RegisteredProvider struct {
	Config       AuthProviderConfig
	Provider     *oidc.Provider
	Verifier     *oidc.IDTokenVerifier
	ClientSecret string
}

type OIDCRegistry struct {
	Providers []RegisteredProvider
}

// GetProviderByID returns a registered provider by its ID.
func (r *OIDCRegistry) GetProviderByID(id string) *RegisteredProvider {
	if r == nil {
		return nil
	}
	for i := range r.Providers {
		if r.Providers[i].Config.ID == id {
			return &r.Providers[i]
		}
	}
	return nil
}

// GetProviderByClientID returns a registered provider matching a ClientID.
func (r *OIDCRegistry) GetProviderByClientID(clientID string) *RegisteredProvider {
	if r == nil {
		return nil
	}
	for i := range r.Providers {
		if r.Providers[i].Config.ClientID == clientID {
			return &r.Providers[i]
		}
	}
	return nil
}

// InitOIDCRegistry initializes all OIDC providers defined in OIDC_PROVIDERS_CONFIG JSON.
func InitOIDCRegistry(ctx context.Context, configJSON string, secretGetter func(ctx context.Context, name string) (string, error)) (*OIDCRegistry, error) {
	if strings.TrimSpace(configJSON) == "" {
		return nil, fmt.Errorf("OIDC_PROVIDERS_CONFIG is empty")
	}

	var payload OIDCConfigPayload
	if err := json.Unmarshal([]byte(configJSON), &payload); err != nil {
		return nil, fmt.Errorf("failed to parse OIDC_PROVIDERS_CONFIG JSON: %w", err)
	}

	if len(payload.AuthProviders) == 0 {
		return nil, fmt.Errorf("OIDC_PROVIDERS_CONFIG contains no auth_providers")
	}

	registry := &OIDCRegistry{}
	for _, p := range payload.AuthProviders {
		if p.ID == "" || p.Issuer == "" || p.ClientID == "" {
			return nil, fmt.Errorf("invalid provider config: id, issuer, and client_id are required (got id=%q, issuer=%q)", p.ID, p.Issuer)
		}

		provider, err := oidc.NewProvider(ctx, p.Issuer)
		if err != nil {
			return nil, fmt.Errorf("error initializing OIDC provider %q (%s): %w", p.ID, p.Issuer, err)
		}

		verifier := provider.Verifier(&oidc.Config{ClientID: p.ClientID})
		clientSecret := p.ClientSecret

		if p.SecretName != "" {
			if secretGetter != nil {
				if secretVal, err := secretGetter(ctx, p.SecretName); err == nil && secretVal != "" {
					clientSecret = secretVal
					slog.Info("Retrieved client secret from Secret Manager", "provider", p.ID, "secret_name", p.SecretName)
				} else if err != nil {
					slog.Warn("Failed to fetch secret from Secret Manager", "provider", p.ID, "secret_name", p.SecretName, "error", err)
				}
			}
			if clientSecret == "" {
				if envVal := os.Getenv(p.SecretName); envVal != "" {
					clientSecret = envVal
					slog.Info("Loaded client secret from environment variable", "provider", p.ID, "secret_name", p.SecretName)
				}
			}
		}

		regP := RegisteredProvider{
			Config:       p,
			Provider:     provider,
			Verifier:     verifier,
			ClientSecret: clientSecret,
		}
		registry.Providers = append(registry.Providers, regP)
		slog.Info("Successfully registered OIDC provider", "id", p.ID, "issuer", p.Issuer, "client_id", p.ClientID)
	}

	return registry, nil
}

type contextKey string

const userContextKey contextKey = "user"

func upsertUser(token *oidc.IDToken, providerID string) (*User, error) {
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

	// Strictly require email verification
	if claims.EmailVerified != nil && !*claims.EmailVerified {
		return nil, fmt.Errorf("email address %q is not verified by provider %q", claims.Email, providerID)
	}

	subjectID := token.Subject
	if subjectID == "" {
		return nil, fmt.Errorf("token payload missing sub (subject ID) claim")
	}

	usersAPI := GetUsersClient()
	var user *User

	// 1. Check if user exists by linked provider identity or subject ID
	if existingUser := usersAPI.GetUserByIdentity(providerID, subjectID); existingUser != nil {
		user = existingUser
		// Update email if changed
		if user.Email != claims.Email {
			_ = usersAPI.UpdateUserEmail(user.ID, claims.Email)
			user.Email = claims.Email
		}
	} else if existingUser := usersAPI.GetUserByEmail(claims.Email); existingUser != nil {
		// 2. Not found by provider identity, but verified email matches existing user: Link provider identity
		if err := usersAPI.LinkUserIdentity(existingUser.ID, providerID, subjectID); err != nil {
			slog.Warn("Failed to link identity to existing user", "error", err, "email", claims.Email, "provider", providerID)
		}
		user = usersAPI.GetUserByID(existingUser.ID)
		if user == nil {
			user = existingUser
		}
		slog.Info("Linked existing user email to new OIDC provider", "email", claims.Email, "provider", providerID, "sub", subjectID)
	} else {
		// 3. New user
		if err := usersAPI.AddUserWithIdentity(claims.Email, subjectID, providerID, subjectID); err != nil {
			return nil, fmt.Errorf("could not insert new user: %w", err)
		}
		user = usersAPI.GetUserByID(subjectID)
	}

	if user != nil {
		user.Name = claims.Name
		user.Issuer = token.Issuer
		user.OIDCSub = subjectID
	}

	return user, nil
}

// AuthMiddleware requires a valid OIDC Bearer token verified against registered providers.
func AuthMiddleware(auditLogger *slog.Logger, registry *OIDCRegistry) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get(common.AuthorizationHeader)
			if authHeader == "" || !strings.HasPrefix(authHeader, common.BearerPrefix) {
				http.Error(w, common.Unauthorized, http.StatusUnauthorized)
				return
			}

			idTokenString := strings.TrimPrefix(authHeader, common.BearerPrefix)
			if registry == nil || len(registry.Providers) == 0 {
				slog.ErrorContext(r.Context(), "No OIDC providers registered")
				http.Error(w, "Unauthorized: OIDC authentication not configured", http.StatusUnauthorized)
				return
			}

			var verifiedToken *oidc.IDToken
			var matchedProvider *RegisteredProvider

			// Verify token against registered providers
			for i := range registry.Providers {
				p := &registry.Providers[i]
				token, err := p.Verifier.Verify(r.Context(), idTokenString)
				if err == nil {
					verifiedToken = token
					matchedProvider = p
					break
				}
			}

			if verifiedToken == nil {
				slog.ErrorContext(r.Context(), "Token verification failed against all configured providers")
				http.Error(w, "Unauthorized: Invalid Token", http.StatusUnauthorized)
				return
			}

			// Validate and securely resolve/link the user mapping
			user, err := upsertUser(verifiedToken, matchedProvider.Config.ID)
			if err != nil {
				slog.ErrorContext(r.Context(), "User resolution failed", "error", err)
				http.Error(w, "Internal Server Error syncing user identity", http.StatusInternalServerError)
				return
			}

			// Embed structured User back into native routing Context and telemetry context
			ctx := telemetry.WithUser(r.Context(), user.ID, user.Email)
			ctx = WithUser(ctx, user)
			auditLogger.InfoContext(ctx, "User authenticated", "provider", matchedProvider.Config.ID, "email", user.Email)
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
		ctx = telemetry.WithUserMetadata(ctx, u.ID, u.Email, u.Name, u.Issuer, u.OIDCSub)
	}
	return context.WithValue(ctx, userContextKey, u)
}
