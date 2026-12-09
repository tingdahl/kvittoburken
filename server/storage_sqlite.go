//go:build sqlite && !exclude_sqlite

package main

import (
	"log/slog"
	"net/http"

	"bokforing/app"

	"github.com/gorilla/mux"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/sqlite"
)

func init() {
	app.RegisterStorageRouteMounter(func(mainMux *http.ServeMux, sc storage.StorageClient, authMW func(http.Handler) http.Handler) bool {
		sqc, ok := sc.(*sqlite.SQLiteStorageClient)
		if !ok {
			return false
		}
		r := mux.NewRouter()
		if err := sqlite.RegisterRoutes(r, sqc, sqlite.DefaultRoutePrefix); err != nil {
			slog.Error("Failed to register sqlite storage HTTP routes", "error", err)
			return true
		}
		mainMux.Handle(sqlite.DefaultRoutePrefix+"/", authMW(r))
		return true
	})
}
