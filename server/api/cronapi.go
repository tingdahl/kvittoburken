package api

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"

	"bokforing/common"
	"bokforing/companies"
	"bokforing/secrets"
	"bokforing/users"
)

const (
	EnvCronSecret = "CRON_SECRET"
)

var (
	cronSecretMu sync.RWMutex
	cronSecret   string
)

func getCronSecret(ctx context.Context) string {
	cronSecretMu.RLock()
	s := cronSecret
	cronSecretMu.RUnlock()
	if s != "" {
		return s
	}

	cronSecretMu.Lock()
	defer cronSecretMu.Unlock()
	if cronSecret != "" {
		return cronSecret
	}

	if val := os.Getenv(EnvCronSecret); val != "" {
		cronSecret = val
		return cronSecret
	}

	val, err := secrets.GetSecret(ctx, EnvCronSecret)
	if err == nil && val != "" {
		cronSecret = val
		return cronSecret
	}
	return ""
}

// SetCronSecretForTest allows configuring the expected cron secret in tests.
func SetCronSecretForTest(secret string) {
	cronSecretMu.Lock()
	cronSecret = secret
	cronSecretMu.Unlock()
}

// HandleCronRoutes registers scheduled cron / maintenance endpoints.
func HandleCronRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cron", handleCron)
}

func handleCron(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	expectedSecret := getCronSecret(ctx)
	if expectedSecret == "" {
		slog.ErrorContext(ctx, "Cron invocation failed: CRON_SECRET is not configured on server")
		http.Error(w, "Unauthorized: Cron secret not configured", http.StatusUnauthorized)
		return
	}

	provided := ""
	authHeader := r.Header.Get(common.AuthorizationHeader)
	if strings.HasPrefix(authHeader, common.BearerPrefix) {
		provided = strings.TrimPrefix(authHeader, common.BearerPrefix)
	} else if cronKey := r.Header.Get("X-Cron-Key"); cronKey != "" {
		provided = cronKey
	}

	if subtle.ConstantTimeCompare([]byte(provided), []byte(expectedSecret)) != 1 {
		slog.WarnContext(ctx, "Unauthorized cron invocation attempt")
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	slog.InfoContext(ctx, "Starting cron maintenance execution")

	var errs []string

	if err := companies.RunMaintenance(ctx); err != nil {
		slog.ErrorContext(ctx, "Companies maintenance failed", "error", err)
		errs = append(errs, "companies: "+err.Error())
	}

	if err := users.RunMaintenance(ctx); err != nil {
		slog.ErrorContext(ctx, "Users maintenance failed", "error", err)
		errs = append(errs, "users: "+err.Error())
	}

	if len(errs) > 0 {
		http.Error(w, "Maintenance encountered errors", http.StatusInternalServerError)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ok"}`))
}
