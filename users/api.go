package users

import (
	"net/http"
)

func HandleRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// User endpoints go here
}
