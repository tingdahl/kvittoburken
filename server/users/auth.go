package users

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	osuser "os/user"
	"strings"

	"github.com/tingdahl/goutils/auth"
	"github.com/tingdahl/goutils/telemetry"
)

type AuthProviderConfig = auth.AuthProviderConfig
type RegisteredProvider = auth.RegisteredProvider
type OIDCRegistry = auth.OIDCRegistry

// InitOIDCRegistry initializes all OIDC providers defined in OIDC_PROVIDERS_CONFIG JSON.
func InitOIDCRegistry(ctx context.Context, configJSON string) (*auth.OIDCRegistry, error) {
	return auth.InitOIDCRegistry(ctx, configJSON)
}

type UserResolver struct {
	usersAPI *UsersClient
}

func (ur *UserResolver) ResolveIdentity(ctx context.Context, identity auth.UserIdentity) (context.Context, error) {
	if identity.Email == "" {
		return nil, fmt.Errorf("token payload missing email claim")
	}

	if !identity.EmailVerified {
		return nil, fmt.Errorf("email address %q is not verified by provider %q", identity.Email, identity.ProviderID)
	}

	subjectID := identity.Subject
	if subjectID == "" {
		return nil, fmt.Errorf("token payload missing sub (subject ID) claim")
	}

	usersAPI := ur.usersAPI
	if usersAPI == nil {
		usersAPI = GetUsersClient()
	}

	var user *User

	// 1. Check if user exists by linked provider identity or subject ID
	if existingUser := usersAPI.GetUserByIdentity(identity.ProviderID, subjectID); existingUser != nil {
		user = existingUser
		// Update email if changed
		if user.Email != identity.Email {
			_ = usersAPI.UpdateUserEmail(user.ID, identity.Email)
			user.Email = identity.Email
		}
	} else if existingUser := usersAPI.GetUserByEmail(identity.Email); existingUser != nil {
		// 2. Not found by provider identity, but verified email matches existing user: Link provider identity
		if err := usersAPI.LinkUserIdentity(existingUser.ID, identity.ProviderID, subjectID); err != nil {
			slog.Warn("Failed to link identity to existing user", "error", err, "email", identity.Email, "provider", identity.ProviderID)
		}
		user = usersAPI.GetUserByID(existingUser.ID)
		if user == nil {
			user = existingUser
		}
		slog.Info("Linked existing user email to new OIDC provider", "email", identity.Email, "provider", identity.ProviderID, "sub", subjectID)
	} else {
		// 3. New user
		if err := usersAPI.AddUserWithIdentity(identity.Email, subjectID, identity.ProviderID, subjectID); err != nil {
			return nil, fmt.Errorf("could not insert new user: %w", err)
		}
		user = usersAPI.GetUserByID(subjectID)
	}

	if user != nil {
		user.Name = identity.Name
		user.Issuer = identity.Issuer
		user.OIDCSub = subjectID
	}

	return WithUser(ctx, user), nil
}

func (ur *UserResolver) ResolveSessionUser(ctx context.Context, claims *auth.UserSessionClaims) (context.Context, error) {
	if claims.Sub == "" {
		return nil, fmt.Errorf("session token missing sub claim")
	}

	usersAPI := ur.usersAPI
	if usersAPI == nil {
		usersAPI = GetUsersClient()
	}

	user := usersAPI.GetUserByID(claims.Sub)
	if user == nil {
		return nil, fmt.Errorf("user not found for session sub: %s", claims.Sub)
	}

	user.Issuer = claims.Provider
	user.OIDCSub = claims.Sub

	return WithUser(ctx, user), nil
}

// GetResolver returns a UserResolver wired to the active UsersClient.
func GetResolver() *UserResolver {
	return &UserResolver{usersAPI: GetUsersClient()}
}

// SessionAuthMiddleware requires a valid application session Bearer token.
func SessionAuthMiddleware(auditLogger *slog.Logger, sessionTokenManager *auth.SessionTokenManager) func(http.Handler) http.Handler {
	return auth.SessionAuthMiddleware(sessionTokenManager, GetResolver(), auditLogger)
}

func formatOSUserDisplayName(displayName, username string) string {
	// Linux /etc/passwd GECOS fields often contain trailing commas (e.g. "Jane Doe,,,").
	firstSegment := strings.TrimSpace(strings.SplitN(displayName, ",", 2)[0])
	if firstSegment != "" {
		return firstSegment
	}
	trimmedUser := strings.TrimSpace(username)
	if idx := strings.LastIndex(trimmedUser, "\\"); idx >= 0 {
		trimmedUser = strings.TrimSpace(trimmedUser[idx+1:])
	}
	return trimmedUser
}

func resolveLocalUserName() string {
	if u, err := osuser.Current(); err == nil && u != nil {
		if name := formatOSUserDisplayName(u.Name, u.Username); name != "" {
			return name
		}
	}
	for _, envKey := range []string{"USER", "USERNAME"} {
		if name := formatOSUserDisplayName("", os.Getenv(envKey)); name != "" {
			return name
		}
	}
	return "Lokal användare"
}

// LocalSingleUserMiddleware injects a synthetic single-user local administrator
// into the request context without requiring OIDC or JWT authentication.
func LocalSingleUserMiddleware() func(http.Handler) http.Handler {
	displayName := resolveLocalUserName()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			localUser := &User{
				ID:              "local-user",
				Name:            displayName,
				LocalSingleUser: true,
			}
			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), localUser)))
		})
	}
}

type contextKey string

const userContextKey contextKey = "user"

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

// SanitizeReturnTo validates and canonicalizes a return_to URL to prevent open redirect
// and token-leakage vulnerabilities.
func SanitizeReturnTo(returnTo, appURL string, fallbackPath ...string) string {
	return auth.SanitizeReturnTo(returnTo, appURL, fallbackPath...)
}

