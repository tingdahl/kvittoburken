package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"

	"bokforing/common"
	"bokforing/secrets"
	"bokforing/storage"
)

const (
	SecretHealthCheckAPIKey = "HEALTHCHECK_API_KEY"
)

var (
	healthCheckAPIKeyMu sync.RWMutex
	healthCheckAPIKey   string
)

type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Error   string `json:"error,omitempty"`
}

func getHealthCheckAPIKey(ctx context.Context) string {
	healthCheckAPIKeyMu.RLock()
	k := healthCheckAPIKey
	healthCheckAPIKeyMu.RUnlock()
	if k != "" {
		return k
	}

	healthCheckAPIKeyMu.Lock()
	defer healthCheckAPIKeyMu.Unlock()
	if healthCheckAPIKey != "" {
		return healthCheckAPIKey
	}

	if val, err := secrets.GetSecret(ctx, SecretHealthCheckAPIKey); err == nil && val != "" {
		healthCheckAPIKey = val
		return healthCheckAPIKey
	}

	return ""
}

// SetHealthCheckAPIKeyForTest allows configuring the expected API key in tests.
func SetHealthCheckAPIKeyForTest(key string) {
	healthCheckAPIKeyMu.Lock()
	healthCheckAPIKey = key
	healthCheckAPIKeyMu.Unlock()
}

// HandleHealthRoutes registers the healthcheck endpoint.
func HandleHealthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/health", handleHealth)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	expectedKey := getHealthCheckAPIKey(ctx)
	if expectedKey == "" {
		slog.ErrorContext(ctx, "Healthcheck invocation failed: HEALTHCHECK_API_KEY is not configured on server")
		http.Error(w, "Unauthorized: Healthcheck API key not configured", http.StatusUnauthorized)
		return
	}

	providedKey := r.Header.Get("X-API-Key")
	if providedKey == "" || subtle.ConstantTimeCompare([]byte(providedKey), []byte(expectedKey)) != 1 {
		slog.WarnContext(ctx, "Unauthorized healthcheck attempt: invalid or missing API key")
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	version := common.GetGitCommit()

	// Check system health
	if err := storage.CheckHealth(ctx); err != nil {
		slog.ErrorContext(ctx, "Healthcheck failed", "error", err)
		w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(HealthResponse{
			Status:  common.HealthStatusNOK,
			Version: version,
			Error:   "Storage backend is unavailable",
		})
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(HealthResponse{
		Status:  common.HealthStatusOK,
		Version: version,
	})
}
