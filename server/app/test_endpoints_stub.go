//go:build !testendpoints

package app

import (
	"context"
	"net/http"

	"bokforing/users"
)

func isTestEndpointsEnabled() bool {
	return false
}

func initTestOIDCRegistry(_ context.Context, oidcRegistry *users.OIDCRegistry) *users.OIDCRegistry {
	return oidcRegistry
}

func registerTestEndpoints(_ *http.ServeMux) {}
