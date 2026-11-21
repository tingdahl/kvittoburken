package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"

	"bokforing/common"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

// AccessChecker allows hosted/commercial deployments to enforce subscription or
// entitlement policies (e.g. read-only mode when a subscription is inactive) on
// top of standard role checks.
type AccessChecker interface {
	// CanWriteCompany reports whether mutations are allowed for companyID.
	// Returning (false, nil) causes write handlers to respond with 402 Payment Required.
	CanWriteCompany(ctx context.Context, user *users.User, companyID int64) (bool, error)

	// CanCreateCompany reports whether the user is allowed to create or import a new company.
	// Returning (false, nil) causes creation handlers to respond with 402 Payment Required.
	CanCreateCompany(ctx context.Context, user *users.User) (bool, error)
}

// AllowAllAccessChecker is the default OSS implementation: all role-authorized
// actions are permitted with zero external lookups.
type AllowAllAccessChecker struct{}

// CanWriteCompany always permits company mutations in OSS mode.
func (AllowAllAccessChecker) CanWriteCompany(context.Context, *users.User, int64) (bool, error) {
	return true, nil
}

// CanCreateCompany always permits company creation/import in OSS mode.
func (AllowAllAccessChecker) CanCreateCompany(context.Context, *users.User) (bool, error) {
	return true, nil
}

// OnCompanyCreatedFunc is an optional lifecycle hook invoked after a company is
// created or imported and the creating user has been granted RoleAdmin.
type OnCompanyCreatedFunc func(ctx context.Context, user *users.User, companyID int64) error

var (
	accessCheckerMu  sync.RWMutex
	accessChecker    AccessChecker = AllowAllAccessChecker{}
	onCompanyCreated OnCompanyCreatedFunc
)

// SetAccessChecker configures the global AccessChecker used by API handlers.
// Passing nil resets to AllowAllAccessChecker.
func SetAccessChecker(checker AccessChecker) {
	accessCheckerMu.Lock()
	defer accessCheckerMu.Unlock()
	if checker == nil {
		accessChecker = AllowAllAccessChecker{}
		return
	}
	accessChecker = checker
}

// GetAccessChecker returns the currently configured AccessChecker.
func GetAccessChecker() AccessChecker {
	accessCheckerMu.RLock()
	defer accessCheckerMu.RUnlock()
	return accessChecker
}

// SetOnCompanyCreated configures the optional hook invoked after company creation/import.
func SetOnCompanyCreated(fn OnCompanyCreatedFunc) {
	accessCheckerMu.Lock()
	defer accessCheckerMu.Unlock()
	onCompanyCreated = fn
}

func getOnCompanyCreated() OnCompanyCreatedFunc {
	accessCheckerMu.RLock()
	defer accessCheckerMu.RUnlock()
	return onCompanyCreated
}

func writeSubscriptionRequiredError(w http.ResponseWriter) {
	apiErr := &common.ApiError{
		ErrorKey: "ERROR_SUBSCRIPTION_REQUIRED",
		Error:    "Active subscription required",
	}
	data, err := proto.Marshal(apiErr)
	if err != nil {
		http.Error(w, apiErr.Error, http.StatusPaymentRequired)
		return
	}
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	w.WriteHeader(http.StatusPaymentRequired)
	w.Write(data)
}

func checkCompanyWriteAccess(w http.ResponseWriter, r *http.Request, user *users.User, companyID int64) bool {
	allowed, err := GetAccessChecker().CanWriteCompany(r.Context(), user, companyID)
	if err != nil {
		slog.ErrorContext(r.Context(), "AccessChecker.CanWriteCompany failed", "userId", user.ID, "companyId", companyID, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return false
	}
	if !allowed {
		slog.WarnContext(r.Context(), "Audit Auth: company write blocked by access policy", "userId", user.ID, "companyId", companyID, "path", r.URL.Path)
		writeSubscriptionRequiredError(w)
		return false
	}
	return true
}

func checkCompanyCreateAccess(w http.ResponseWriter, r *http.Request, user *users.User) bool {
	allowed, err := GetAccessChecker().CanCreateCompany(r.Context(), user)
	if err != nil {
		slog.ErrorContext(r.Context(), "AccessChecker.CanCreateCompany failed", "userId", user.ID, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return false
	}
	if !allowed {
		slog.WarnContext(r.Context(), "Audit Auth: company creation blocked by access policy", "userId", user.ID, "path", r.URL.Path)
		writeSubscriptionRequiredError(w)
		return false
	}
	return true
}
