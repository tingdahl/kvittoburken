//go:build testendpoints

package app

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"bokforing/common"
	"bokforing/users"

	"github.com/tingdahl/goutils/auth/mockidp"
)

func isTestEndpointsEnabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("ENABLE_TEST_ENDPOINTS")), "true")
}

func newMockIDPServer() *mockidp.Server {
	appURL := common.Config().GetConfigString("APP_URL")
	apiURL := common.Config().GetConfigString("API_URL")
	if apiURL == "" {
		apiURL = appURL
	}
	port := strings.TrimSpace(common.Config().GetConfigString("PORT"))
	if port == "" {
		port = "8080"
	}
	internalURL := "http://127.0.0.1:" + port

	return mockidp.New(mockidp.Options{
		AuthPathPrefix:  "/api/v1/auth",
		PublicBaseURL:   apiURL,
		InternalBaseURL: internalURL,
		AppURL:          appURL,
		DefaultReturnTo: "/",
		DefaultEmail:    "admin@kvittoburken.test",
		DefaultName:     "Test Admin",
		CodeSecret: func() string {
			return common.Config().GetConfigString("SESSION_JWT_SECRET")
		},
	})
}

func initTestOIDCRegistry(ctx context.Context, oidcRegistry *users.OIDCRegistry) *users.OIDCRegistry {
	if !isTestEndpointsEnabled() {
		return oidcRegistry
	}
	srv := newMockIDPServer()
	if !srv.ShouldUseMockRegistry(oidcRegistry) {
		return oidcRegistry
	}
	secret := common.Config().GetConfigString("SESSION_JWT_SECRET")
	mockReg, err := srv.InitOIDCRegistry(ctx, secret)
	if err != nil {
		slog.Error("Failed to initialize mock OIDC registry", "error", err)
		return oidcRegistry
	}
	slog.Warn("Mock OIDC IdP registry enabled for test endpoints")
	return mockReg
}

func registerTestEndpoints(mux *http.ServeMux) {
	if !isTestEndpointsEnabled() {
		return
	}
	slog.Warn("Registering mock OIDC test endpoints at /api/test/mock-idp/...")
	newMockIDPServer().RegisterRoutes(mux)
}
