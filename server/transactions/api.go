package transactions

import (
	"log/slog"
	"net/http"

	"bokforing/companies"
	"bokforing/storage"
	"bokforing/users"
)

func HandleRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// Create transaction
	mux.Handle("POST /api/companies/{compid}/transaction", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))
	mux.Handle("DELETE /api/companies/{compid}/transaction", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))

	// Get transaction file
	mux.Handle("GET /api/companies/{compid}/transactions", middleware(http.HandlerFunc(handleGetTransactionsFile)))
}

func handleGetTransactionsFile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetContextUser(ctx)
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

	file := r.URL.Query().Get("file")
	if file == "" {
		http.Error(w, "Missing file parameter", http.StatusBadRequest)
		return
	}

	objectName := companies.TransactionsObjectName(compid)
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for transactions", "error", err)
	}

	// Create a signed URL valid for 1 hour (3600 seconds)
	url, err := client.GetObjectLink(ctx, storage.BucketName, objectName, 60, "")
	if err != nil {
		http.Error(w, "Failed to get file link", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, url, http.StatusTemporaryRedirect)
}
