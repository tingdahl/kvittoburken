package api

import (
	"errors"
	"net/http"
	"strconv"

	"bokforing/accounting"
	"bokforing/common"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

// WriteValidationError writes a protobuf-encoded ApiError response with HTTP 422.
func WriteValidationError(w http.ResponseWriter, errorKey, fallbackMessage string) {
	apiErr := &common.ApiError{
		ErrorKey: errorKey,
		Error:    fallbackMessage,
	}
	data, err := proto.Marshal(apiErr)
	if err != nil {
		http.Error(w, fallbackMessage, http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusUnprocessableEntity)
	w.Write(data)
}

// GetCompanyID extracts the company ID from the request path parameter {compid}.
// If missing, it writes an HTTP 400 Bad Request error response to w and returns ("", false).
func GetCompanyID(w http.ResponseWriter, r *http.Request) (string, bool) {
	compID := r.PathValue("compid")
	if compID == "" {
		http.Error(w, "Missing company ID", http.StatusBadRequest)
		return "", false
	}
	return compID, true
}

// GetTransactionID extracts the integer transaction ID from the request path parameter {transactionid}.
// If missing or invalid, it writes an HTTP 400 Bad Request error response to w and returns (0, false).
func GetTransactionID(w http.ResponseWriter, r *http.Request) (int32, bool) {
	txIDStr := r.PathValue("transactionid")
	if txIDStr == "" {
		http.Error(w, "Missing transaction ID", http.StatusBadRequest)
		return 0, false
	}
	txID, err := strconv.Atoi(txIDStr)
	if err != nil {
		http.Error(w, "Invalid transaction ID", http.StatusBadRequest)
		return 0, false
	}
	return int32(txID), true
}

// GetAccountID extracts the integer account number from the request path parameter {accountid}.
// If missing or invalid, it writes an HTTP 400 Bad Request error response to w and returns (0, false).
func GetAccountID(w http.ResponseWriter, r *http.Request) (int32, bool) {
	accIDStr := r.PathValue("accountid")
	if accIDStr == "" {
		http.Error(w, "Missing account ID", http.StatusBadRequest)
		return 0, false
	}
	accID, err := strconv.Atoi(accIDStr)
	if err != nil {
		http.Error(w, "Invalid account ID", http.StatusBadRequest)
		return 0, false
	}
	return int32(accID), true
}

// WriteDomainValidationError writes an HTTP 422 validation error if err is a *accounting.ValidationError.
// Returns true if a domain validation error was handled and written, false otherwise.
func WriteDomainValidationError(w http.ResponseWriter, err error) bool {
	var valErr *accounting.ValidationError
	if errors.As(err, &valErr) {
		WriteValidationError(w, valErr.Key, valErr.Message)
		return true
	}
	return false
}

// hasCompanyReadPermission checks if the user has read permission to the company.
// Returns true, company ID and user ID if permission is granted, otherwise returns false and writes an error to the response.
func hasCompanyReadPermission(w http.ResponseWriter, r *http.Request) (ok bool, compid string, userid string) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return false, "", ""
	}

	compid, ok = GetCompanyID(w, r)
	if !ok {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return false, "", ""
	}

	if !user.MayReadCompany(compid) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false, "", ""
	}

	return true, compid, user.ID
}

// hasCompanyWritePermission checks if the user has write permission to the company.
// Returns true, company ID and user ID if permission is granted, otherwise returns false and writes an error to the response.
func hasCompanyWritePermission(w http.ResponseWriter, r *http.Request) (ok bool, compid string, userid string) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return false, "", ""
	}

	compid, ok = GetCompanyID(w, r)
	if !ok {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return false, "", ""
	}

	if !user.MayWriteCompany(compid) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false, "", ""
	}

	return true, compid, user.ID
}
