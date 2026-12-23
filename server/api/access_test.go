package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"bokforing/common"
	"bokforing/companies"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

type mockDenyAccessChecker struct {
	allowWrite  bool
	allowCreate bool
}

func (m mockDenyAccessChecker) CanWriteCompany(context.Context, *users.User, int64) (bool, error) {
	return m.allowWrite, nil
}

func (m mockDenyAccessChecker) CanCreateCompany(context.Context, *users.User) (bool, error) {
	return m.allowCreate, nil
}

func TestAccessChecker_ReadOnlyMode(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	defer SetAccessChecker(nil)

	compID, err := companies.CreateCompany(context.Background(), "Read Only Test AB", "111", companies.CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	if err != nil {
		t.Fatalf("Failed to create test company: %v", err)
	}
	compIDStr := fmt.Sprintf("%d", compID)

	adminUser := &users.User{
		ID:    "user-ro-1",
		Email: "ro@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), adminUser.ID, compID, users.RoleAdmin)

	SetAccessChecker(mockDenyAccessChecker{allowWrite: false, allowCreate: false})

	mux := http.NewServeMux()
	HandleCompanyRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)
	HandleFilesRoutes(mux, func(next http.Handler) http.Handler { return next })
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Write request (PUT company) must return 402 Payment Required with ERROR_SUBSCRIPTION_REQUIRED.
	updateBytes, _ := proto.Marshal(&companies.CompanyProtoRow{Name: "Updated Name"})
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/companies/"+compIDStr, bytes.NewReader(updateBytes))
	putReq = putReq.WithContext(users.WithUser(putReq.Context(), adminUser))
	putRR := httptest.NewRecorder()
	mux.ServeHTTP(putRR, putReq)
	if putRR.Code != http.StatusPaymentRequired {
		t.Fatalf("Expected 402 Payment Required on PUT company, got %d", putRR.Code)
	}
	var apiErr common.ApiError
	if err := proto.Unmarshal(putRR.Body.Bytes(), &apiErr); err != nil {
		t.Fatalf("Failed to unmarshal ApiError: %v", err)
	}
	if apiErr.ErrorKey != "ERROR_SUBSCRIPTION_REQUIRED" {
		t.Errorf("Expected ERROR_SUBSCRIPTION_REQUIRED, got %q", apiErr.ErrorKey)
	}

	// 2. Write request via hasCompanyWritePermission (POST file upload request) must return 402.
	postFileReq := httptest.NewRequest(http.MethodPost, "/api/v1/companies/"+compIDStr+"/files/request-upload", bytes.NewReader([]byte("{}")))
	postFileReq = postFileReq.WithContext(users.WithUser(postFileReq.Context(), adminUser))
	postFileRR := httptest.NewRecorder()
	mux.ServeHTTP(postFileRR, postFileReq)
	if postFileRR.Code != http.StatusPaymentRequired {
		t.Fatalf("Expected 402 Payment Required on file upload request, got %d", postFileRR.Code)
	}

	// 3. Create company must return 402.
	createBytes, _ := proto.Marshal(&companies.CompanyProtoRow{Name: "New Co"})
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/companies", bytes.NewReader(createBytes))
	createReq = createReq.WithContext(users.WithUser(createReq.Context(), adminUser))
	createRR := httptest.NewRecorder()
	mux.ServeHTTP(createRR, createReq)
	if createRR.Code != http.StatusPaymentRequired {
		t.Fatalf("Expected 402 Payment Required on POST company, got %d", createRR.Code)
	}

	// 4. Delete company and create invitation must return 402.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/companies/"+compIDStr, nil)
	delReq = delReq.WithContext(users.WithUser(delReq.Context(), adminUser))
	delRR := httptest.NewRecorder()
	mux.ServeHTTP(delRR, delReq)
	if delRR.Code != http.StatusPaymentRequired {
		t.Fatalf("Expected 402 Payment Required on DELETE company, got %d", delRR.Code)
	}

	invReq := httptest.NewRequest(http.MethodPost, "/api/v1/companies/"+compIDStr+"/invitations", bytes.NewReader([]byte(`{"email":"new@example.com","role":1}`)))
	invReq = invReq.WithContext(users.WithUser(invReq.Context(), adminUser))
	invRR := httptest.NewRecorder()
	mux.ServeHTTP(invRR, invReq)
	if invRR.Code != http.StatusPaymentRequired {
		t.Fatalf("Expected 402 Payment Required on POST invitation, got %d", invRR.Code)
	}

	// 5. Read and export requests (including accounting data for SIE4 export) must still succeed (200 OK).
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/companies/"+compIDStr, nil)
	getReq = getReq.WithContext(users.WithUser(getReq.Context(), adminUser))
	getRR := httptest.NewRecorder()
	mux.ServeHTTP(getRR, getReq)
	if getRR.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK on GET company in read-only mode, got %d", getRR.Code)
	}

	exportReq := httptest.NewRequest(http.MethodGet, "/api/v1/companies/"+compIDStr+"/export", nil)
	exportReq = exportReq.WithContext(users.WithUser(exportReq.Context(), adminUser))
	exportRR := httptest.NewRecorder()
	mux.ServeHTTP(exportRR, exportReq)
	if exportRR.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK on GET company export in read-only mode, got %d", exportRR.Code)
	}

	accReq := httptest.NewRequest(http.MethodGet, "/api/v1/companies/"+compIDStr+"/accounting", nil)
	accReq = accReq.WithContext(users.WithUser(accReq.Context(), adminUser))
	accRR := httptest.NewRecorder()
	mux.ServeHTTP(accRR, accReq)
	if accRR.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK on GET accounting (SIE4 export/view) in read-only mode, got %d", accRR.Code)
	}
}
