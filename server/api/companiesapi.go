package api

import (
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
	"bokforing/companies"
	"bokforing/files"
	"bokforing/users"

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

func (h *Handler) handleCreateCompany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ctxUser := users.GetUser(ctx)
	if ctxUser == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	body, err := ReadLimitedBody(w, r, DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req companies.CompanyProtoRow
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if !validateCompanyName(w, name) {
		return
	}

	// Validate CompanyType
	if _, ok := companies.CompanyProtoRow_CompanyType_name[int32(req.CompanyType)]; !ok {
		WriteValidationError(w, "ERROR_INVALID_COMPANY_TYPE", "Invalid company type")
		return
	}

	newID, err := companies.CreateCompany(ctx, name, req.LegalId, req.CompanyType)
	if err != nil {
		slog.Error("Failed to create company", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	newIDStr := strconv.FormatInt(newID, 10)

	acc, err := accounting.CreateAccountingClient(ctx, newIDStr)
	if err != nil {
		slog.Error("Failed to create accounting document", "error", err)
		companies.DeleteCompany(ctx, newID)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	err = acc.ResetToDefault(ctx, req.CompanyType == companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED)
	if err != nil {
		slog.Error("Failed to reset accounts", "error", err)
		companies.DeleteCompany(ctx, newID)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Initialize empty files catalog
	filesClient, err := files.CreateFilesClient(ctx, newIDStr)
	if err == nil {
		_ = filesClient.Update(ctx, func(msg proto.Message) error {
			return nil
		})
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(ctx, "Created company",
			"companyId", newID,
			"name", name,
			"legalId", req.LegalId,
			"companyType", req.CompanyType,
			"userId", ctxUser.ID)
	}

	// Set user as admin
	if err := users.GetUsers().SetCompanyRole(ctx, ctxUser.ID, newID, users.RoleAdmin); err != nil {
		slog.Error("Failed to set company role for user", "user_id", ctxUser.ID, "company_id", newID, "error", err)
		http.Error(w, "Internal server error during role assignment", http.StatusInternalServerError)
		return
	}

	w.Header().Set(ContentTypeString, ContentTypeApplicationJson)
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"id": strconv.FormatInt(newID, 10)})
}

func (h *Handler) handleUpdateCompany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	id, compidStr, ok := GetCompanyID(w, r)
	if !ok {
		return
	}
	_ = compidStr

	if !user.MayWriteCompany(id) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	body, err := ReadLimitedBody(w, r, DefaultMaxRequestBodySize)
	if err != nil {
		return
	}

	var req companies.CompanyProtoRow
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if !validateCompanyName(w, name) {
		return
	}

	if err := companies.UpdateCompany(ctx, id, name, strings.TrimSpace(req.LegalId), strings.TrimSpace(req.VatId)); err != nil {
		slog.Error("Failed to update company", "id", id, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(ctx, "Updated company",
			"companyId", id,
			"name", name,
			"legalId", req.LegalId,
			"vatId", req.VatId,
			"userId", user.ID)
	}

	// Return the updated company as protobuf
	comp := companies.GetCompany(id)
	if err := comp.UpdateFromStorage(); err != nil {
		slog.Error("Failed to read updated company", "id", id, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set(ContentTypeString, ContentTypeApplicationProtobuf)
	data, err := proto.Marshal(&comp.Data)
	if err != nil {
		slog.Error("Failed to marshal updated company", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Write(data)
}

func (h *Handler) handleDeleteCompany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	id, _, ok := GetCompanyID(w, r)
	if !ok {
		return
	}

	if !user.MayDeleteCompany(id) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	if err := companies.SoftDeleteCompany(r.Context(), id); err != nil {
		slog.Error("Failed to delete company", "id", id, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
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
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	id, _, ok := GetCompanyID(w, r)
	if !ok {
		return
	}

	if !user.MayWriteCompany(id) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	if err := companies.UndeleteCompany(r.Context(), id); err != nil {
		slog.Error("Failed to undelete company", "id", id, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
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
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	fullUser := users.GetUsers().GetUserByID(user.ID)
	if fullUser == nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	comps, err := companies.ListCompanies(r.Context(), true)
	if err != nil {
		slog.Error("Failed to list companies", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Filter companies where user has rights
	var companyIds []string
	var userComps []*companies.CompanyProtoRow
	for _, comp := range comps {
		for _, right := range user.CompanyRights {
			if right.CompanyID == comp.Id {
				userComps = append(userComps, comp)
				companyIds = append(companyIds, strconv.FormatInt(comp.Id, 10))
				break
			}
		}
	}

	w.Header().Set(ContentTypeString, ContentTypeApplicationProtobuf)
	resp := &companies.CompaniesProto{Companies: userComps}
	data, err := proto.Marshal(resp)
	if err != nil {
		slog.Error("Failed to marshal companies response", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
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
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	id, _, ok := GetCompanyID(w, r)
	if !ok {
		return
	}

	if !user.MayReadCompany(id) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	comp := companies.GetCompany(id)
	if err := comp.UpdateFromStorage(); err != nil {
		slog.Error("Failed to load company", "id", id, "error", err)
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}

	w.Header().Set(ContentTypeString, ContentTypeApplicationProtobuf)
	data, err := proto.Marshal(&comp.Data)
	if err != nil {
		slog.Error("Failed to marshal company", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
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
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	compIDInt, compid, ok := GetCompanyID(w, r)
	if !ok {
		return
	}

	if !user.MayReadCompany(compIDInt) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	limit := 500
	if l := r.URL.Query().Get("limit"); l != "" {
		if val, err := strconv.Atoi(l); err == nil && val > 0 {
			limit = val
		}
	}

	entries, err := audit.GetAuditLogs(ctx, compid, limit)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get audit logs", "company_id", compid, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set(ContentTypeString, ContentTypeApplicationJson)
	_ = json.NewEncoder(w).Encode(entries)
}

func (h *Handler) handleExportCompany(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := users.GetUser(ctx)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	compIDInt, compid, ok := GetCompanyID(w, r)
	if !ok {
		return
	}

	if !user.MayWriteCompany(compIDInt) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	filename := fmt.Sprintf("company-%d-export.zip", compIDInt)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))

	count, err := companies.ExportCompanyZip(ctx, compIDInt, w)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to export company zip", "companyId", compid, "error", err)
		return
	}

	if h.auditLog != nil {
		h.auditLog.InfoContext(ctx, "Exported company zip",
			"companyId", compIDInt,
			"fileCount", count,
			"userId", user.ID)
	}
}

