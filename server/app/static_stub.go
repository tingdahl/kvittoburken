//go:build exclude_static || no_static

package app

import (
	"io/fs"
	"net/http"
)

func initStatic(srv *webServer, staticFS fs.FS, extraConnectSrc ...string) {
	// No static asset directory required in pure API mode
}

func registerStaticRoutes(mainMux *http.ServeMux, srv *webServer) {
	mainMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
}

func getCSPHeader(extraConnectSrc ...string) string {
	return "default-src 'none'; frame-ancestors 'none'"
}
