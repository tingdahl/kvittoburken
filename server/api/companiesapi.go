package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"bokforing/accounting"
	"bokforing/audit"
	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
	"bokforing/users"

	"github.com/tingdahl/goutils/httputil"

	"google.golang.org/protobuf/proto"
)

type Handler struct {
	auditLog *slog.Logger
}

func HandleCompanyRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler, logger *slog.Logger) {
	h := &Handler{auditLog: logger}

	// List companies
	mux.Handle("GET /api/v1/companies", middleware(http.HandlerFunc(h.handleListCompanies)))

	// Create company
	mux.Handle("POST /api/v1/companies", middleware(http.HandlerFunc(h.handleCreateCompany)))

	// Get company by ID
	mux.Handle("GET /api/v1/companies/{compid}", middleware(http.HandlerFunc(h.handleGetCompany)))

	// Update company by ID
	mux.Handle("PUT /api/v1/companies/{compid}", middleware(http.HandlerFunc(h.handleUpdateCompany)))

	// Delete company by ID
	mux.Handle("DELETE /api/v1/companies/{compid}", middleware(http.HandlerFunc(h.handleDeleteCompany)))

	// Undelete company by ID
	mux.Handle("POST /api/v1/companies/{compid}/undelete", middleware(http.HandlerFunc(h.handleUndeleteCompany)))

	// Get company audit logs
	mux.Handle("GET /api/v1/companies/{compid}/audit", middleware(http.HandlerFunc(h.handleGetAuditLogs)))

	// Export company files as ZIP
	mux.Handle("GET /api/v1/companies/{compid}/export", middleware(http.HandlerFunc(h.handleExportCompany)))

	// Import company data from backup
	mux.Handle("POST /api/v1/companies/import", middleware(http.HandlerFunc(h.handleImportCompany)))

	// Company users & invitations
	mux.Handle("GET /api/v1/companies/{compid}/users", middleware(http.HandlerFunc(h.handleListCompanyUsers)))
	mux.Handle("PUT /api/v1/companies/{compid}/users/{userid}", middleware(http.HandlerFunc(h.handleUpdateCompanyUserRole)))
	mux.Handle("DELETE /api/v1/companies/{compid}/users/{userid}", middleware(http.HandlerFunc(h.handleRemoveCompanyUser)))
	mux.Handle("GET /api/v1/companies/{compid}/invitations", middleware(http.HandlerFunc(h.handleListCompanyInvitations)))
	mux.Handle("POST /api/v1/companies/{compid}/invitations", middleware(http.HandlerFunc(h.handleCreateCompanyInvitation)))
	mux.Handle("DELETE /api/v1/companies/{compid}/invitations/{inviteid}", middleware(http.HandlerFunc(h.handleRevokeCompanyInvitation)))
	mux.Handle("GET /api/v1/invitations/info", http.HandlerFunc(h.handleGetInvitationInfo))
	mux.Handle("POST /api/v1/invitations/accept", middleware(http.HandlerFunc(h.handleAcceptInvitation)))
}

// getCompanyIDFromRequest extracts the company ID from the route path parameter.
func getCompanyIDFromRequest(r *http.Request) (int64, error) {
	return httputil.GetInt64Param(r, compIdRouteParam)
}

// validateCompanyName checks common name constraints and writes a validation error if invalid.
// Returns true if validation passed, false if an error was written to the response.
func validateCompanyName(w http.ResponseWriter, name string) bool {
	if name == "" {
		WriteValidationError(w, "ERROR_NAME_REQUIRED", "Company name is required")
		return false
	}

	if utf8.RuneCountInString(name) > 50 {
		WriteValidationError(w, "ERROR_NAME_TOO_LONG", "Company name is too long (max 50 characters)")
		return false
	}

	for _, r := range name {
		if unicode.IsSpace(r) && r != ' ' {
			WriteValidationError(w, "ERROR_NAME_INVALID_WHITESPACE", "Company name contains invalid whitespace characters")
			return false
		}
	}

	return true
}

type companyInitializerFunc func(ctx context.Context, body []byte) (companyID int64, auditMsg string, auditAttrs []any, extraResp map[string]interface{}, ok bool)

