package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"bokforing/accounting"
	"bokforing/banking"
	"bokforing/common"
	"bokforing/companies"

	"github.com/tingdahl/goutils/httputil"

	"google.golang.org/protobuf/proto"
)

func HandleBankingRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// Banking catalog URL
	mux.Handle("GET /api/v1/companies/{compid}/banking", middleware(http.HandlerFunc(handleGetBankingCatalog)))

	// Bank accounts CRUD
	mux.Handle("POST /api/v1/companies/{compid}/banking/accounts", middleware(http.HandlerFunc(handleCreateBankAccount)))
	mux.Handle("PUT /api/v1/companies/{compid}/banking/accounts/{accountid}", middleware(http.HandlerFunc(handleUpdateBankAccount)))
	mux.Handle("DELETE /api/v1/companies/{compid}/banking/accounts/{accountid}", middleware(http.HandlerFunc(handleDeleteBankAccount)))

	// Bank transactions
	mux.Handle("POST /api/v1/companies/{compid}/banking/accounts/{accountid}/transactions", middleware(http.HandlerFunc(handleAddBankTransactions)))
	mux.Handle("DELETE /api/v1/companies/{compid}/banking/accounts/{accountid}/transactions/{transactionid}", middleware(http.HandlerFunc(handleDeleteBankTransaction)))

	// Reconciliation
	mux.Handle("POST /api/v1/companies/{compid}/banking/reconcile", middleware(http.HandlerFunc(handleReconcileBankTransactions)))
	mux.Handle("POST /api/v1/companies/{compid}/banking/unreconcile", middleware(http.HandlerFunc(handleUnreconcileBankTransactions)))
}

// getAccountIDFromRequest extracts the account ID from the route path parameter.
func getAccountIDFromRequest(r *http.Request) (int32, error) {
	return httputil.GetInt32Param(r, accountIdRouteParam)
}

// getTransactionIDFromRequest extracts the transaction ID from the route path parameter.
func getTransactionIDFromRequest(r *http.Request) (int32, error) {
	return httputil.GetInt32Param(r, transactionIdRouteParam)
}

func writeBankingDomainError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, banking.ErrInvalidCurrency) {
		WriteValidationError(w, "ERROR_INVALID_CURRENCY", err.Error())
		return true
	}
	if errors.Is(err, banking.ErrAccountingAccountAlreadyLinked) {
		WriteValidationError(w, "ERROR_ACCOUNTING_ACCOUNT_ALREADY_LINKED", err.Error())
		return true
	}
	if errors.Is(err, banking.ErrInvalidReconciliationCardinality) {
		WriteValidationError(w, "ERROR_INVALID_RECONCILIATION_CARDINALITY", err.Error())
		return true
	}
	if errors.Is(err, banking.ErrReconciliationAmountMismatch) {
		WriteValidationError(w, "ERROR_RECONCILIATION_AMOUNT_MISMATCH", err.Error())
		return true
	}
	if errors.Is(err, banking.ErrMissingAccountingAccount) {
		WriteValidationError(w, "ERROR_MISSING_ACCOUNTING_ACCOUNT", err.Error())
		return true
	}
	if errors.Is(err, banking.ErrAccountNotFound) {
		http.Error(w, common.BankAccountNotFoundError, http.StatusNotFound)
		return true
	}
	if errors.Is(err, banking.ErrTransactionNotFound) {
		http.Error(w, common.BankTransactionNotFoundError, http.StatusNotFound)
		return true
	}
	return false
}

func handleGetBankingCatalog(w http.ResponseWriter, r *http.Request) {
	permitted, compid, _ := hasCompanyReadPermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	storageClient, err := createStorageClientHelper(w)
	if err != nil {
		return
	}

	objectName := banking.BankingCatalogObjectName(compid)
	rev, _ := storageClient.GetCurrentRevision(ctx, objectName)
	if rev == "" {
		// Initialize empty catalog if not yet created
		bc, err := banking.CreateBankingClient(ctx, compid)
		if err == nil {
			_ = bc.Update(ctx, func(msg proto.Message) error {
				return nil
			})
		}
	}

	_ = httputil.ServeSignedURL(w, r, nil, objectName, httputil.DefaultSignedURLValiditySeconds)
}

