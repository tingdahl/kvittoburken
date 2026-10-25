package api

import (
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"

	"bokforing/common"

	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/version"
)

type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Error   string `json:"error,omitempty"`
}

// HandleHealthRoutes registers the healthcheck endpoint.
func HandleHealthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/health", handleHealth)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	expectedKey := common.Config().GetHealthCheckAPIKey()
	providedKey := r.Header.Get("X-API-Key")
	if providedKey == "" || subtle.ConstantTimeCompare([]byte(providedKey), []byte(expectedKey)) != 1 {
		slog.WarnContext(ctx, "Unauthorized healthcheck attempt: invalid or missing API key")
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	ver := version.GetGitCommit()

	// Check system health
	if err := storage.CheckHealth(ctx); err != nil {
		slog.ErrorContext(ctx, "Healthcheck failed", "error", err)
		w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(HealthResponse{
			Status:  common.HealthStatusNOK,
			Version: ver,
			Error:   "Storage backend is unavailable",
		})
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(HealthResponse{
		Status:  common.HealthStatusOK,
		Version: ver,
	})
}
