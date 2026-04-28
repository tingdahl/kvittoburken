package transactions

import (
	"net/http"
)

func HandleRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// List transactions
	mux.Handle("GET /api/transactions", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))

	// Get transaction by ID
	mux.Handle("GET /api/transactions/{id}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))

	// Create transaction
	mux.Handle("POST /api/transactions", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))
}
