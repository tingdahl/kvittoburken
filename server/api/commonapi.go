package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"bokforing/accounting"
	"bokforing/common"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

// Route parameter constants used across API route handlers.
const (
	compIdRouteParam        = "compid"
	accountIdRouteParam     = "accountid"
	transactionIdRouteParam = "transactionid"
	fileIdRouteParam        = "fileid"
	receiptIdRouteParam     = "receiptid"
)

// WriteApiError writes a protobuf-encoded ApiError response with the given HTTP status code.
func WriteApiError(w http.ResponseWriter, statusCode int, errorKey, fallbackMessage string) {
	apiErr := &common.ApiError{
		ErrorKey: errorKey,
		Error:    fallbackMessage,
	}
	data, err := proto.Marshal(apiErr)
	if err != nil {
		http.Error(w, fallbackMessage, statusCode)
		return
	}
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(statusCode)
	w.Write(data)
}

// WriteValidationError writes a protobuf-encoded ApiError response with HTTP 422.
func WriteValidationError(w http.ResponseWriter, errorKey, fallbackMessage string) {
	WriteApiError(w, http.StatusUnprocessableEntity, errorKey, fallbackMessage)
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
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return false, "", ""
	}

	compIDInt, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return false, "", ""
	}

	if !user.MayReadCompany(compIDInt) {
		slog.WarnContext(ctx, "Audit Auth: forbidden company read attempt", "userId", user.ID, "companyId", compIDInt, "path", r.URL.Path)
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return false, "", ""
	}

	return true, strconv.FormatInt(compIDInt, 10), user.ID
}

// hasCompanyWritePermission checks if the user has write permission to the company.
// Returns true, company ID string and user ID if permission is granted, otherwise returns false and writes an error to the response.
func hasCompanyWritePermission(w http.ResponseWriter, r *http.Request) (ok bool, compid string, userid string) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		slog.WarnContext(ctx, "Audit Auth: unauthenticated write request", "path", r.URL.Path)
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return false, "", ""
	}

	compIDInt, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return false, "", ""
	}

	if !user.MayWriteCompany(compIDInt) {
		slog.WarnContext(ctx, "Audit Auth: forbidden company write attempt", "userId", user.ID, "companyId", compIDInt, "path", r.URL.Path)
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return false, "", ""
	}

	if !checkCompanyWriteAccess(w, r, user, compIDInt) {
		return false, "", ""
	}

	return true, strconv.FormatInt(compIDInt, 10), user.ID
}