func (h *Handler) executeCompanyCreation(w http.ResponseWriter, r *http.Request, initFn companyInitializerFunc) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	if !checkCompanyCreateAccess(w, r, user) {
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	compID, auditMsg, auditAttrs, extraResp, ok := initFn(ctx, body)
	if !ok {
		return
	}

	// Assign calling user as RoleAdmin in multi-user mode
	if !user.LocalSingleUser {
		if err := users.GetUsersClient().SetCompanyRole(ctx, user.ID, compID, users.RoleAdmin); err != nil {
			slog.ErrorContext(ctx, "Failed to set company role for user", "user_id", user.ID, "company_id", compID, "error", err)
			http.Error(w, "Internal server error during role assignment", http.StatusInternalServerError)
			return
		}
	}

	if onCreated := getOnCompanyCreated(); onCreated != nil {
		if err := onCreated(ctx, user, compID); err != nil {
			slog.ErrorContext(ctx, "OnCompanyCreated hook failed", "user_id", user.ID, "company_id", compID, "error", err)
		}
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(ctx, auditMsg, append(auditAttrs, "userId", user.ID)...)
	}

	resp := map[string]interface{}{
		"id": strconv.FormatInt(compID, 10),
	}
	for k, v := range extraResp {
		resp[k] = v
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Handler) handleCreateCompany(w http.ResponseWriter, r *http.Request) {
	h.executeCompanyCreation(w, r, func(ctx context.Context, body []byte) (int64, string, []any, map[string]interface{}, bool) {
		var req companies.CompanyProtoRow
		if err := proto.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
			return 0, "", nil, nil, false
		}

		name := strings.TrimSpace(req.Name)
		if !validateCompanyName(w, name) {
			return 0, "", nil, nil, false
		}

		// Validate CompanyType
		if _, ok := companies.CompanyProtoRow_CompanyType_name[int32(req.CompanyType)]; !ok {
			WriteValidationError(w, "ERROR_INVALID_COMPANY_TYPE", "Invalid company type")
			return 0, "", nil, nil, false
		}

		newID, err := companies.CreateCompany(ctx, name, req.LegalId, req.CompanyType)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to create company", "error", err)
			http.Error(w, common.InternalServerError, http.StatusInternalServerError)
			return 0, "", nil, nil, false
		}

		newIDStr := strconv.FormatInt(newID, 10)

		acc, err := accounting.CreateAccountingClient(ctx, newIDStr)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to create accounting document", "error", err)
			companies.DeleteCompany(ctx, newID)
			http.Error(w, common.InternalServerError, http.StatusInternalServerError)
			return 0, "", nil, nil, false
		}

		err = acc.ResetToDefault(ctx, req.CompanyType == companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to reset accounts", "error", err)
			companies.DeleteCompany(ctx, newID)
			http.Error(w, common.InternalServerError, http.StatusInternalServerError)
			return 0, "", nil, nil, false
		}

		// Initialize empty files catalog
		filesClient, err := files.CreateFilesClient(ctx, newIDStr)
		if err == nil {
			_ = filesClient.Update(ctx, func(msg proto.Message) error {
				return nil
			})
		}

		auditAttrs := []any{
			"companyId", newID,
			"name", name,
			"legalId", req.LegalId,
			"companyType", req.CompanyType,
		}

		return newID, "Created company", auditAttrs, nil, true
	})
}

