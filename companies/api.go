package companies

import (
	"net/http"
	"strconv"

	"bokforing/users"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
)

func HandleRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// List companies
	mux.Handle("GET /api/companies", middleware(http.HandlerFunc(handleListCompanies)))

	// Create company
	mux.Handle("POST /api/companies", middleware(http.HandlerFunc(handleCreateCompany)))

	// Get company by ID
	mux.Handle("GET /api/companies/{id}", middleware(http.HandlerFunc(handleGetCompany)))

	// Update company by ID
	mux.Handle("PUT /api/companies/{id}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))

	// Delete company by ID
	mux.Handle("DELETE /api/companies/{id}", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))
}

func handleCreateCompany(w http.ResponseWriter, r *http.Request) {
	ctxUser := users.GetContextUser(r.Context())
	if ctxUser == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusInternalServerError)
		return
	}

	var req CompanyProtoRow
	if err := proto.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid protobuf message", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		http.Error(w, "Company name is required", http.StatusBadRequest)
		return
	}

	if utf8.RuneCountInString(name) > 50 {
		http.Error(w, "Company name is too long (max 50 characters)", http.StatusBadRequest)
		return
	}

	// Validate CompanyType
	if _, ok := CompanyProtoRow_CompanyType_name[int32(req.CompanyType)]; !ok {
		http.Error(w, "Invalid company type", http.StatusBadRequest)
		return
	}

	// Validate whitespace (only ' ' allowed)
	for _, r := range name {
		if unicode.IsSpace(r) && r != ' ' {
			http.Error(w, "Company name contains invalid whitespace characters", http.StatusBadRequest)
			return
		}
	}

	comps := GetCompanies()
	newID := comps.GetNextID()

	if err := comps.AddCompany(newID, name, req.LegalId, req.CompanyType); err != nil {
		slog.Error("Failed to add company", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Set user as admin
	if err := users.GetUsers().SetCompanyRole(ctxUser.ID, newID, users.RoleAdmin); err != nil {
		slog.Error("Failed to set company role for user", "user_id", ctxUser.ID, "company_id", newID, "error", err)
		// Note: Company is created, but role failed. This is a partial failure state.
		http.Error(w, "Internal server error during role assignment", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{"id": newID})
}

func handleListCompanies(w http.ResponseWriter, r *http.Request) {
	user := users.GetContextUser(r.Context())
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	fullUser := users.GetUsers().GetUserByID(user.ID)
	if fullUser == nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	var authCompanies []*CompanyProtoRow
	companiesAPI := GetCompanies()

	for _, right := range fullUser.CompanyRights {
		if right.Role.MayRead() {

			c := companiesAPI.GetCompanyByID(right.CompanyID)
			if c != nil {
				authCompanies = append(authCompanies, &CompanyProtoRow{
					Id:          c.ID,
					Name:        c.Name,
					LegalId:     c.LegalID,
					CompanyType: c.CompanyType,
				})
			}
		}
	}

	resp := &CompaniesProto{
		Companies: authCompanies,
	}

	w.Header().Set("Content-Type", "application/x-protobuf")
	
	out, err := proto.Marshal(resp)
	if err != nil {
		http.Error(w, "Error encoding protobuf response", http.StatusInternalServerError)
		return
	}
	
	w.Write(out)
}

func handleGetCompany(w http.ResponseWriter, r *http.Request) {
	user := users.GetContextUser(r.Context())
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	companyIDStr := r.PathValue("id")
	companyID, err := strconv.ParseInt(companyIDStr, 10, 32)
	if err != nil {
		http.Error(w, "Invalid company ID", http.StatusBadRequest)
		return
	}

	fullUser := users.GetUsers().GetUserByID(user.ID)
	if fullUser == nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	authorized := false
	for _, right := range fullUser.CompanyRights {
		if right.CompanyID == int32(companyID) {
			if right.Role.MayRead() {
				authorized = true
				break
			}
		}
	}

	if !authorized {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	c := GetCompanies().GetCompanyByID(int32(companyID))
	if c == nil {
		http.Error(w, "Company not found", http.StatusNotFound)
		return
	}

	resp := &CompanyProtoRow{
		Id:          c.ID,
		Name:        c.Name,
		LegalId:     c.LegalID,
		CompanyType: c.CompanyType,
	}

	w.Header().Set("Content-Type", "application/x-protobuf")
	
	out, err := proto.Marshal(resp)
	if err != nil {
		http.Error(w, "Error encoding protobuf response", http.StatusInternalServerError)
		return
	}
	
	w.Write(out)
}
