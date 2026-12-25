package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"sort"
	"strings"
	"sync"

	"bokforing/common"
	"bokforing/companies"
	"bokforing/invitations"
	"bokforing/notifications"
	"bokforing/users"
)

var (
	invSvcMu          sync.RWMutex
	invitationService *invitations.Service
)

// SetInvitationService configures the invitation service used by API handlers.
func SetInvitationService(svc *invitations.Service) {
	invSvcMu.Lock()
	defer invSvcMu.Unlock()
	invitationService = svc
}

func getInvitationService() *invitations.Service {
	invSvcMu.RLock()
	defer invSvcMu.RUnlock()
	return invitationService
}

func hasCompanyAdminPermission(w http.ResponseWriter, r *http.Request) (bool, int64, *users.User) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return false, 0, nil
	}

	compID, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return false, 0, nil
	}

	if !user.MayAddUsers(compID) {
		slog.WarnContext(ctx, "Audit Auth: forbidden company admin attempt", "userId", user.ID, "companyId", compID, "path", r.URL.Path)
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return false, 0, nil
	}

	return true, compID, user
}

type companyUserItem struct {
	ID        string `json:"id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	RoleValue int32  `json:"role_value"`
}

func writeJSONResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, msg string, status int) {
	writeJSONResponse(w, status, map[string]string{"error": msg})
}

func isValidCompanyRole(r users.Role) bool {
	return r == users.RoleAdmin || r == users.RoleContributor || r == users.RoleReader || r == users.RoleEmployee
}

func roleDisplayNameSwedish(r users.Role) string {
	switch r {
	case users.RoleAdmin:
		return "Administratör"
	case users.RoleContributor:
		return "Bokförare"
	case users.RoleReader:
		return "Läsare"
	case users.RoleEmployee:
		return "Anställd"
	default:
		return "Användare"
	}
}

func countOtherAdmins(companyUsers []*users.UserProtoRow, companyID int64, excludeUserID string) int {
	count := 0
	for _, u := range companyUsers {
		if u.Id == excludeUserID || u.TenantRoles == nil {
			continue
		}
		if r, ok := u.TenantRoles[companyID]; ok && users.Role(r) == users.RoleAdmin {
			count++
		}
	}
	return count
}

func (h *Handler) handleListCompanyUsers(w http.ResponseWriter, r *http.Request) {
	ok, compidStr, _ := hasCompanyReadPermission(w, r)
	if !ok {
		return
	}
	compID, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}
	_ = compidStr

	rawUsers := users.GetUsersClient().ListUsersForCompany(compID)
	items := make([]companyUserItem, 0, len(rawUsers))
	for _, u := range rawUsers {
		roleVal, exists := u.TenantRoles[compID]
		if !exists {
			continue
		}
		role := users.Role(roleVal)
		name := u.Name
		if name == "" && u.Email != "" {
			name = strings.Split(u.Email, "@")[0]
		}
		items = append(items, companyUserItem{
			ID:        u.Id,
			Email:     u.Email,
			Name:      name,
			Role:      role.String(),
			RoleValue: roleVal,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].RoleValue != items[j].RoleValue {
			return items[i].RoleValue < items[j].RoleValue
		}
		return strings.ToLower(items[i].Email) < strings.ToLower(items[j].Email)
	})

	writeJSONResponse(w, http.StatusOK, items)
}

func (h *Handler) handleUpdateCompanyUserRole(w http.ResponseWriter, r *http.Request) {
	ok, compID, caller := hasCompanyAdminPermission(w, r)
	if !ok {
		return
	}
	if !checkCompanyWriteAccess(w, r, caller, compID) {
		return
	}
	targetUserID := strings.TrimSpace(r.PathValue("userid"))
	if targetUserID == "" {
		writeJSONError(w, "user ID is required", http.StatusBadRequest)
		return
	}

	var req struct {
		Role int32 `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	newRole := users.Role(req.Role)
	if !isValidCompanyRole(newRole) {
		writeJSONError(w, "invalid role", http.StatusBadRequest)
		return
	}

	uc := users.GetUsersClient()
	if newRole != users.RoleAdmin {
		companyUsers := uc.ListUsersForCompany(compID)
		if countOtherAdmins(companyUsers, compID, targetUserID) == 0 {
			writeJSONError(w, "cannot demote the only administrator of the company", http.StatusBadRequest)
			return
		}
	}

	if err := uc.SetCompanyRole(r.Context(), targetUserID, compID, newRole); err != nil {
		writeJSONError(w, err.Error(), http.StatusNotFound)
		return
	}

	writeJSONResponse(w, http.StatusOK, map[string]string{"status": "success"})
}

