package companies

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"bokforing/storage"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

type mockStorageClient struct {
	mu           sync.Mutex
	data         map[string][]byte
	revisions    map[string]string
	writeCalls   int
	failRevision bool
	prefixes     []string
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
		return nil, "", errors.New("object not found")
	}
	return data, m.revisions[object], nil
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writeCalls++
	if m.failRevision {
		m.failRevision = false
		return "", storage.RevisionWriteError
	}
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
	return "", nil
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

func TestCompanyLifecycle(t *testing.T) {
	mockStore := newMockStorageClient()
	storageClient = mockStore
	bucketName = "test-bucket"

	ctx := context.Background()

	// 1. CreateCompany
	companyName := "Test Inc."
	legalID := "123456-7890"
	vatID := "SE123456789001"
	cType := CompanyProtoRow_COMPANY_TYPE_INCORPORATED

	id, err := CreateCompany(ctx, companyName, legalID, cType)
	if err != nil {
		t.Fatalf("CreateCompany failed: %v", err)
	}

	// 2. GetCompany & UpdateFromStorage
	comp := GetCompany(id)
	err = comp.UpdateFromStorage()
	if err != nil {
		t.Fatalf("UpdateFromStorage failed: %v", err)
	}

	if comp.Data.Name != companyName || comp.Data.LegalId != legalID || comp.Data.CompanyType != cType {
		t.Errorf("Mismatched company data: %+v", comp.Data)
	}

	// 3. UpdateCompany
	err = UpdateCompany(ctx, id, "Updated Name Inc.", legalID, vatID)
	if err != nil {
		t.Fatalf("UpdateCompany failed: %v", err)
	}

	// Reload & check
	err = comp.UpdateFromStorage()
	if err != nil {
		t.Fatalf("UpdateFromStorage reload failed: %v", err)
	}
	if comp.Data.Name != "Updated Name Inc." || comp.Data.VatId != vatID {
		t.Errorf("Update fields mismatched: %+v", comp.Data)
	}

	// 4. ListCompanies
	mockStore.prefixes = []string{
		"companies/" + id + "/",
		"companies/invalid-uuid/",
	}

	companiesList, err := ListCompanies(ctx)
	if err != nil {
		t.Fatalf("ListCompanies failed: %v", err)
	}

	if len(companiesList) != 1 {
		t.Fatalf("Expected exactly 1 company in list, got %d", len(companiesList))
	}
	if companiesList[0].Id != id || companiesList[0].Name != "Updated Name Inc." {
		t.Errorf("Unexpected company list item: %+v", companiesList[0])
	}
}

func setupAPIEnv(mockStore *mockStorageClient) {
	storageClient = mockStore
	bucketName = "test-bucket"

	// Pre-initialize empty users.pb database in mock storage
	mockStore.data["users.pb"] = []byte{}
	mockStore.revisions["users.pb"] = ""

	// Mock the global users storage client and state using SetStorageConstructor
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})
	users.Init()
}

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

	reqPayload := &CompanyProtoRow{
		Name:        "API Company",
		LegalId:     "555555-5555",
		CompanyType: CompanyProtoRow_COMPANY_TYPE_PRIVATE,
	}
	marshaled, _ := proto.Marshal(reqPayload)

	mux := http.NewServeMux()
	HandleRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	req := httptest.NewRequest("POST", "/api/companies", bytes.NewReader(marshaled))
	ctx := users.WithContextUser(req.Context(), ctxUser)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("Expected status 201 Created, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var resp map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	createdID := resp["id"]
	if createdID == "" {
		t.Fatal("Expected created ID in response, got empty")
	}

	// Confirm user was set as Admin
	updatedUser := users.GetUsers().GetUserByID(ctxUser.ID)
	if len(updatedUser.CompanyRights) != 1 || updatedUser.CompanyRights[0].CompanyID != createdID || updatedUser.CompanyRights[0].Role != users.RoleAdmin {
		t.Errorf("Unexpected user roles: %+v", updatedUser.CompanyRights)
	}
}

