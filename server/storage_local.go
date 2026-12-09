//go:build !exclude_local

package main

import (
	"log/slog"
	"net/http"

	"bokforing/app"

	"github.com/gorilla/mux"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/local"
)

func init() {
	app.RegisterStorageRouteMounter(func(mainMux *http.ServeMux, sc storage.StorageClient, authMW func(http.Handler) http.Handler) bool {
		lc, ok := sc.(*local.LocalStorageClient)
		if !ok {
			return false
		}
		r := mux.NewRouter()
		if err := local.RegisterRoutes(r, lc, local.DefaultRoutePrefix); err != nil {
			slog.Error("Failed to register local storage HTTP routes", "error", err)
			return true
		}
		mainMux.Handle(local.DefaultRoutePrefix+"/", authMW(r))
		return true
	})
}
