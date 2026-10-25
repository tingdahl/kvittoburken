package api

import (
	"log/slog"
	"net/http"

	"bokforing/common"
	"bokforing/companies"
	"bokforing/users"

	"github.com/tingdahl/goutils/cron"
)

// HandleCronRoutes registers scheduled cron / maintenance endpoints.
func HandleCronRoutes(mux *http.ServeMux) {
	registry := cron.NewRegistry()
	registry.Register("02 companies", companies.RunMaintenance)
	registry.Register("01 users", users.RunMaintenance)
	mux.Handle("GET /api/cron", registry.Handler(common.Config().GetCronSecret, slog.Default()))
}
