package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"bokforing/companies"
	"bokforing/storage"
	"bokforing/transactions"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func HandleTransactionRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// Create transaction
	mux.Handle("POST /api/v1/companies/{compid}/transaction", middleware(http.HandlerFunc(handleCreateTransaction)))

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

	compid, ok := GetCompanyID(w, r)
	if !ok {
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

func handleCreateTransaction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	compid, ok := GetCompanyID(w, r)
	if !ok {
		return
	}

	if !user.MayWriteCompany(compid) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusInternalServerError)
		return
	}

	var req transactions.TransactionRowProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	// Validate date
	if req.DateId <= 0 {
		WriteValidationError(w, "ERROR_DATE_REQUIRED", "Transaction date is required")
		return
	}
	if _, err := transactions.DateIntToTime(req.DateId); err != nil {
		WriteValidationError(w, "ERROR_INVALID_DATE", "Invalid transaction date")
		return
	}

	// Validate description
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		WriteValidationError(w, "ERROR_DESCRIPTION_REQUIRED", "Description is required")
		return
	}

	// Validate columns
	if len(req.Columns) < 2 {
		WriteValidationError(w, "ERROR_MIN_ROWS_REQUIRED", "Transaction requires at least two account splits")
		return
	}

	var sum int64 = 0
	nonZeroCount := 0
	for _, val := range req.Columns {
		if val != 0 {
			nonZeroCount++
			sum += val
		}
	}

	if nonZeroCount < 2 {
		WriteValidationError(w, "ERROR_MIN_ROWS_REQUIRED", "Transaction requires at least two non-zero account splits")
		return
	}

	if sum != 0 {
		WriteValidationError(w, "ERROR_NOT_BALANCED", "Transaction debits and credits must be balanced")
		return
	}

	txDoc := transactions.CreateTransactions(ctx, compid)
	createdRow, err := txDoc.AddTransactionRow(ctx, &req, user.ID)
	if err != nil {
		slog.Error("Failed to add transaction row", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusCreated)
	data, err := proto.Marshal(createdRow)
	if err != nil {
		slog.Error("Failed to marshal created transaction", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Write(data)
}
