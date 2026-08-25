package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"bokforing/accounting"
	"bokforing/banking"
	"bokforing/storage"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func HandleAccountingRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// Create transactions (batch)
	mux.Handle("POST /api/v1/companies/{compid}/transactions", middleware(http.HandlerFunc(handleCreateTransactions)))
	mux.Handle("PUT /api/v1/companies/{compid}/transaction/{transactionid}", middleware(http.HandlerFunc(handleUpdateTransaction)))
	mux.Handle("DELETE /api/v1/companies/{compid}/transaction/{transactionid}", middleware(http.HandlerFunc(handleDeleteTransaction)))

	mux.Handle("PUT /api/v1/companies/{compid}/account/{accountid}", middleware(http.HandlerFunc(handleSetAccount)))
	mux.Handle("DELETE /api/v1/companies/{compid}/account/{accountid}", middleware(http.HandlerFunc(handleDeleteAccount)))

	// accounting.pb (combined accounts, transactions, initial balance, and settings)
	mux.Handle("GET /api/v1/companies/{compid}/accounting", middleware(http.HandlerFunc(handleGetAccountingFile)))

	// Accounting settings
	mux.Handle("PUT /api/v1/companies/{compid}/accounting/settings", middleware(http.HandlerFunc(handleUpdateAccountingSettings)))
}

type objectNameCreator func(compid string) string

func handleGetFile(objectNameCreator objectNameCreator, w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	compIDInt, compid, ok := GetCompanyID(w, r)
	if !ok {
		return
	}

	if !user.MayReadCompany(compIDInt) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for accounting", "error", err)
		http.Error(w, "Failed to create storage client", http.StatusInternalServerError)
		return
	}

	// Create a signed URL valid for 60 seconds
	url, err := client.GetObjectLink(ctx, storage.BucketName, objectNameCreator(compid), 60, "")
	if err != nil {
		http.Error(w, "Failed to get file link", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"url": url})
}

func handleGetAccountingFile(w http.ResponseWriter, r *http.Request) {
	handleGetFile(accounting.AccountingObjectName, w, r)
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

	var req accounting.AccountingProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	createdRows, err := accountingDoc.AddTransactionRows(ctx, req.Transactions, userid)
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to add transaction rows", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	resp := &accounting.AccountingProto{
		Transactions: createdRows,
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

	var req accounting.TransactionRowProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	req.TransactionId = txID
	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if txID == accounting.InitialBalanceTransactionID {
		savedRow, err := accountingDoc.SetInitialBalance(ctx, &req, userid)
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

	savedRow, err := accountingDoc.UpdateTransaction(ctx, &req, userid)
	if err != nil {
		if errors.Is(err, accounting.ErrTransactionNotFound) {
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

	// Attempt to update banking reconciliation links asynchronously / safely
	if bc, bErr := banking.CreateBankingClient(ctx, compid); bErr == nil {
		_ = bc.OnAccountingTransactionUpdated(ctx, txID, savedRow, accountingDoc, userid)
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

	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	err = accountingDoc.DeleteTransaction(ctx, txID, userid)
	if err != nil {
		if errors.Is(err, accounting.ErrTransactionNotFound) {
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

	// Attempt to clear banking reconciliation links for deleted transaction
	if bc, bErr := banking.CreateBankingClient(ctx, compid); bErr == nil {
		_ = bc.OnAccountingTransactionDeleted(ctx, txID, userid)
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

	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	err = accountingDoc.DeleteAccount(ctx, accID)
	if err != nil {
		if errors.Is(err, accounting.ErrAccountNotFound) {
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

func handleUpdateAccountingSettings(w http.ResponseWriter, r *http.Request) {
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

	var req accounting.AccountingSettingsProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	savedSettings, err := accountingDoc.UpdateSettings(ctx, &req, userid)
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to update accounting settings", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusOK)
	data, err := proto.Marshal(savedSettings)
	if err != nil {
		slog.Error("Failed to marshal updated accounting settings", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Write(data)
}

func handleSetAccount(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusInternalServerError)
		return
	}

	var req accounting.AccountProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	accID, ok := GetAccountID(w, r)
	if !ok {
		return
	}

	if req.Number != 0 && req.Number != accID {
		http.Error(w, "Account number in URL does not match payload", http.StatusBadRequest)
		return
	}
	req.Number = accID

	ctx := r.Context()
	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	account := accounting.AccountFromProto(&req)
	err = accountingDoc.SetAccount(ctx, account, userid)
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to set account", "company_id", compid, "account_id", req.Number, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	savedProto := account.GetProto()
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusOK)
	data, err := proto.Marshal(savedProto)
	if err != nil {
		slog.Error("Failed to marshal account", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Write(data)
}