func (h *Handler) handleUpdateCompany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	id, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !user.MayWriteCompany(id) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	if !checkCompanyWriteAccess(w, r, user, id) {
		return
	}

	body, err := httputil.ReadLimitedBody(w, r, httputil.DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req companies.CompanyProtoRow
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, common.InvalidProtobufMessage, http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if !validateCompanyName(w, name) {
		return
	}

	if _, ok := companies.CompanyProtoRow_CompanyType_name[int32(req.CompanyType)]; !ok {
		WriteValidationError(w, "ERROR_INVALID_COMPANY_TYPE", "Invalid company type")
		return
	}

	_, err = companies.UpdateCompany(ctx, id, name, strings.TrimSpace(req.LegalId), strings.TrimSpace(req.VatId), req.CompanyType)
	if err != nil {
		slog.Error("Failed to update company", "id", id, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	acc, err := accounting.GetAccountingClient(ctx, strconv.FormatInt(id, 10))
	if err != nil {
		slog.Error("Failed to get accounting client after company update", "id", id, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	if err := acc.SyncCompanyType(ctx, req.CompanyType == companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED); err != nil {
		slog.Error("Failed to sync accounting accounts for company type", "id", id, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(ctx, "Updated company",
			"companyId", id,
			"name", name,
			"legalId", req.LegalId,
			"vatId", req.VatId,
			"companyType", req.CompanyType,
			"userId", user.ID)
	}

	// Return the updated company as protobuf
	comp := companies.GetCompany(id)
	if err := comp.UpdateFromStorage(); err != nil {
		slog.Error("Failed to read updated company", "id", id, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	data, err := proto.Marshal(&comp.Data)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}
	w.Write(data)
}

func (h *Handler) handleDeleteCompany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	id, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !user.MayDeleteCompany(id) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}
	if !checkCompanyWriteAccess(w, r, user, id) {
		return
	}

	if err := companies.SoftDeleteCompany(r.Context(), id); err != nil {
		slog.Error("Failed to delete company", "id", id, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(r.Context(), "Deleted company",
			"companyId", id,
			"userId", user.ID)
	}
}

func (h *Handler) handleUndeleteCompany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	id, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !user.MayWriteCompany(id) && !user.MayDeleteCompany(id) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	if !checkCompanyWriteAccess(w, r, user, id) {
		return
	}

	if err := companies.UndeleteCompany(r.Context(), id); err != nil {
		slog.Error("Failed to undelete company", "id", id, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(r.Context(), "Undeleted company",
			"companyId", id,
			"userId", user.ID)
	}

	w.WriteHeader(http.StatusOK)
}

func (h *Handler) handleListCompanies(w http.ResponseWriter, r *http.Request) {
	user := users.GetUser(r.Context())
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	if !user.LocalSingleUser {
		fullUser := users.GetUsersClient().GetUserByID(user.ID)
		if fullUser == nil {
			http.Error(w, common.UserNotFoundError, http.StatusNotFound)
			return
		}
	}

	comps, err := companies.ListCompanies(r.Context(), true)
	if err != nil {
		slog.Error("Failed to list companies", "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	// Filter companies where user has rights (or include all in local single-user mode)
	var companyIds []string
	var userComps []*companies.CompanyProtoRow
	for _, comp := range comps {
		if user.LocalSingleUser {
			userComps = append(userComps, comp)
			companyIds = append(companyIds, strconv.FormatInt(comp.Id, 10))
			continue
		}
		for _, right := range user.CompanyRights {
			if right.CompanyID == comp.Id {
				userComps = append(userComps, comp)
				companyIds = append(companyIds, strconv.FormatInt(comp.Id, 10))
				break
			}
		}
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	resp := &companies.CompaniesProto{Companies: userComps}
	data, err := proto.Marshal(resp)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(r.Context(), "Read companies", "companyIds", strings.Join(companyIds, ", "))
	}

	w.Write(data)
}

func (h *Handler) handleGetCompany(w http.ResponseWriter, r *http.Request) {
	user := users.GetUser(r.Context())
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	id, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !user.MayReadCompany(id) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	comp := companies.GetCompany(id)
	if err := comp.UpdateFromStorage(); err != nil {
		slog.Error("Failed to load company", "id", id, "error", err)
		http.Error(w, common.CompanyNotFoundError, http.StatusNotFound)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	data, err := proto.Marshal(&comp.Data)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(r.Context(), "Read company", "companyId", id)
	}

	w.Write(data)
}

func (h *Handler) handleGetAuditLogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	compIDInt, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !user.MayReadCompany(compIDInt) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	limit := 500
	if l := r.URL.Query().Get("limit"); l != "" {
		if val, err := strconv.Atoi(l); err == nil && val > 0 {
			limit = val
			if limit > 1000 {
				limit = 1000
			}
		}
	}

	compIDStr := strconv.FormatInt(compIDInt, 10)
	entries, err := audit.GetAuditLogs(ctx, compIDStr, limit)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get audit logs", "company_id", compIDStr, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationJson)
	_ = json.NewEncoder(w).Encode(entries)
}

func (h *Handler) handleExportCompany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	compIDInt, err := getCompanyIDFromRequest(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !user.MayWriteCompany(compIDInt) {
		http.Error(w, common.Forbidden, http.StatusForbidden)
		return
	}

	filename := fmt.Sprintf("company-%d-export.zip", compIDInt)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))

	count, err := companies.ExportCompanyZip(ctx, compIDInt, w)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to export company zip", "companyId", compIDInt, "error", err)
		return
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(ctx, "Exported company zip",
			"companyId", compIDInt,
			"fileCount", count,
			"userId", user.ID)
	}
}

func (h *Handler) handleImportCompany(w http.ResponseWriter, r *http.Request) {
	h.executeCompanyCreation(w, r, func(ctx context.Context, body []byte) (int64, string, []any, map[string]interface{}, bool) {
		var req companies.ImportCompanyDataPayload
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, common.InvalidJsonPayload, http.StatusBadRequest)
			return 0, "", nil, nil, false
		}

		result, err := companies.ImportCompanyData(ctx, req)
		if err != nil {
			slog.ErrorContext(ctx, "Failed to import company data", "error", err)
			http.Error(w, "Failed to import company data", http.StatusBadRequest)
			return 0, "", nil, nil, false
		}

		auditAttrs := []any{
			"companyId", result.ID,
			"filesCount", len(req.FileKeys),
		}
		extraResp := map[string]interface{}{
			"signed_upload_urls": result.SignedUploadURLs,
		}

		return result.ID, "Imported company from backup", auditAttrs, extraResp, true
	})
}
