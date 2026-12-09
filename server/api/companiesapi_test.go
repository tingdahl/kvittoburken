package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bokforing/accounting"
	"bokforing/companies"
	"bokforing/users"

	"github.com/tingdahl/goutils/storage"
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
	_ = users.GetUsersClient().AddUser(ctxUser.Email, ctxUser.ID)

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
	updatedUser := users.GetUsersClient().GetUserByID(ctxUser.ID)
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
	_ = users.GetUsersClient().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleContributor)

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
	_ = users.GetUsersClient().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleReader)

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
	_ = users.GetUsersClient().AddUser(forbiddenUser.Email, forbiddenUser.ID)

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

	accClient, err := accounting.CreateAccountingClient(context.Background(), compIDStr)
	if err != nil {
		t.Fatalf("CreateAccountingClient failed: %v", err)
	}
	if err := accClient.ResetToDefault(context.Background(), false); err != nil {
		t.Fatalf("ResetToDefault failed: %v", err)
	}

	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleContributor},
		},
	}
	_ = users.GetUsersClient().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleContributor)

	updatePayload := &companies.CompanyProtoRow{
		Name:        "Updated C Inc",
		LegalId:     "333-updated",
		VatId:       "SE333",
		CompanyType: companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED,
		Status:      companies.CompanyProtoRow_COMPANY_STATUS_LOCKED, // Should be ignored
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
	if comp.Name != "Updated C Inc" || comp.LegalId != "333-updated" || comp.CompanyType != companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED {
		t.Errorf("Mismatched updated payload: %+v", &comp)
	}
	if comp.Status != companies.CompanyProtoRow_COMPANY_STATUS_ACTIVE {
		t.Errorf("Expected Status to remain ACTIVE, got %v", comp.Status)
	}

	// Verify accounting accounts were synced to AB (2081 & 2091 enabled)
	syncedAccClient, err := accounting.GetAccountingClient(context.Background(), compIDStr)
	if err != nil {
		t.Fatalf("GetAccountingClient failed: %v", err)
	}
	acc2081 := syncedAccClient.GetAccountByNumber(2081)
	acc2091 := syncedAccClient.GetAccountByNumber(2091)
	if acc2081 == nil || acc2081.Disabled || acc2081.Name == "" {
		t.Errorf("Expected account 2081 to be enabled with BAS name after AB switch, got %+v", acc2081)
	}
	if acc2091 == nil || acc2091.Disabled || acc2091.Name == "" {
		t.Errorf("Expected account 2091 to be enabled with BAS name after AB switch, got %+v", acc2091)
	}

	// Invalid company type should return 422
	invalidPayload := &companies.CompanyProtoRow{
		Name:        "Updated C Inc",
		CompanyType: companies.CompanyProtoRow_CompanyType(99),
	}
	invalidMarshaled, _ := proto.Marshal(invalidPayload)
	invalidReq := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr, bytes.NewReader(invalidMarshaled))
	invalidReq = invalidReq.WithContext(users.WithUser(invalidReq.Context(), ctxUser))
	invalidRR := httptest.NewRecorder()
	mux.ServeHTTP(invalidRR, invalidReq)
	if invalidRR.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for invalid company type on update, got %d", invalidRR.Code)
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
	_ = users.GetUsersClient().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleReader)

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
	_ = users.GetUsersClient().AddUser(ctxUser.Email, ctxUser.ID)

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
	fullUser := users.GetUsersClient().GetUserByID(ctxUser.ID)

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

func TestHandleExportCompany(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctxUser := &users.User{
		ID:    "user-export-test",
		Email: "export-admin@example.com",
	}
	_ = users.GetUsersClient().AddUser(ctxUser.Email, ctxUser.ID)

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	// Create a test company
	reqPayload := &companies.CompanyProtoRow{
		Name:        "Export Company AB",
		LegalId:     "556000-1111",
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

	fullUser := users.GetUsersClient().GetUserByID(ctxUser.ID)

	// Test 1: Unauthorized
	unauthReq := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/export", nil)
	unauthRR := httptest.NewRecorder()
	mux.ServeHTTP(unauthRR, unauthReq)
	if unauthRR.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 Unauthorized, got %d", unauthRR.Code)
	}

	// Test 2: Forbidden (user with no rights)
	forbiddenUser := &users.User{ID: "other-user", Email: "other@example.com"}
	forbidReq := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/export", nil)
	forbidReq = forbidReq.WithContext(users.WithUser(forbidReq.Context(), forbiddenUser))
	forbidRR := httptest.NewRecorder()
	mux.ServeHTTP(forbidRR, forbidReq)
	if forbidRR.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden, got %d", forbidRR.Code)
	}

	// Test 3: Authorized Export
	exportReq := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/export", nil)
	exportReq = exportReq.WithContext(users.WithUser(exportReq.Context(), fullUser))
	exportRR := httptest.NewRecorder()
	mux.ServeHTTP(exportRR, exportReq)

	if exportRR.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK, got %d: %s", exportRR.Code, exportRR.Body.String())
	}

	if ct := exportRR.Header().Get("Content-Type"); ct != "application/zip" {
		t.Errorf("Expected Content-Type application/zip, got %s", ct)
	}

	zipBytes := exportRR.Body.Bytes()
	zipReader, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("Failed to parse response as zip: %v", err)
	}

	if len(zipReader.File) == 0 {
		t.Fatal("Expected files in zip archive, got 0")
	}

	expectedPrefix := fmt.Sprintf("companies/%s/", compIDStr)
	for _, f := range zipReader.File {
		if !strings.HasPrefix(f.Name, expectedPrefix) {
			t.Errorf("Expected zip file name to start with '%s', got '%s'", expectedPrefix, f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			t.Errorf("Failed to open zip entry %s: %v", f.Name, err)
			continue
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Errorf("Failed to read zip entry %s: %v", f.Name, err)
		}
		if len(data) == 0 {
			t.Errorf("Expected non-empty data in zip entry %s", f.Name)
		}
	}
}