func TestHandleListCompanies(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)


	// Create a company
	compID, _ := CreateCompany(context.Background(), "Company A", "111", CompanyProtoRow_COMPANY_TYPE_PRIVATE)

	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleContributor},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(ctxUser.ID, compID, users.RoleContributor)

	mockStore.prefixes = []string{"companies/" + compID + "/"}

	mux := http.NewServeMux()
	HandleRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	req := httptest.NewRequest("GET", "/api/companies", nil)
	ctx := users.WithContextUser(req.Context(), ctxUser)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	respBody, _ := io.ReadAll(rr.Body)
	var resp CompaniesProto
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


	compID, _ := CreateCompany(context.Background(), "Company B", "222", CompanyProtoRow_COMPANY_TYPE_PRIVATE)

	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(ctxUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	// Test Get Company (Success)
	req := httptest.NewRequest("GET", "/api/companies/"+compID, nil)
	ctx := users.WithContextUser(req.Context(), ctxUser)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var comp CompanyProtoRow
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

	req = httptest.NewRequest("GET", "/api/companies/"+compID, nil)
	ctx = users.WithContextUser(req.Context(), forbiddenUser)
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


	compID, _ := CreateCompany(context.Background(), "Company C", "333", CompanyProtoRow_COMPANY_TYPE_PRIVATE)

	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleContributor},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(ctxUser.ID, compID, users.RoleContributor)

	updatePayload := &CompanyProtoRow{
		Name:    "Updated C Inc",
		LegalId: "333-updated",
		VatId:   "SE333",
	}
	marshaled, _ := proto.Marshal(updatePayload)

	mux := http.NewServeMux()
	HandleRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	req := httptest.NewRequest("PUT", "/api/companies/"+compID, bytes.NewReader(marshaled))
	ctx := users.WithContextUser(req.Context(), ctxUser)
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var comp CompanyProtoRow
	if err := proto.Unmarshal(rr.Body.Bytes(), &comp); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if comp.Name != "Updated C Inc" || comp.LegalId != "333-updated" {
		t.Errorf("Mismatched updated payload: %+v", comp)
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
	HandleRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	// 1. Empty name validation
	reqPayload1 := &CompanyProtoRow{Name: ""}
	marshaled1, _ := proto.Marshal(reqPayload1)
	req1 := httptest.NewRequest("POST", "/api/companies", bytes.NewReader(marshaled1))
	req1 = req1.WithContext(users.WithContextUser(req1.Context(), ctxUser))
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, req1)
	if rr1.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected status 422 for empty name, got %d", rr1.Code)
	}

	// 2. Name too long validation
	longName := "abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz" // 52 characters
	reqPayload2 := &CompanyProtoRow{Name: longName}
	marshaled2, _ := proto.Marshal(reqPayload2)
	req2 := httptest.NewRequest("POST", "/api/companies", bytes.NewReader(marshaled2))
	req2 = req2.WithContext(users.WithContextUser(req2.Context(), ctxUser))
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected status 422 for long name, got %d", rr2.Code)
	}

	// 3. Name invalid whitespace
	reqPayload3 := &CompanyProtoRow{Name: "Name\nWith\nNewlines"}
	marshaled3, _ := proto.Marshal(reqPayload3)
	req3 := httptest.NewRequest("POST", "/api/companies", bytes.NewReader(marshaled3))
	req3 = req3.WithContext(users.WithContextUser(req3.Context(), ctxUser))
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected status 422 for invalid whitespace, got %d", rr3.Code)
	}

	// 4. Invalid company type validation
	reqPayload4 := &CompanyProtoRow{
		Name:        "Valid Name",
		CompanyType: CompanyProtoRow_CompanyType(99),
	}
	marshaled4, _ := proto.Marshal(reqPayload4)
	req4 := httptest.NewRequest("POST", "/api/companies", bytes.NewReader(marshaled4))
	req4 = req4.WithContext(users.WithContextUser(req4.Context(), ctxUser))
	rr4 := httptest.NewRecorder()
	mux.ServeHTTP(rr4, req4)
	if rr4.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected status 422 for invalid company type, got %d", rr4.Code)
	}
}

func TestHandleUpdateCompanyForbidden(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID, _ := CreateCompany(context.Background(), "Company C", "333", CompanyProtoRow_COMPANY_TYPE_PRIVATE)

	// User has reader rights but not write rights
	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(ctxUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleRoutes(mux, func(next http.Handler) http.Handler { return next }, nil)

	updatePayload := &CompanyProtoRow{
		Name:    "Updated C Inc",
		LegalId: "333-updated",
	}
	marshaled, _ := proto.Marshal(updatePayload)

	req := httptest.NewRequest("PUT", "/api/companies/"+compID, bytes.NewReader(marshaled))
	req = req.WithContext(users.WithContextUser(req.Context(), ctxUser))

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden, got %d", rr.Code)
	}
}