func (h *Handler) handleRemoveCompanyUser(w http.ResponseWriter, r *http.Request) {
	ok, compID, caller := hasCompanyAdminPermission(w, r)
	if !ok {
		return
	}
	if !checkCompanyWriteAccess(w, r, caller, compID) {
		return
	}
	targetUserID := strings.TrimSpace(r.PathValue("userid"))
	if targetUserID == "" {
		writeJSONError(w, "user ID is required", http.StatusBadRequest)
		return
	}

	uc := users.GetUsersClient()
	companyUsers := uc.ListUsersForCompany(compID)
	if countOtherAdmins(companyUsers, compID, targetUserID) == 0 {
		writeJSONError(w, "cannot remove the only administrator of the company", http.StatusBadRequest)
		return
	}

	if err := uc.RemoveCompanyRole(r.Context(), targetUserID, compID); err != nil {
		writeJSONError(w, err.Error(), http.StatusNotFound)
		return
	}

	writeJSONResponse(w, http.StatusOK, map[string]string{"status": "success"})
}

func (h *Handler) handleListCompanyInvitations(w http.ResponseWriter, r *http.Request) {
	ok, compID, _ := hasCompanyAdminPermission(w, r)
	if !ok {
		return
	}
	svc := getInvitationService()
	if svc == nil {
		writeJSONResponse(w, http.StatusOK, []*invitations.View{})
		return
	}
	views, err := svc.List(r.Context(), compID)
	if err != nil {
		writeJSONError(w, "failed to list invitations", http.StatusInternalServerError)
		return
	}
	writeJSONResponse(w, http.StatusOK, views)
}

