package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"bokforing/companies"
	"bokforing/storage"
	"bokforing/users"
)

func HandleTransactionRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// Create transaction
	mux.Handle("POST /api/v1/companies/{compid}/transaction", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))
	mux.Handle("DELETE /api/v1/companies/{compid}/transaction/{transactionid}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))
	mux.Handle("PUT /api/v1/companies/{compid}/transaction/{transactionid}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))

	mux.Handle("POST /api/v1/companies/{compid}/account", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))
	mux.Handle("DELETE /api/v1/companies/{compid}/account/{accountid}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))
	mux.Handle("PUT /api/v1/companies/{compid}/account/{accountid}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))

	// transactions.pb
	mux.Handle("GET /api/v1/companies/{compid}/transactions", middleware(http.HandlerFunc(handleGetTransactionsFile)))
	// accounts.pb
	mux.Handle("GET /api/v1/companies/{compid}/accounts", middleware(http.HandlerFunc(handleGetAccountsFile)))
}

type objectNameCreator func(compid string) string

func handleGetFile(objectNameCreator objectNameCreator, w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	compid := r.PathValue("compid")
	if compid == "" {
		http.Error(w, "Missing company ID", http.StatusBadRequest)
		return
	}

	hasReadAccess := false
	for _, right := range user.CompanyRights {
		if right.CompanyID == compid && right.Role.MayRead() {
			hasReadAccess = true
			break
		}
	}
	if !hasReadAccess {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for transactions", "error", err)
		http.Error(w, "Failed to create storage client", http.StatusInternalServerError)
		return
	}

	// Create a signed URL valid for 1 hour (3600 seconds)
	url, err := client.GetObjectLink(ctx, storage.BucketName, objectNameCreator(compid), 60, "")
	if err != nil {
		http.Error(w, "Failed to get file link", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"url": url})
}

func handleGetTransactionsFile(w http.ResponseWriter, r *http.Request) {
	handleGetFile(companies.TransactionsObjectName, w, r)
}

func handleGetAccountsFile(w http.ResponseWriter, r *http.Request) {
	handleGetFile(companies.AccountsObjectName, w, r)
}
