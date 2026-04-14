package companies

import (
	"net/http"
	"strconv"

	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func HandleRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	// List companies
	mux.Handle("GET /api/companies", middleware(http.HandlerFunc(handleListCompanies)))

	// Create company
	mux.Handle("POST /api/companies", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotImplemented)
		w.Write([]byte(`{"error": "Not implemented"}`))
	})))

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
