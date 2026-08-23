package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"bokforing/companies"
	"bokforing/storage"
	"bokforing/transactions"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func HandleTransactionRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// Create transactions (batch)
	mux.Handle("POST /api/v1/companies/{compid}/transactions", middleware(http.HandlerFunc(handleCreateTransactions)))
	mux.Handle("PUT /api/v1/companies/{compid}/transaction/{transactionid}", middleware(http.HandlerFunc(handleUpdateTransaction)))
	mux.Handle("DELETE /api/v1/companies/{compid}/transaction/{transactionid}", middleware(http.HandlerFunc(handleDeleteTransaction)))

	mux.Handle("POST /api/v1/companies/{compid}/account", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))
	mux.Handle("DELETE /api/v1/companies/{compid}/account/{accountid}", middleware(http.HandlerFunc(handleDeleteAccount)))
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

func handleCreateTransactions(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusInternalServerError)
		return
	}

	var req transactions.TransactionTableProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	txDoc := transactions.CreateTransactionsClient(ctx, compid)
	createdRows, err := txDoc.AddTransactionRows(ctx, req.Rows, userid)
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to add transaction rows", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	resp := &transactions.TransactionTableProto{
		Rows: createdRows,
	}

	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusCreated)
	data, err := proto.Marshal(resp)
	if err != nil {
		slog.Error("Failed to marshal created transactions response", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Write(data)
}

func handleUpdateTransaction(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}

	txID, ok := GetTransactionID(w, r)
	if !ok {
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

	ctx := r.Context()
	req.TransactionId = txID
	txDoc := transactions.CreateTransactionsClient(ctx, compid)

	if txID == transactions.InitialBalanceTransactionID {
		savedRow, err := txDoc.SetInitialBalance(ctx, &req, userid)
		if err != nil {
			if WriteDomainValidationError(w, err) {
				return
			}
			slog.Error("Failed to update initial balance", "company_id", compid, "error", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/x-protobuf")
		data, err := proto.Marshal(savedRow)
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		w.Write(data)
		return
	}

	savedRow, err := txDoc.UpdateTransaction(ctx, &req, userid)
	if err != nil {
		if errors.Is(err, transactions.ErrTransactionNotFound) {
			http.Error(w, "Transaction not found", http.StatusNotFound)
			return
		}
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to update transaction", "company_id", compid, "transaction_id", txID, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/x-protobuf")
	data, err := proto.Marshal(savedRow)
	if err != nil {
		slog.Error("Failed to marshal update transaction response", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Write(data)
}

func handleDeleteTransaction(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}

	ctx := r.Context()
	txID, ok := GetTransactionID(w, r)
	if !ok {
		return
	}

	txDoc := transactions.CreateTransactionsClient(ctx, compid)
	err := txDoc.DeleteTransaction(ctx, txID, userid)
	if err != nil {
		if errors.Is(err, transactions.ErrTransactionNotFound) {
			http.Error(w, "Transaction not found", http.StatusNotFound)
			return
		}
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to delete transaction", "company_id", compid, "transaction_id", txID, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	permitted, compid, _ := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}

	ctx := r.Context()
	accID, ok := GetAccountID(w, r)
	if !ok {
		return
	}

	accountsDoc, err := transactions.CreateAccountsClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounts client", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	txDoc := transactions.CreateTransactionsClient(ctx, compid)
	err = accountsDoc.DeleteAccount(ctx, accID, txDoc)
	if err != nil {
		if errors.Is(err, transactions.ErrAccountNotFound) {
			http.Error(w, "Account not found", http.StatusNotFound)
			return
		}
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to delete account", "company_id", compid, "account_id", accID, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}
