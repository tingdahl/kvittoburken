package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"bokforing/common"
	"bokforing/companies"
	"bokforing/storage"
	"bokforing/transactions"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)


type mockStorageClient struct {
	mu        sync.Mutex
	data      map[string][]byte
	revisions map[string]string
	prefixes  []string
}

func newMockStorageClient() *mockStorageClient {
	return &mockStorageClient{
		data:      make(map[string][]byte),
		revisions: make(map[string]string),
	}
}

func (m *mockStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, exists := m.data[object]
	if !exists {
		return nil, "", errors.New("storage: object doesn't exist")
	}
	return data, m.revisions[object], nil
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	currentRev := m.revisions[object]
	if revision != currentRev {
		return "", storage.RevisionWriteError
	}
	m.data[object] = data
	newRev := "rev-" + revision + "-1"
	m.revisions[object] = newRev
	return newRev, nil
}

func (m *mockStorageClient) GetCurrentRevision(ctx context.Context, bucket string, object string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revisions[object], nil
}

func (m *mockStorageClient) WriteObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[object] = data
	m.revisions[object] = "rev-simple"
	return "rev-simple", nil
}

func (m *mockStorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "https://mock-s3-link.com/" + bucket + "/" + object, nil
}

func (m *mockStorageClient) DeleteObject(ctx context.Context, bucket string, object string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, object)
	delete(m.revisions, object)
	return nil
}

func (m *mockStorageClient) ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error) {
	return m.prefixes, nil
}

func setupAPIEnv(mockStore *mockStorageClient) {
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})
	storage.BucketName = "test-bucket"
	mockStore.data["users.pb"] = []byte{}
	mockStore.revisions["users.pb"] = ""
	companies.SetStorageClientForTest(mockStore, "test-bucket")
	users.Init()
}

func TestHandleGetFiles(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "company-abc"
	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(ctxUser.ID, compID, users.RoleReader)

	// Populate mock files in store
	transactionsData := []byte("mock transactions protobuf data")
	mockStore.data[companies.TransactionsObjectName(compID)] = transactionsData
	mockStore.revisions[companies.TransactionsObjectName(compID)] = "rev-tx"

	accountsData := []byte("mock accounts protobuf data")
	mockStore.data[companies.AccountsObjectName(compID)] = accountsData
	mockStore.revisions[companies.AccountsObjectName(compID)] = "rev-ac"

	mux := http.NewServeMux()
	HandleTransactionRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Test handleGetTransactionsFile (Success)
	req1 := httptest.NewRequest("GET", "/api/v1/companies/"+compID+"/transactions", nil)
	req1 = req1.WithContext(users.WithUser(req1.Context(), ctxUser))
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, req1)

	if rr1.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr1.Code, rr1.Body.String())
	}
	var res1 map[string]string
	if err := json.Unmarshal(rr1.Body.Bytes(), &res1); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}
	expectedLoc1 := "https://mock-s3-link.com/test-bucket/" + companies.TransactionsObjectName(compID)
	if res1["url"] != expectedLoc1 {
		t.Errorf("Expected URL %s, got %s", expectedLoc1, res1["url"])
	}

	// 2. Test handleGetAccountsFile (Success)
	req2 := httptest.NewRequest("GET", "/api/v1/companies/"+compID+"/accounts", nil)
	req2 = req2.WithContext(users.WithUser(req2.Context(), ctxUser))
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr2.Code, rr2.Body.String())
	}
	var res2 map[string]string
	if err := json.Unmarshal(rr2.Body.Bytes(), &res2); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}
	expectedLoc2 := "https://mock-s3-link.com/test-bucket/" + companies.AccountsObjectName(compID)
	if res2["url"] != expectedLoc2 {
		t.Errorf("Expected URL %s, got %s", expectedLoc2, res2["url"])
	}

	// 3. Test handleGetTransactionsFile (Forbidden)
	forbiddenUser := &users.User{
		ID:    "user-456",
		Email: "other@example.com",
	}
	_ = users.GetUsers().AddUser(forbiddenUser.Email, forbiddenUser.ID)

	req3 := httptest.NewRequest("GET", "/api/v1/companies/"+compID+"/transactions", nil)
	req3 = req3.WithContext(users.WithUser(req3.Context(), forbiddenUser))
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, req3)

	if rr3.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden for unauthorized access, got %d", rr3.Code)
	}

	// 4. Test handleGetTransactionsFile (Not Found)
	req4 := httptest.NewRequest("GET", "/api/v1/companies/nonexistent/transactions", nil)
	req4 = req4.WithContext(users.WithUser(req4.Context(), ctxUser))
	rr4 := httptest.NewRecorder()
	mux.ServeHTTP(rr4, req4)

	if rr4.Code != http.StatusForbidden { // Wait, user has no rights to nonexistent, so it returns 403 Forbidden before 404!
		t.Errorf("Expected status 403 Forbidden for missing company rights, got %d", rr4.Code)
	}
}

