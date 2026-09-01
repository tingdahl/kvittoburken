package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"bokforing/accounting"
	"bokforing/common"
	"bokforing/storage"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

// DefaultMaxRequestBodySize limits incoming request bodies to 4 MB to prevent memory exhaustion / DoS.
const DefaultMaxRequestBodySize int64 = 4 << 20

// ReadLimitedBody reads the request body up to maxBytes. If maxBytes <= 0, DefaultMaxRequestBodySize is used.
// If the body exceeds the size limit, an HTTP 413 Payload Too Large error is written to w.
func ReadLimitedBody(w http.ResponseWriter, r *http.Request, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxRequestBodySize
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "Request payload exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
			return nil, err
		}
		http.Error(w, "Failed to read request body", http.StatusBadRequest)
		return nil, err
	}
	return body, nil
}

// DefaultSignedUrlValiditySeconds is the standard link validity duration (60 seconds).
const DefaultSignedUrlValiditySeconds = 60

// WriteSignedUrlResponse writes a JSON response with a signed storage download link {"url": "..."} valid for validitySeconds (or DefaultSignedUrlValiditySeconds if <= 0).
func WriteSignedUrlResponse(w http.ResponseWriter, r *http.Request, objectName string, validitySeconds int) {
	if validitySeconds <= 0 {
		validitySeconds = DefaultSignedUrlValiditySeconds
	}

	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to initialize storage client for signed URL", "error", err)
		http.Error(w, "Storage unavailable", http.StatusInternalServerError)
		return
	}

	url, err := client.GetObjectLink(r.Context(), storage.BucketName, objectName, validitySeconds, "")
	if err != nil {
		slog.Error("Failed to generate signed download link", "error", err, "object", objectName)
		http.Error(w, "Failed to get download link", http.StatusInternalServerError)
		return
	}

	w.Header().Set(ContentTypeString, ContentTypeApplicationJson)
	_ = json.NewEncoder(w).Encode(map[string]string{"url": url})
}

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
	w.Header().Set(ContentTypeString, ContentTypeApplicationProtobuf)
	w.WriteHeader(http.StatusUnprocessableEntity)
	w.Write(data)
}

// GetCompanyID extracts the company ID from the request path parameter {compid}.
// If missing or not an integer, it writes an HTTP 400 Bad Request error response to w and returns (0, "", false).
func GetCompanyID(w http.ResponseWriter, r *http.Request) (int64, string, bool) {
	compIDStr := r.PathValue("compid")
	if compIDStr == "" {
		http.Error(w, "Missing company ID", http.StatusBadRequest)
		return 0, "", false
	}
	compID, err := strconv.ParseInt(compIDStr, 10, 64)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return 0, "", false
	}
	return compID, compIDStr, true
}

// GetTransactionID extracts the integer transaction ID from the request path parameter {transactionid}.
// If missing or invalid, it writes an HTTP 400 Bad Request error response to w and returns (0, false).
func GetTransactionID(w http.ResponseWriter, r *http.Request) (int32, bool) {
	txIDStr := r.PathValue("transactionid")
	if txIDStr == "" {
		txIDStr = r.PathValue("txid")
	}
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

// GetFileID extracts the integer file ID from the request path parameter {fileid}.
// If missing or invalid, it writes an HTTP 400 Bad Request error response to w and returns (0, false).
func GetFileID(w http.ResponseWriter, r *http.Request) (int32, bool) {
	fileIDStr := r.PathValue("fileid")
	if fileIDStr == "" {
		http.Error(w, "Missing file ID", http.StatusBadRequest)
		return 0, false
	}
	fileID, err := strconv.Atoi(fileIDStr)
	if err != nil {
		http.Error(w, "Invalid file ID", http.StatusBadRequest)
		return 0, false
	}
	return int32(fileID), true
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
// Returns true, company ID string and user ID if permission is granted, otherwise returns false and writes an error to the response.
func hasCompanyReadPermission(w http.ResponseWriter, r *http.Request) (ok bool, compid string, userid string) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		slog.WarnContext(ctx, "Audit Auth: unauthenticated read request", "path", r.URL.Path)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return false, "", ""
	}

	compIDInt, compIDStr, ok := GetCompanyID(w, r)
	if !ok {
		return false, "", ""
	}

	if !user.MayReadCompany(compIDInt) {
		slog.WarnContext(ctx, "Audit Auth: forbidden company read attempt", "userId", user.ID, "companyId", compIDInt, "path", r.URL.Path)
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false, "", ""
	}

	return true, compIDStr, user.ID
}

// hasCompanyWritePermission checks if the user has write permission to the company.
// Returns true, company ID string and user ID if permission is granted, otherwise returns false and writes an error to the response.
func hasCompanyWritePermission(w http.ResponseWriter, r *http.Request) (ok bool, compid string, userid string) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		slog.WarnContext(ctx, "Audit Auth: unauthenticated write request", "path", r.URL.Path)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return false, "", ""
	}

	compIDInt, compIDStr, ok := GetCompanyID(w, r)
	if !ok {
		return false, "", ""
	}

	if !user.MayWriteCompany(compIDInt) {
		slog.WarnContext(ctx, "Audit Auth: forbidden company write attempt", "userId", user.ID, "companyId", compIDInt, "path", r.URL.Path)
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false, "", ""
	}

	return true, compIDStr, user.ID
}
