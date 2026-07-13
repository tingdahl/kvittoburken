package users

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"bokforing/docstore"
	"bokforing/storage"

	"github.com/aws/smithy-go"
	"google.golang.org/protobuf/proto"
)

type mockStorageClient struct {
	mu           sync.Mutex
	data         []byte
	revision     string
	writeCalls   int
	failRevision bool
}

func (m *mockStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data, m.revision, nil
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writeCalls++
	if m.failRevision {
		m.failRevision = false // fail only once
		return "", storage.RevisionWriteError
	}
	if revision != m.revision {
		return "", storage.RevisionWriteError
	}
	m.data = data
	m.revision = "new-rev-" + revision
	return m.revision, nil
}

func (m *mockStorageClient) GetCurrentRevision(ctx context.Context, bucket string, object string) (string, error) {
	return "", nil
}

func (m *mockStorageClient) WriteObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	return "", nil
}

func (m *mockStorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "", nil
}

func (m *mockStorageClient) DeleteObject(ctx context.Context, bucket string, object string) error {
	return nil
}

func (m *mockStorageClient) ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error) {
	return nil, nil
}

func TestAddUser_Success(t *testing.T) {
	mockStore := &mockStorageClient{
		revision: "rev-1",
		data:     []byte{}, // Empty protobuf initially
	}

	u := &Users{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.pb"
	u.Handler = u
	u.ProtoMsg = &u.users

	// Add first user
	err := u.AddUser("test@example.com", "user-1")
	if err != nil {
		t.Fatalf("Failed to add user: %v", err)
	}

	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()

	if len(u.users.Users) != 1 {
		t.Fatalf("Expected 1 user, got %d", len(u.users.Users))
	}
	if u.users.Users[0].Email != "test@example.com" || u.users.Users[0].Id != "user-1" {
		t.Errorf("Unexpected user values: %+v", u.users.Users[0])
	}
}

func TestAddUser_RevisionMismatchRetry(t *testing.T) {
	mockStore := &mockStorageClient{
		revision:     "rev-1",
		data:         []byte{},
		failRevision: true, // Trigger one revision mismatch error
	}

	u := &Users{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.pb"
	u.Handler = u
	u.ProtoMsg = &u.users

	err := u.AddUser("test2@example.com", "user-2")
	if err != nil {
		t.Fatalf("Failed to add user: %v", err)
	}

	if mockStore.writeCalls != 2 {
		t.Errorf("Expected 2 write attempts, got %d", mockStore.writeCalls)
	}

	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()

	if len(u.users.Users) != 1 {
		t.Fatalf("Expected 1 user, got %d", len(u.users.Users))
	}
	if u.users.Users[0].Email != "test2@example.com" {
		t.Errorf("Expected test2@example.com, got %s", u.users.Users[0].Email)
	}
}

func TestUpdateMethods(t *testing.T) {
	mockStore := &mockStorageClient{
		revision: "rev-1",
		data:     []byte{}, // Empty protobuf initially
	}

	u := &Users{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.pb"
	u.Handler = u
	u.ProtoMsg = &u.users

	// 1. Add a user
	err := u.AddUser("test@example.com", "user-1")
	if err != nil {
		t.Fatalf("Failed to add user: %v", err)
	}

	// 2. Update user email
	err = u.UpdateUserEmail("user-1", "new-email@example.com")
	if err != nil {
		t.Fatalf("Failed to update email: %v", err)
	}

	u.Rwlock.RLock()
	if len(u.users.Users) != 1 || u.users.Users[0].Email != "new-email@example.com" {
		t.Errorf("Email was not updated successfully: %+v", u.users.Users[0])
	}
	u.Rwlock.RUnlock()

	// 3. Update user ID
	err = u.UpdateUserID("new-email@example.com", "user-new-id")
	if err != nil {
		t.Fatalf("Failed to update ID: %v", err)
	}

	u.Rwlock.RLock()
	if len(u.users.Users) != 1 || u.users.Users[0].Id != "user-new-id" {
		t.Errorf("ID was not updated successfully: %+v", u.users.Users[0])
	}
	u.Rwlock.RUnlock()

	// 4. Set company role
	err = u.SetCompanyRole("user-new-id", "company-123", RoleContributor)
	if err != nil {
		t.Fatalf("Failed to set company role: %v", err)
	}

	u.Rwlock.RLock()
	role, ok := u.users.Users[0].CompanyRoles["company-123"]
	if !ok || role != UserProtoRow_Role(RoleContributor) {
		t.Errorf("Company role was not set successfully: %+v", u.users.Users[0])
	}
	u.Rwlock.RUnlock()
}

func TestRolePermissions(t *testing.T) {
	tests := []struct {
		role      Role
		mayRead   bool
		mayWrite  bool
		mayDelete bool
		mayAdd    bool
		mayExp    bool
	}{
		{RoleAdmin, true, true, true, true, true},
		{RoleContributor, true, true, false, false, true},
		{RoleReader, true, false, false, false, false},
		{RoleEmployee, false, false, false, false, true},
	}
	for _, tc := range tests {
		if tc.role.MayRead() != tc.mayRead {
			t.Errorf("Role %v MayRead = %v; want %v", tc.role, tc.role.MayRead(), tc.mayRead)
		}
		if tc.role.MayWrite() != tc.mayWrite {
			t.Errorf("Role %v MayWrite = %v; want %v", tc.role, tc.role.MayWrite(), tc.mayWrite)
		}
		if tc.role.MayDelete() != tc.mayDelete {
			t.Errorf("Role %v MayDelete = %v; want %v", tc.role, tc.role.MayDelete(), tc.mayDelete)
		}
		if tc.role.MayAddUsers() != tc.mayAdd {
			t.Errorf("Role %v MayAddUsers = %v; want %v", tc.role, tc.role.MayAddUsers(), tc.mayAdd)
		}
		if tc.role.MayExpense() != tc.mayExp {
			t.Errorf("Role %v MayExpense = %v; want %v", tc.role, tc.role.MayExpense(), tc.mayExp)
		}
	}
}

func TestGetUsersRetrieval(t *testing.T) {
	mockStore := &mockStorageClient{
		revision: "rev-1",
		data:     []byte{},
	}
	u := &Users{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.pb"
	u.Handler = u
	u.ProtoMsg = &u.users

	// Add users
	_ = u.AddUser("user1@example.com", "id-1")
	_ = u.AddUser("user2@example.com", "id-2")
	_ = u.SetCompanyRole("id-1", "company-1", RoleAdmin)

	user := u.GetUserByID("id-1")
	if user == nil || user.Email != "user1@example.com" {
		t.Fatalf("Failed to retrieve user by ID: %v", user)
	}
	if len(user.CompanyRights) != 1 || user.CompanyRights[0].CompanyID != "company-1" || user.CompanyRights[0].Role != RoleAdmin {
		t.Errorf("Unexpected user rights: %v", user.CompanyRights)
	}

	user = u.GetUserByEmail("user2@example.com")
	if user == nil || user.ID != "id-2" {
		t.Fatalf("Failed to retrieve user by Email: %v", user)
	}

	// Not found cases
	if u.GetUserByID("nonexistent") != nil {
		t.Error("Expected nil for nonexistent ID")
	}
	if u.GetUserByEmail("nonexistent@example.com") != nil {
		t.Error("Expected nil for nonexistent email")
	}
}

func TestGetUser(t *testing.T) {
	u := &User{ID: "123", Email: "test@example.com"}
	ctx := context.WithValue(context.Background(), userContextKey, u)
	resolved := GetUser(ctx)
	if resolved != u {
		t.Errorf("Expected context user %v, got %v", u, resolved)
	}
}

func TestHandleUsersMe(t *testing.T) {
	mockStore := &mockStorageClient{
		revision: "rev-1",
		data:     []byte{},
	}
	
	// Reset the global users variable
	users = Users{
		Document: docstore.Document{
			Storage:    mockStore,
			BucketName: "test-bucket",
			ObjectName: "users.pb",
		},
	}
	users.Handler = &users
	users.ProtoMsg = &users.users
	
	// Add user to database
	_ = users.AddUser("me@example.com", "my-id")

	// Call Handler
	mux := http.NewServeMux()
	HandleRoutes(mux, func(next http.Handler) http.Handler { return next })

	// Request with ctx user
	req := httptest.NewRequest("GET", "/api/users/me", nil)
	ctx := WithUser(req.Context(), &User{ID: "my-id", Email: "me@example.com"})
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d. Body: %s", rr.Code, rr.Body.String())
	}

	var row UserProtoRow
	if err := proto.Unmarshal(rr.Body.Bytes(), &row); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if row.Email != "me@example.com" || row.Id != "my-id" {
		t.Errorf("Unexpected user row: %+v", row)
	}

	// Request when unauthorized (no user context)
	req2 := httptest.NewRequest("GET", "/api/users/me", nil)
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusUnauthorized {
		t.Errorf("Expected status 401, got %d", rr2.Code)
	}

	// Request when user not found in DB
	req3 := httptest.NewRequest("GET", "/api/users/me", nil)
	ctx3 := WithUser(req3.Context(), &User{ID: "other-id", Email: "other@example.com"})
	req3 = req3.WithContext(ctx3)
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", rr3.Code)
	}
}

type mockAPIError struct {
	code    string
	message string
}

func (m *mockAPIError) Error() string {
	return m.message
}

func (m *mockAPIError) ErrorCode() string {
	return m.code
}

func (m *mockAPIError) ErrorFault() smithy.ErrorFault {
	return smithy.FaultClient
}

func (m *mockAPIError) ErrorMessage() string {
	return m.message
}

type mockNotFoundStorageClient struct {
	mockStorageClient
	err error
}

func (m *mockNotFoundStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data != nil {
		return m.data, m.revision, nil
	}
	return nil, "", m.err
}

func TestAddUser_GCSObjectNotExist(t *testing.T) {
	mockStore := &mockNotFoundStorageClient{
		err: errors.New("storage: object doesn't exist"),
	}

	u := &Users{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.pb"
	u.Handler = u
	u.ProtoMsg = &u.users

	// Verify writing works on non-existent object
	err := u.AddUser("newgcs@example.com", "user-gcs")
	if err != nil {
		t.Fatalf("Failed to add user on GCS ObjectNotExist: %v", err)
	}

	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()

	if len(u.users.Users) != 1 {
		t.Fatalf("Expected 1 user, got %d", len(u.users.Users))
	}
	if u.users.Users[0].Email != "newgcs@example.com" {
		t.Errorf("Expected user email to be newgcs@example.com, got %s", u.users.Users[0].Email)
	}
}

func TestAddUser_S3NoSuchKey(t *testing.T) {
	mockStore := &mockNotFoundStorageClient{
		err: &mockAPIError{code: "NoSuchKey", message: "The specified key does not exist."},
	}

	u := &Users{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.pb"
	u.Handler = u
	u.ProtoMsg = &u.users

	// Verify writing works on non-existent S3 object
	err := u.AddUser("news3@example.com", "user-s3")
	if err != nil {
		t.Fatalf("Failed to add user on S3 NoSuchKey: %v", err)
	}

	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()

	if len(u.users.Users) != 1 {
		t.Fatalf("Expected 1 user, got %d", len(u.users.Users))
	}
	if u.users.Users[0].Email != "news3@example.com" {
		t.Errorf("Expected user email to be news3@example.com, got %s", u.users.Users[0].Email)
	}
}
