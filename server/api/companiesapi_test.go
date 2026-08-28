package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"bokforing/companies"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func TestHandleCreateCompany(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	// Setup context user
	ctxUser := &users.User{
		ID:    "user-123",
		Email: "admin@example.com",
	}

	// Add the user to the mock users table
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)

	reqPayload := &companies.CompanyProtoRow{
		Name:        "API Company",
		LegalId:     "555555-5555",
		CompanyType: companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE,
		Status:      companies.CompanyProtoRow_COMPANY_STATUS_MIGRATING, // Should be ignored
	}
	marshaled, _ := proto.Marshal(reqPayload)

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	req := httptest.NewRequest("POST", "/api/v1/companies", bytes.NewReader(marshaled))
	ctx := users.WithUser(req.Context(), ctxUser)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("Expected status 201 Created, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	rawID, exists := resp["id"]
	if !exists || rawID == nil {
		t.Fatal("Expected created ID in response, got empty")
	}

	idStr := rawID.(string)
	savedComp := companies.GetCompanyByString(idStr)
	if err := savedComp.UpdateFromStorage(); err != nil {
		t.Fatalf("Failed to load saved company: %v", err)
	}
	if savedComp.Data.Status != companies.CompanyProtoRow_COMPANY_STATUS_ACTIVE {
		t.Errorf("Expected Status to default to ACTIVE, got %v", savedComp.Data.Status)
	}

	// Confirm user was set as Admin
	updatedUser := users.GetUsers().GetUserByID(ctxUser.ID)
	if len(updatedUser.CompanyRights) != 1 || updatedUser.CompanyRights[0].Role != users.RoleAdmin {
		t.Errorf("Unexpected user roles: %+v", updatedUser.CompanyRights)
	}
}

func TestHandleListCompanies(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	// Create a company
	compID, _ := companies.CreateCompany(context.Background(), "Company A", "111", companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	compIDStr := fmt.Sprintf("%d", compID)

	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleContributor},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleContributor)

	mockStore.prefixes = []string{"companies/" + compIDStr + "/"}

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	req := httptest.NewRequest("GET", "/api/v1/companies", nil)
	ctx := users.WithUser(req.Context(), ctxUser)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	respBody, _ := io.ReadAll(rr.Body)
	var resp companies.CompaniesProto
	if err := proto.Unmarshal(respBody, &resp); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	if len(resp.Companies) != 1 || resp.Companies[0].Id != compID {
		t.Errorf("Unexpected list response: %+v", resp.Companies)
	}
}

func TestHandleGetCompany(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID, _ := companies.CreateCompany(context.Background(), "Company B", "222", companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	compIDStr := fmt.Sprintf("%d", compID)

	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	// Test Get Company (Success)
	req := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr, nil)
	ctx := users.WithUser(req.Context(), ctxUser)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var comp companies.CompanyProtoRow
	if err := proto.Unmarshal(rr.Body.Bytes(), &comp); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if comp.Name != "Company B" {
		t.Errorf("Unexpected company name: %s", comp.Name)
	}

	// Test Get Company (Forbidden)
	forbiddenUser := &users.User{
		ID:    "user-456",
		Email: "other@example.com",
	}
	_ = users.GetUsers().AddUser(forbiddenUser.Email, forbiddenUser.ID)

	req = httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr, nil)
	ctx = users.WithUser(req.Context(), forbiddenUser)
	req = req.WithContext(ctx)

	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden for unauthorized access, got %d", rr.Code)
	}
}

func TestHandleUpdateCompany(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID, _ := companies.CreateCompany(context.Background(), "Company C", "333", companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	compIDStr := fmt.Sprintf("%d", compID)

	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleContributor},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleContributor)

	updatePayload := &companies.CompanyProtoRow{
		Name:    "Updated C Inc",
		LegalId: "333-updated",
		VatId:   "SE333",
		Status:  companies.CompanyProtoRow_COMPANY_STATUS_LOCKED, // Should be ignored
	}
	marshaled, _ := proto.Marshal(updatePayload)

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	req := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr, bytes.NewReader(marshaled))
	ctx := users.WithUser(req.Context(), ctxUser)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var comp companies.CompanyProtoRow
	if err := proto.Unmarshal(rr.Body.Bytes(), &comp); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if comp.Name != "Updated C Inc" || comp.LegalId != "333-updated" {
		t.Errorf("Mismatched updated payload: %+v", &comp)
	}
	if comp.Status != companies.CompanyProtoRow_COMPANY_STATUS_ACTIVE {
		t.Errorf("Expected Status to remain ACTIVE, got %v", comp.Status)
	}
}

