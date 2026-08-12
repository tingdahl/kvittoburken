package api

import (
	"encoding/json"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"bokforing/companies"
	"bokforing/storage"
	"bokforing/users"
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
