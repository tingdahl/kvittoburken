package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"bokforing/accounting"
	"bokforing/common"

	"github.com/tingdahl/goutils/httputil"

	"google.golang.org/protobuf/proto"
)

const maxAccountingImportBodySize = 10 << 20 // 10 MB

func HandleAccountingRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// Create transactions (batch)
	mux.Handle("POST /api/v1/companies/{compid}/transactions", middleware(http.HandlerFunc(handleCreateTransactions)))
	mux.Handle("PUT /api/v1/companies/{compid}/transaction/{transactionid}", middleware(http.HandlerFunc(handleUpdateTransaction)))
	mux.Handle("DELETE /api/v1/companies/{compid}/transaction/{transactionid}", middleware(http.HandlerFunc(handleDeleteTransaction)))

	mux.Handle("PUT /api/v1/companies/{compid}/account/{accountid}", middleware(http.HandlerFunc(handleSetAccount)))
	mux.Handle("DELETE /api/v1/companies/{compid}/account/{accountid}", middleware(http.HandlerFunc(handleDeleteAccount)))

	// accounting.pb (combined accounts, transactions, initial balance, and settings)
	mux.Handle("GET /api/v1/companies/{compid}/accounting", middleware(http.HandlerFunc(handleGetAccountingFile)))
	mux.Handle("POST /api/v1/companies/{compid}/accounting/import", middleware(http.HandlerFunc(handleImportAccounting)))

	// Accounting settings
	mux.Handle("PUT /api/v1/companies/{compid}/accounting/settings", middleware(http.HandlerFunc(handleUpdateAccountingSettings)))
}

type objectNameCreator func(compid string) string

func handleGetFile(objectNameCreator objectNameCreator, w http.ResponseWriter, r *http.Request) {
	permitted, compid, _ := hasCompanyReadPermission(w, r)
	if !permitted {
		return
	}

	_ = httputil.ServeSignedURL(w, r, nil, objectNameCreator(compid), httputil.DefaultSignedURLValiditySeconds)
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

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req accounting.AccountingProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	createdRows, err := accountingDoc.AddTransactionRows(ctx, req.Transactions, userid)
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to add transaction rows", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	resp := &accounting.AccountingProto{
		Transactions: createdRows,
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(http.StatusCreated)
	data, err := proto.Marshal(resp)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	w.Write(data)
}

func handleUpdateTransaction(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}

	txID, err := getTransactionIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid transaction ID", http.StatusBadRequest)
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req accounting.TransactionRowProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	req.TransactionId = txID
	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if txID == accounting.InitialBalanceTransactionID {
		savedRow, err := accountingDoc.SetInitialBalance(ctx, &req, userid)
		if err != nil {
			if WriteDomainValidationError(w, err) {
				return
			}
			slog.Error("Failed to update initial balance", "company_id", compid, "error", err)
			http.Error(w, common.InternalServerError, http.StatusInternalServerError)
			return
		}

		w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
		data, err := proto.Marshal(savedRow)
		if err != nil {
			slog.Error(common.FailedToMarshalProtobuf, "error", err)
			http.Error(w, common.InternalServerError, http.StatusInternalServerError)
			return
		}
		w.Write(data)
		return
	}

	savedRow, err := accountingDoc.UpdateTransaction(ctx, &req, userid)
	if err != nil {
		if errors.Is(err, accounting.ErrTransactionNotFound) {
			http.Error(w, common.TransactionNotFoundError, http.StatusNotFound)
			return
		}
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to update transaction", "company_id", compid, "transaction_id", txID, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	data, err := proto.Marshal(savedRow)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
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
	txID, err := getTransactionIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid transaction ID", http.StatusBadRequest)
		return
	}

	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	err = accountingDoc.DeleteTransaction(ctx, txID, userid)
	if err != nil {
		if errors.Is(err, accounting.ErrTransactionNotFound) {
			http.Error(w, common.TransactionNotFoundError, http.StatusNotFound)
			return
		}
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to delete transaction", "company_id", compid, "transaction_id", txID, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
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
	accID, err := getAccountIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid account ID", http.StatusBadRequest)
		return
	}

	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	err = accountingDoc.DeleteAccount(ctx, accID)
	if err != nil {
		if errors.Is(err, accounting.ErrAccountNotFound) {
			http.Error(w, common.AccountNotFoundError, http.StatusNotFound)
			return
		}
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to delete account", "company_id", compid, "account_id", accID, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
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
	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req accounting.AccountingSettingsProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	savedSettings, err := accountingDoc.UpdateSettings(ctx, &req, userid)
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to update accounting settings", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(http.StatusOK)
	data, err := proto.Marshal(savedSettings)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	w.Write(data)
}

func handleSetAccount(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req accounting.AccountProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	accID, err := getAccountIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid account ID", http.StatusBadRequest)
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
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	account := accounting.AccountFromProto(&req)
	err = accountingDoc.SetAccount(ctx, account, userid)
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to set account", "company_id", compid, "account_id", req.Number, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	savedProto := account.GetProto()
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(http.StatusOK)
	data, err := proto.Marshal(savedProto)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	w.Write(data)
}

func handleImportAccounting(w http.ResponseWriter, r *http.Request) {
	permitted, compid, userid := hasCompanyWritePermission(w, r)
	if !permitted {
		return
	}

	mode, err := accounting.ParseImportMode(r.URL.Query().Get("mode"))
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		http.Error(w, "Invalid import mode", http.StatusBadRequest)
		return
	}

	var startDate, endDate int32
	if s := r.URL.Query().Get("start_date"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil {
			http.Error(w, "Invalid start_date", http.StatusBadRequest)
			return
		}
		startDate = int32(v)
	}
	if s := r.URL.Query().Get("end_date"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil {
			http.Error(w, "Invalid end_date", http.StatusBadRequest)
			return
		}
		endDate = int32(v)
	}

	body, err := httputil.ReadLimitedBody(w, r, maxAccountingImportBodySize)
	if err != nil {
		return
	}

	var req accounting.AccountingProto
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	accountingDoc, err := accounting.CreateAccountingClient(ctx, compid)
	if err != nil {
		slog.Error("Failed to create accounting client", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	result, err := accountingDoc.ImportAccounting(ctx, &req, accounting.ImportOptions{
		Mode:      mode,
		StartDate: startDate,
		EndDate:   endDate,
	}, userid)
	if err != nil {
		if WriteDomainValidationError(w, err) {
			return
		}
		slog.Error("Failed to import accounting data", "company_id", compid, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(result)
}