func TestHandleCreateCompanyValidationErrors(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctxUser := &users.User{
		ID:    "user-123",
		Email: "admin@example.com",
	}

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	// 1. Empty name validation
	reqPayload1 := &companies.CompanyProtoRow{Name: ""}
	marshaled1, _ := proto.Marshal(reqPayload1)
	req1 := httptest.NewRequest("POST", "/api/v1/companies", bytes.NewReader(marshaled1))
	req1 = req1.WithContext(users.WithUser(req1.Context(), ctxUser))
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected status 422 for empty name, got %d", rr1.Code)
	}

	// 2. Name too long validation
	longName := "abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz" // 52 characters
	reqPayload2 := &companies.CompanyProtoRow{Name: longName}
	marshaled2, _ := proto.Marshal(reqPayload2)
	req2 := httptest.NewRequest("POST", "/api/v1/companies", bytes.NewReader(marshaled2))
	req2 = req2.WithContext(users.WithUser(req2.Context(), ctxUser))
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected status 422 for long name, got %d", rr2.Code)
	}

	// 3. Name invalid whitespace
	reqPayload3 := &companies.CompanyProtoRow{Name: "Name\nWith\nNewlines"}
	marshaled3, _ := proto.Marshal(reqPayload3)
	req3 := httptest.NewRequest("POST", "/api/v1/companies", bytes.NewReader(marshaled3))
	req3 = req3.WithContext(users.WithUser(req3.Context(), ctxUser))
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected status 422 for invalid whitespace, got %d", rr3.Code)
	}

	// 4. Invalid company type validation
	reqPayload4 := &companies.CompanyProtoRow{
		Name:        "Valid Name",
		CompanyType: companies.CompanyProtoRow_CompanyType(99),
	}
	marshaled4, _ := proto.Marshal(reqPayload4)
	req4 := httptest.NewRequest("POST", "/api/v1/companies", bytes.NewReader(marshaled4))
	req4 = req4.WithContext(users.WithUser(req4.Context(), ctxUser))
	rr4 := httptest.NewRecorder()
	mux.ServeHTTP(rr4, req4)
	if rr4.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected status 422 for invalid company type, got %d", rr4.Code)
	}
}

func TestHandleUpdateCompanyForbidden(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID, _ := companies.CreateCompany(context.Background(), "Company C", "333", companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	compIDStr := fmt.Sprintf("%d", compID)

	// User has reader rights but not write rights
	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	updatePayload := &companies.CompanyProtoRow{
		Name:    "Updated C Inc",
		LegalId: "333-updated",
	}
	marshaled, _ := proto.Marshal(updatePayload)

	req := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr, bytes.NewReader(marshaled))
	req = req.WithContext(users.WithUser(req.Context(), ctxUser))

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden, got %d", rr.Code)
	}
}

func TestHandleGetAuditLogs(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctxUser := &users.User{
		ID:    "user-audit-1",
		Email: "audit@example.com",
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	// Create company via API
	reqPayload := &companies.CompanyProtoRow{
		Name:        "Audit Test Company",
		LegalId:     "999999-9999",
		CompanyType: companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE,
	}
	marshaled, _ := proto.Marshal(reqPayload)
	createReq := httptest.NewRequest("POST", "/api/v1/companies", bytes.NewReader(marshaled))
	createReq = createReq.WithContext(users.WithUser(createReq.Context(), ctxUser))

	createRR := httptest.NewRecorder()
	mux.ServeHTTP(createRR, createReq)

	if createRR.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created, got %d: %s", createRR.Code, createRR.Body.String())
	}

	var resp map[string]interface{}
	_ = json.Unmarshal(createRR.Body.Bytes(), &resp)
	compIDStr := resp["id"].(string)

	// Reload user with updated company rights
	fullUser := users.GetUsers().GetUserByID(ctxUser.ID)

	// Now fetch audit logs
	getReq := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/audit", nil)
	getReq = getReq.WithContext(users.WithUser(getReq.Context(), fullUser))

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, getReq)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var logs []map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &logs); err != nil {
		t.Fatalf("Failed to decode audit logs JSON: %v", err)
	}

	if len(logs) == 0 {
		t.Fatal("Expected at least 1 audit log entry, got 0")
	}

	foundCreate := false
	for _, l := range logs {
		if l["action"] == "COMPANY_CREATE" {
			foundCreate = true
			if l["module"] != "COMPANY" {
				t.Errorf("Expected module COMPANY, got %v", l["module"])
			}
		}
	}
	if !foundCreate {
		t.Errorf("Expected COMPANY_CREATE entry in audit logs, got: %+v", logs)
	}
}