func TestHandleDeleteAndUndeleteCompany(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID, _ := companies.CreateCompany(context.Background(), "Company Delete Test", "999", companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	compIDStr := fmt.Sprintf("%d", compID)

	adminUser := &users.User{
		ID:    "admin-user",
		Email: "admin@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), adminUser.ID, compID, users.RoleAdmin)

	mockStore.prefixes = []string{"companies/" + compIDStr + "/"}

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	// 1. Delete company
	delReq := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr, nil)
	delReq = delReq.WithContext(users.WithUser(delReq.Context(), adminUser))
	delRR := httptest.NewRecorder()
	mux.ServeHTTP(delRR, delReq)

	if delRR.Code != http.StatusOK {
		t.Fatalf("Expected DELETE to return 200 OK, got %d", delRR.Code)
	}

	comp := companies.GetCompany(compID)
	_ = comp.UpdateFromStorage()
	if comp.Data.DeleteOnDateid == 0 {
		t.Fatalf("Expected company to be soft-deleted (delete_on_dateid != 0)")
	}

	// 2. List companies should still include the deleted company
	listReq := httptest.NewRequest("GET", "/api/v1/companies", nil)
	listReq = listReq.WithContext(users.WithUser(listReq.Context(), adminUser))
	listRR := httptest.NewRecorder()
	mux.ServeHTTP(listRR, listReq)

	if listRR.Code != http.StatusOK {
		t.Fatalf("Expected GET /api/v1/companies to return 200 OK, got %d", listRR.Code)
	}

	var listResp companies.CompaniesProto
	if err := proto.Unmarshal(listRR.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("Failed to unmarshal list response: %v", err)
	}
	if len(listResp.Companies) != 1 || listResp.Companies[0].DeleteOnDateid == 0 {
		t.Fatalf("Expected list to include soft-deleted company with delete_on_dateid set, got %+v", listResp.Companies)
	}

	// 3. Undelete company
	undelReq := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/undelete", nil)
	undelReq = undelReq.WithContext(users.WithUser(undelReq.Context(), adminUser))
	undelRR := httptest.NewRecorder()
	mux.ServeHTTP(undelRR, undelReq)

	if undelRR.Code != http.StatusOK {
		t.Fatalf("Expected POST .../undelete to return 200 OK, got %d", undelRR.Code)
	}

	_ = comp.UpdateFromStorage()
	if comp.Data.DeleteOnDateid != 0 {
		t.Fatalf("Expected company to be undeleted (delete_on_dateid == 0), got %d", comp.Data.DeleteOnDateid)
	}
}

func TestHandleImportCompany(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	adminUser := &users.User{
		ID:    "user-import-1",
		Email: "importer@example.com",
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)

	compRow := &companies.CompanyProtoRow{
		Id:          999999, // Old ID
		Name:        "Imported Corp",
		LegalId:     "556677-8899",
		CompanyType: companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED,
		Status:      companies.CompanyProtoRow_COMPANY_STATUS_ACTIVE,
	}
	compBytes, _ := proto.Marshal(compRow)
	compZstBytes, err := storage.CompressZstd(compBytes)
	if err != nil {
		t.Fatalf("Failed to compress company protobuf: %v", err)
	}

	importPayload := map[string]interface{}{
		"company_data":       base64.StdEncoding.EncodeToString(compZstBytes),
		"accounting_data":    base64.StdEncoding.EncodeToString([]byte("mock-accounting-data")),
		"files_catalog_data": base64.StdEncoding.EncodeToString([]byte("mock-files-catalog")),
		"file_keys":          []string{"files/receipt-1.pdf", "audit/1700_uuid.json"},
	}
	payloadBytes, _ := json.Marshal(importPayload)

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	req := httptest.NewRequest("POST", "/api/v1/companies/import", bytes.NewReader(payloadBytes))
	req = req.WithContext(users.WithUser(req.Context(), adminUser))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("Expected status 201 Created, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to parse response: %v", err)
	}

	newIDStr, ok := resp["id"].(string)
	if !ok || newIDStr == "" || newIDStr == "999999" {
		t.Fatalf("Expected new generated company ID, got %v", resp["id"])
	}

	urls, ok := resp["signed_upload_urls"].(map[string]interface{})
	if !ok || len(urls) != 2 {
		t.Fatalf("Expected 2 signed upload URLs, got %+v", urls)
	}

	// Verify imported company in docstore
	savedComp := companies.GetCompanyByString(newIDStr)
	if err := savedComp.UpdateFromStorage(); err != nil {
		t.Fatalf("Failed to load imported company: %v", err)
	}
	if savedComp.Data.Name != "Imported Corp" || savedComp.Data.LegalId != "556677-8899" {
		t.Errorf("Unexpected company data: %+v", &savedComp.Data)
	}

	// Verify user is Admin in new company
	u := users.GetUsersClient().GetUserByID(adminUser.ID)
	if u == nil {
		t.Fatalf("Expected user to exist")
	}
	if !u.MayDeleteCompany(savedComp.Data.Id) {
		t.Errorf("Expected user to have Admin role on new company")
	}
}
