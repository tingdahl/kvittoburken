package api

import (
	"errors"
	"net/http"
	"strconv"

	"bokforing/common"
	"bokforing/transactions"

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

// WriteDomainValidationError writes an HTTP 422 validation error if err is a *transactions.ValidationError.
// Returns true if a domain validation error was handled and written, false otherwise.
func WriteDomainValidationError(w http.ResponseWriter, err error) bool {
	var valErr *transactions.ValidationError
	if errors.As(err, &valErr) {
		WriteValidationError(w, valErr.Key, valErr.Message)
		return true
	}
	return false
}