func handleCreateBankAccount(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req banking.CreateBankAccountRequestProto
	isJSON := r.Header.Get(common.ContentTypeString) == common.ContentTypeApplicationJson
	if isJSON {
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidJsonPayload, http.StatusBadRequest)
			return
		}
	} else {
		if err := proto.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
			return
		}
	}

	comp := companies.GetCompanyByString(compid)
	_ = comp.UpdateFromStorage()
	currency := comp.GetCurrency()

	bc, err := banking.CreateBankingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create banking client", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	newAccount := &banking.BankAccountProto{
		BankName:                req.BankName,
		AccountName:             req.AccountName,
		ClearingNumber:          req.ClearingNumber,
		AccountNumber:           req.AccountNumber,
		Iban:                    req.Iban,
		Bic:                     req.Bic,
		Currency:                req.Currency,
		AccountingAccountNumber: req.AccountingAccountNumber,
	}

	created, err := bc.AddAccount(ctx, newAccount, currency, userid)
	if err != nil {
		if writeBankingDomainError(w, err) {
			return
		}
		slog.Error("Failed to add bank account", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if isJSON {
		w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
		_ = json.NewEncoder(w).Encode(created)
		return
	}

	data, err := proto.Marshal(created)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(http.StatusCreated)
	w.Write(data)
}

func handleUpdateBankAccount(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	accId, err := getAccountIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid account ID", http.StatusBadRequest)
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req banking.UpdateBankAccountRequestProto
	isJSON := r.Header.Get(common.ContentTypeString) == common.ContentTypeApplicationJson
	if isJSON {
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidJsonPayload, http.StatusBadRequest)
			return
		}
	} else {
		if err := proto.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
			return
		}
	}

	comp := companies.GetCompanyByString(compid)
	_ = comp.UpdateFromStorage()
	currency := comp.GetCurrency()

	bc, err := banking.CreateBankingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create banking client", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	updated := &banking.BankAccountProto{
		BankName:                req.BankName,
		AccountName:             req.AccountName,
		ClearingNumber:          req.ClearingNumber,
		AccountNumber:           req.AccountNumber,
		Iban:                    req.Iban,
		Bic:                     req.Bic,
		Currency:                req.Currency,
		AccountingAccountNumber: req.AccountingAccountNumber,
	}

	saved, err := bc.UpdateAccount(ctx, accId, updated, currency, userid)
	if err != nil {
		if writeBankingDomainError(w, err) {
			return
		}
		slog.Error("Failed to update bank account", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if isJSON {
		w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
		_ = json.NewEncoder(w).Encode(saved)
		return
	}

	data, err := proto.Marshal(saved)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.Write(data)
}

func handleDeleteBankAccount(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	accId, err := getAccountIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid account ID", http.StatusBadRequest)
		return
	}

	bc, err := banking.CreateBankingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create banking client", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if err := bc.DeleteAccount(ctx, accId, userid); err != nil {
		if writeBankingDomainError(w, err) {
			return
		}
		slog.Error("Failed to delete bank account", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleAddBankTransactions(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	accId, err := getAccountIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid account ID", http.StatusBadRequest)
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req banking.AddBankTransactionsRequestProto
	isJSON := r.Header.Get(common.ContentTypeString) == common.ContentTypeApplicationJson
	if isJSON {
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidJsonPayload, http.StatusBadRequest)
			return
		}
	} else {
		if err := proto.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
			return
		}
	}

	bc, err := banking.CreateBankingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create banking client", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	added, err := bc.AddTransactions(ctx, accId, req.Transactions, userid)
	if err != nil {
		if writeBankingDomainError(w, err) {
			return
		}
		slog.Error("Failed to add bank transactions", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if isJSON {
		w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
		_ = json.NewEncoder(w).Encode(added)
		return
	}

	resp := &banking.AddBankTransactionsRequestProto{Transactions: added}
	data, err := proto.Marshal(resp)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(http.StatusCreated)
	w.Write(data)
}

func handleDeleteBankTransaction(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	accId, err := getAccountIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid account ID", http.StatusBadRequest)
		return
	}

	txId, err := getTransactionIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid transaction ID", http.StatusBadRequest)
		return
	}

	bc, err := banking.CreateBankingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create banking client", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if err := bc.DeleteTransaction(ctx, accId, txId, userid); err != nil {
		if writeBankingDomainError(w, err) {
			return
		}
		slog.Error("Failed to delete bank transaction", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleReconcileBankTransactions(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req banking.ReconcileTransactionsRequestProto
	isJSON := r.Header.Get(common.ContentTypeString) == common.ContentTypeApplicationJson
	if isJSON {
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidJsonPayload, http.StatusBadRequest)
			return
		}
	} else {
		if err := proto.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
			return
		}
	}

	bc, err := banking.CreateBankingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create banking client", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	ac, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if err := bc.Reconcile(ctx, &req, ac, userid); err != nil {
		if writeBankingDomainError(w, err) {
			return
		}
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to reconcile bank transactions", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func handleUnreconcileBankTransactions(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}
	ctx := r.Context()

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req banking.UnlinkBankTransactionsRequestProto
	isJSON := r.Header.Get(common.ContentTypeString) == common.ContentTypeApplicationJson
	if isJSON {
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidJsonPayload, http.StatusBadRequest)
			return
		}
	} else {
		if err := proto.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
			return
		}
	}

	bc, err := banking.CreateBankingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create banking client", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if err := bc.Unreconcile(ctx, &req, userid); err != nil {
		if writeBankingDomainError(w, err) {
			return
		}
		slog.Error("Failed to unreconcile bank transactions", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
}
