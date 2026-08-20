package api

import (
	"net/http"

	"bokforing/common"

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


