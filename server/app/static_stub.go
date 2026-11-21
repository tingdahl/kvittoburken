//go:build exclude_static || no_static

package main

import (
	"net/http"
)

func initStatic(srv *webServer) {
	// No static asset directory required in pure API mode
}

func registerStaticRoutes(mainMux *http.ServeMux, srv *webServer) {
	mainMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
}

func getCSPHeader() string {
	return "default-src 'none'; frame-ancestors 'none'"
}