func (h *Handler) handleCreateCompanyInvitation(w http.ResponseWriter, r *http.Request) {
	ok, compID, caller := hasCompanyAdminPermission(w, r)
	if !ok {
		return
	}
	if !checkCompanyWriteAccess(w, r, caller, compID) {
		return
	}
	svc := getInvitationService()
	if svc == nil {
		writeJSONError(w, "invitations not configured", http.StatusServiceUnavailable)
		return
	}

	var req struct {
		Email string `json:"email"`
		Role  int32  `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, "invalid request body", http.StatusBadRequest)
		return
	}

	rawEmail := strings.TrimSpace(strings.ToLower(req.Email))
	addr, err := mail.ParseAddress(rawEmail)
	if rawEmail == "" || err != nil || addr == nil || addr.Address != rawEmail {
		writeJSONError(w, "valid email address is required", http.StatusBadRequest)
		return
	}

	role := users.Role(req.Role)
	if !isValidCompanyRole(role) {
		writeJSONError(w, "invalid role", http.StatusBadRequest)
		return
	}

	view, err := svc.Create(r.Context(), compID, rawEmail, caller.ID, role)
	if err != nil {
		switch {
		case errors.Is(err, invitations.ErrAlreadyMember):
			writeJSONError(w, "user is already a member of this company", http.StatusConflict)
		case errors.Is(err, invitations.ErrTooManyInvitations):
			writeJSONError(w, "too many pending invitations", http.StatusConflict)
		default:
			slog.ErrorContext(r.Context(), "failed to create invitation", "company_id", compID, "error", err)
			writeJSONError(w, "failed to create invitation", http.StatusInternalServerError)
		}
		return
	}

	companyName := ""
	if comp, err := companies.CreateCompanyClient(r.Context(), compID); err == nil && comp != nil {
		companyName = comp.Data.Name
	}
	if emailErr := notifications.SendCompanyInvitationEmail(
		r.Context(),
		compID,
		companyName,
		caller.Name,
		caller.Email,
		rawEmail,
		roleDisplayNameSwedish(role),
		view.ID,
		view.InviteURL,
	); emailErr != nil {
		slog.WarnContext(r.Context(), "Failed to send company invitation email", "company_id", compID, "email", rawEmail, "error", emailErr)
	}

	writeJSONResponse(w, http.StatusCreated, view)
}

func (h *Handler) handleRevokeCompanyInvitation(w http.ResponseWriter, r *http.Request) {
	ok, compID, caller := hasCompanyAdminPermission(w, r)
	if !ok {
		return
	}
	if !checkCompanyWriteAccess(w, r, caller, compID) {
		return
	}
	svc := getInvitationService()
	if svc == nil {
		writeJSONError(w, "invitations not configured", http.StatusServiceUnavailable)
		return
	}
	inviteID := strings.TrimSpace(r.PathValue("inviteid"))
	if inviteID == "" {
		writeJSONError(w, "invitation ID is required", http.StatusBadRequest)
		return
	}
	if err := svc.Revoke(r.Context(), compID, inviteID); err != nil {
		if errors.Is(err, invitations.ErrInvitationUsed) {
			writeJSONError(w, "invitation not found or already used", http.StatusNotFound)
			return
		}
		writeJSONError(w, "failed to revoke invitation", http.StatusInternalServerError)
		return
	}
	writeJSONResponse(w, http.StatusOK, map[string]string{"status": "success"})
}

func (h *Handler) handleGetInvitationInfo(w http.ResponseWriter, r *http.Request) {
	svc := getInvitationService()
	if svc == nil {
		writeJSONError(w, "invitations not configured", http.StatusServiceUnavailable)
		return
	}
	tokenStr := strings.TrimSpace(r.URL.Query().Get("token"))
	if tokenStr == "" {
		writeJSONError(w, "token query parameter is required", http.StatusBadRequest)
		return
	}
	info, err := svc.Inspect(r.Context(), tokenStr)
	if err != nil {
		switch {
		case errors.Is(err, invitations.ErrInvalidLink):
			writeJSONError(w, "invalid or expired invitation link", http.StatusUnauthorized)
		case errors.Is(err, invitations.ErrInvitationUsed):
			writeJSONError(w, "invitation not found or already used", http.StatusGone)
		default:
			writeJSONError(w, "failed to inspect invitation", http.StatusInternalServerError)
		}
		return
	}
	writeJSONResponse(w, http.StatusOK, map[string]any{
		"valid":              true,
		"company_id":         info.TargetID,
		"company_name":       info.TargetName,
		"invited_email":      info.InvitedEmail,
		"expires_at_unix_ms": info.ExpiresAtUnixMs,
	})
}

func (h *Handler) handleAcceptInvitation(w http.ResponseWriter, r *http.Request) {
	svc := getInvitationService()
	if svc == nil {
		writeJSONError(w, "invitations not configured", http.StatusServiceUnavailable)
		return
	}
	caller := users.GetUser(r.Context())
	if caller == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	res, err := svc.Accept(r.Context(), req.Token, caller.ID)
	if err != nil {
		switch {
		case errors.Is(err, invitations.ErrInvalidLink):
			writeJSONError(w, "invalid or expired invitation link", http.StatusUnauthorized)
		case errors.Is(err, invitations.ErrInvitationUsed):
			writeJSONError(w, "invitation not found or already used", http.StatusGone)
		default:
			writeJSONError(w, "failed to accept invitation", http.StatusInternalServerError)
		}
		return
	}
	writeJSONResponse(w, http.StatusOK, map[string]any{
		"status":       "success",
		"company_id":   res.TargetID,
		"company_name": res.TargetName,
	})
}
