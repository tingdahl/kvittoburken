package main

import (
	"database/sql"
	"net/http"
)

func handleUsersRoutes(mux *http.ServeMux, db *sql.DB, middleware func(http.Handler) http.Handler) {
	mux.Handle("DELETE /api/users/me", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := GetContextUser(r.Context())
		
		// Set delete_at parameter to +60 seconds securely 
		_, err := db.Exec(`UPDATE users SET delete_at = NOW() + INTERVAL '60 seconds' WHERE id = $1`, user.ID)
		if err != nil {
			http.Error(w, "Error marking account for scheduled deletion", http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})))
}