func TestHandleCreateTransaction(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "company-tx-test"
	adminUser := &users.User{
		ID:    "admin-user-1",
		Email: "admin@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readerUser := &users.User{
		ID:    "reader-user-2",
		Email: "reader@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsers().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsers().SetCompanyRole(adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsers().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsers().SetCompanyRole(readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleTransactionRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Successful creation
	validTx := &transactions.TransactionRowProto{
		DateId:      20260820,
		Description: "Inköp kontorsmaterial",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	payload, _ := proto.Marshal(validTx)

	req1 := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transaction", bytes.NewReader(payload))
	req1 = req1.WithContext(users.WithUser(req1.Context(), adminUser))
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, req1)

	if rr1.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created, got %d. Body: %s", rr1.Code, rr1.Body.String())
	}

	var createdTx1 transactions.TransactionRowProto
	if err := proto.Unmarshal(rr1.Body.Bytes(), &createdTx1); err != nil {
		t.Fatalf("Failed to decode response proto: %v", err)
	}
	if createdTx1.TransactionId != 20260001 {
		t.Errorf("Expected TransactionId 20260001, got %d", createdTx1.TransactionId)
	}
	if createdTx1.Description != "Inköp kontorsmaterial" {
		t.Errorf("Expected description 'Inköp kontorsmaterial', got '%s'", createdTx1.Description)
	}
	if string(createdTx1.CreatedBy) != adminUser.ID {
		t.Errorf("Expected CreatedBy %s, got %s", adminUser.ID, string(createdTx1.CreatedBy))
	}

	// 2. Sequential ID generation for same year (20260002) and different year (20250001)
	validTx2 := &transactions.TransactionRowProto{
		DateId:      20260821,
		Description: "Kundfaktura",
		Columns: map[int32]int64{
			1510: 120000,
			3001: -120000,
		},
	}
	payload2, _ := proto.Marshal(validTx2)
	req2 := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transaction", bytes.NewReader(payload2))
	req2 = req2.WithContext(users.WithUser(req2.Context(), adminUser))
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created for second tx, got %d", rr2.Code)
	}
	var createdTx2 transactions.TransactionRowProto
	_ = proto.Unmarshal(rr2.Body.Bytes(), &createdTx2)
	if createdTx2.TransactionId != 20260002 {
		t.Errorf("Expected TransactionId 20260002, got %d", createdTx2.TransactionId)
	}

	// Different year (2025)
	validTx3 := &transactions.TransactionRowProto{
		DateId:      20251231,
		Description: "Bokslut 2025",
		Columns: map[int32]int64{
			1930: -1000,
			6990: 1000,
		},
	}
	payload3, _ := proto.Marshal(validTx3)
	req3 := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transaction", bytes.NewReader(payload3))
	req3 = req3.WithContext(users.WithUser(req3.Context(), adminUser))
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, req3)

	if rr3.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created for 2025 tx, got %d", rr3.Code)
	}
	var createdTx3 transactions.TransactionRowProto
	_ = proto.Unmarshal(rr3.Body.Bytes(), &createdTx3)
	if createdTx3.TransactionId != 20250001 {
		t.Errorf("Expected TransactionId 20250001, got %d", createdTx3.TransactionId)
	}

	// 3. Validation error: Unbalanced transaction
	unbalancedTx := &transactions.TransactionRowProto{
		DateId:      20260822,
		Description: "Obalanserad",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -40000,
		},
	}
	unbalPayload, _ := proto.Marshal(unbalancedTx)
	reqUnbal := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transaction", bytes.NewReader(unbalPayload))
	reqUnbal = reqUnbal.WithContext(users.WithUser(reqUnbal.Context(), adminUser))
	rrUnbal := httptest.NewRecorder()
	mux.ServeHTTP(rrUnbal, reqUnbal)

	if rrUnbal.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 UnprocessableEntity for unbalanced, got %d", rrUnbal.Code)
	}
	var apiErr common.ApiError
	_ = proto.Unmarshal(rrUnbal.Body.Bytes(), &apiErr)
	if apiErr.ErrorKey != "ERROR_NOT_BALANCED" {
		t.Errorf("Expected ERROR_NOT_BALANCED, got %s", apiErr.ErrorKey)
	}

	// 4. Validation error: Missing description
	noDescTx := &transactions.TransactionRowProto{
		DateId:      20260822,
		Description: "   ",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -50000,
		},
	}
	noDescPayload, _ := proto.Marshal(noDescTx)
	reqNoDesc := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transaction", bytes.NewReader(noDescPayload))
	reqNoDesc = reqNoDesc.WithContext(users.WithUser(reqNoDesc.Context(), adminUser))
	rrNoDesc := httptest.NewRecorder()
	mux.ServeHTTP(rrNoDesc, reqNoDesc)

	if rrNoDesc.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for missing description, got %d", rrNoDesc.Code)
	}

	// 5. Validation error: Invalid date
	invalidDateTx := &transactions.TransactionRowProto{
		DateId:      20269999,
		Description: "Fel datum",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -50000,
		},
	}
	invDatePayload, _ := proto.Marshal(invalidDateTx)
	reqInvDate := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transaction", bytes.NewReader(invDatePayload))
	reqInvDate = reqInvDate.WithContext(users.WithUser(reqInvDate.Context(), adminUser))
	rrInvDate := httptest.NewRecorder()
	mux.ServeHTTP(rrInvDate, reqInvDate)

	if rrInvDate.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for invalid date, got %d", rrInvDate.Code)
	}

	// 6. Forbidden for Reader role
	reqForbidden := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transaction", bytes.NewReader(payload))
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), readerUser))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrForbidden.Code)
	}

	// 7. Unauthorized for nil user
	reqUnauth := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transaction", bytes.NewReader(payload))
	rrUnauth := httptest.NewRecorder()
	mux.ServeHTTP(rrUnauth, reqUnauth)

	if rrUnauth.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 Unauthorized for nil user, got %d", rrUnauth.Code)
	}
}

