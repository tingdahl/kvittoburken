package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
)

func handleCompaniesRoutes(mux *http.ServeMux, db *sql.DB, middleware func(http.Handler) http.Handler) {
	// Group routes securely under middleware
	mux.Handle("GET /api/companies", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := GetContextUser(r.Context())
		
		rows, err := db.Query(`
			SELECT c.id, c.name, c.created_at, c.updated_at 
			FROM companies c
			JOIN company_users cu ON c.id = cu.company_id
			WHERE cu.user_id = $1
		`, user.ID)
		if err != nil {
			http.Error(w, "Error querying companies", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var companies []Company
		for rows.Next() {
			var c Company
			if err := rows.Scan(&c.ID, &c.Name, &c.CreatedAt, &c.UpdatedAt); err != nil {
				continue
			}
			companies = append(companies, c)
		}
		
		// If slice is nil, JSON encodes as null instead of empty array. Fix this nicely:
		if companies == nil {
			companies = []Company{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(companies)
	})))

	mux.Handle("POST /api/companies", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := GetContextUser(r.Context())

		var payload struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Name == "" || len(payload.Name) > 40 {
			http.Error(w, "Invalid request payload or name exceeds 40 characters", http.StatusBadRequest)
			return
		}

		// Begin nested transaction to ensure entire logical entity commits perfectly or rolls back
		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			http.Error(w, "Internal transaction error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback()

		var newCompany Company
		err = tx.QueryRow(`
			INSERT INTO companies (name) VALUES ($1)
			RETURNING id, name, created_at, updated_at
		`, payload.Name).Scan(&newCompany.ID, &newCompany.Name, &newCompany.CreatedAt, &newCompany.UpdatedAt)
		if err != nil {
			http.Error(w, "Error creating company", http.StatusInternalServerError)
			return
		}

		_, err = tx.Exec(`
			INSERT INTO company_users (company_id, user_id, role)
			VALUES ($1, $2, $3)
		`, newCompany.ID, user.ID, RoleAdmin)
		if err != nil {
			http.Error(w, "Error mapping privileges", http.StatusInternalServerError)
			return
		}

		if err := tx.Commit(); err != nil {
			http.Error(w, "Transaction commit failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(newCompany)
	})))

	mux.Handle("GET /api/companies/{id}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := GetContextUser(r.Context())
		companyID := r.PathValue("id")

		var c Company
		err := db.QueryRow(`
			SELECT c.id, c.name, c.created_at, c.updated_at 
			FROM companies c
			JOIN company_users cu ON c.id = cu.company_id
			WHERE c.id = $1 AND cu.user_id = $2
		`, companyID, user.ID).Scan(&c.ID, &c.Name, &c.CreatedAt, &c.UpdatedAt)

		if err == sql.ErrNoRows {
			http.Error(w, "Company not found", http.StatusNotFound)
			return
		} else if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(c)
	})))

	mux.Handle("DELETE /api/companies/{id}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := GetContextUser(r.Context())
		companyID := r.PathValue("id")

		// Pre-flight check: Is the user securely listed as RoleAdmin natively in Postgres?
		var role string
		err := db.QueryRow(`SELECT role FROM company_users WHERE user_id = $1 AND company_id = $2`, user.ID, companyID).Scan(&role)
		if err == sql.ErrNoRows {
			http.Error(w, "Not found", http.StatusNotFound)
			return
		} else if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if Role(role) != RoleAdmin {
			http.Error(w, "Unauthorized: Requires absolute Admin role to dismantle entity safely.", http.StatusForbidden)
			return
		}

		// Delete. We rely on standard Postgres ON DELETE CASCADE to rip out all the company_users mapping and accounts flawlessly!
		_, err = db.Exec("DELETE FROM companies WHERE id = $1", companyID)
		if err != nil {
			http.Error(w, "Internal server error removing company", http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	})))
}
