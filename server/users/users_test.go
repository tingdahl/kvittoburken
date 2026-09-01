package users

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"bokforing/common"
	"bokforing/companies"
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

func (m *mockStorageClient) ReadRawObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data, m.revision, nil
}

func (m *mockStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	return m.ReadRawObject(ctx, bucket, object)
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

func (m *mockStorageClient) WriteRawObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	return "", nil
}

func (m *mockStorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "", nil
}

func (m *mockStorageClient) GetUploadLink(ctx context.Context, bucket string, object string, duration int, contentType string) (string, error) {
	return "", nil
}

func (m *mockStorageClient) DeleteObject(ctx context.Context, bucket string, object string) error {
	return nil
}

func (m *mockStorageClient) ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error) {
	return nil, nil
}

func (m *mockStorageClient) ListObjects(ctx context.Context, bucket string, prefix string) ([]storage.StorageObject, error) {
	return nil, nil
}

func init() {
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return &mockStorageClient{}, nil
	})
}

func TestAddUser_Success(t *testing.T) {
	mockStore := &mockStorageClient{
		revision: "rev-1",
		data:     []byte{}, // Empty protobuf initially
	}

	u := &UsersClient{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.v1.pb"
	u.Client = u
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

	u := &UsersClient{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.v1.pb"
	u.Client = u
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

	u := &UsersClient{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.v1.pb"
	u.Client = u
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
	err = u.SetCompanyRole(context.Background(), "user-new-id", 123, RoleContributor)
	if err != nil {
		t.Fatalf("Failed to set company role: %v", err)
	}

	u.Rwlock.RLock()
	role, ok := u.users.Users[0].CompanyRoles[123]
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
		if tc.role.MayAddExpenses() != tc.mayExp {
			t.Errorf("Role %v MayAddExpenses = %v; want %v", tc.role, tc.role.MayAddExpenses(), tc.mayExp)
		}
	}
}

func TestGetUsersRetrieval(t *testing.T) {
	mockStore := &mockStorageClient{
		revision: "rev-1",
		data:     []byte{},
	}
	u := &UsersClient{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.v1.pb"
	u.Client = u
	u.ProtoMsg = &u.users

	// Add users
	_ = u.AddUser("user1@example.com", "id-1")
	_ = u.AddUser("user2@example.com", "id-2")
	_ = u.SetCompanyRole(context.Background(), "id-1", 1001, RoleAdmin)

	user := u.GetUserByID("id-1")
	if user == nil || user.Email != "user1@example.com" {
		t.Fatalf("Failed to retrieve user by ID: %v", user)
	}
	if len(user.CompanyRights) != 1 || user.CompanyRights[0].CompanyID != 1001 || user.CompanyRights[0].Role != RoleAdmin {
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

func (m *mockNotFoundStorageClient) ReadRawObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data != nil {
		return m.data, m.revision, nil
	}
	return nil, "", m.err
}

func (m *mockNotFoundStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	return m.ReadRawObject(ctx, bucket, object)
}

func TestAddUser_GCSObjectNotExist(t *testing.T) {
	mockStore := &mockNotFoundStorageClient{
		err: errors.New("storage: object doesn't exist"),
	}

	u := &UsersClient{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.v1.pb"
	u.Client = u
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

	u := &UsersClient{}
	u.Storage = mockStore
	u.BucketName = "test-bucket"
	u.ObjectName = "users.v1.pb"
	u.Client = u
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

type mockMultiStorageClient struct {
	mu        sync.Mutex
	objects   map[string][]byte
	revisions map[string]string
	prefixes  []string
}

func (m *mockMultiStorageClient) ReadRawObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, exists := m.objects[object]
	if !exists {
		return nil, "", errors.New("storage: object doesn't exist")
	}
	return data, m.revisions[object], nil
}

func (m *mockMultiStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	return m.ReadRawObject(ctx, bucket, object)
}

func (m *mockMultiStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	currentRev := m.revisions[object]
	if revision != currentRev {
		return "", storage.RevisionWriteError
	}
	m.objects[object] = data
	m.revisions[object] = "rev-" + revision + "-new"
	return m.revisions[object], nil
}

func (m *mockMultiStorageClient) GetCurrentRevision(ctx context.Context, bucket string, object string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revisions[object], nil
}

func (m *mockMultiStorageClient) WriteObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[object] = data
	m.revisions[object] = "rev-written"
	return m.revisions[object], nil
}

func (m *mockMultiStorageClient) WriteRawObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[object] = data
	m.revisions[object] = "rev-raw"
	return m.revisions[object], nil
}

func (m *mockMultiStorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "", nil
}

func (m *mockMultiStorageClient) GetUploadLink(ctx context.Context, bucket string, object string, duration int, contentType string) (string, error) {
	return "", nil
}

func (m *mockMultiStorageClient) DeleteObject(ctx context.Context, bucket string, object string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, object)
	delete(m.revisions, object)
	return nil
}

func (m *mockMultiStorageClient) ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.prefixes, nil
}

func (m *mockMultiStorageClient) ListObjects(ctx context.Context, bucket string, prefix string) ([]storage.StorageObject, error) {
	return nil, nil
}

func TestUsers_RunMaintenance(t *testing.T) {
	var validCompID int64 = 100001
	var staleCompID int64 = 999999

	validCompStr := fmt.Sprintf("%d", validCompID)

	multiStore := &mockMultiStorageClient{
		objects:   make(map[string][]byte),
		revisions: make(map[string]string),
		prefixes:  []string{common.CompanyPathPrefix(validCompStr) + "/"},
	}

	// Setup valid company row
	validCompData, _ := proto.Marshal(&companies.CompanyProtoRow{
		Id:              validCompID,
		Name:            "Active Co",
		CreatedAtUnixMs: 1000,
	})
	multiStore.objects[common.CompanyPathPrefix(validCompStr)+"/company.v1.pb"] = validCompData
	multiStore.revisions[common.CompanyPathPrefix(validCompStr)+"/company.v1.pb"] = "rev-valid"

	// Setup users.v1.pb with 1 user possessing roles in both valid and stale company
	initialUsers := &UsersProto{
		Users: []*UserProtoRow{
			{
				Id:    "user-maint-1",
				Email: "maint@example.com",
				CompanyRoles: map[int64]UserProtoRow_Role{
					validCompID: UserProtoRow_ROLE_ADMIN,
					staleCompID: UserProtoRow_ROLE_CONTRIBUTOR,
				},
			},
		},
	}
	rawUsers, _ := proto.Marshal(initialUsers)
	multiStore.objects["users.v1.pb"] = rawUsers
	multiStore.revisions["users.v1.pb"] = "rev-u1"

	// Configure globals
	companies.SetStorageClientForTest(multiStore, "test-bucket")
	users = UsersClient{}
	users.Storage = multiStore
	users.BucketName = "test-bucket"
	users.ObjectName = "users.v1.pb"
	users.Client = &users
	users.ProtoMsg = &users.users
	_ = users.UpdateFromStorage()

	// Run maintenance
	err := RunMaintenance(context.Background())
	if err != nil {
		t.Fatalf("RunMaintenance failed: %v", err)
	}

	u := GetUsersClient()
	u.Rwlock.RLock()
	defer u.Rwlock.RUnlock()

	if len(u.users.Users) != 1 {
		t.Fatalf("Expected 1 user, got %d", len(u.users.Users))
	}
	user := u.users.Users[0]
	if _, exists := user.CompanyRoles[staleCompID]; exists {
		t.Errorf("Expected stale company role to be deleted, but still found: %v", user.CompanyRoles)
	}
	if role, exists := user.CompanyRoles[validCompID]; !exists || role != UserProtoRow_ROLE_ADMIN {
		t.Errorf("Expected valid company role to be preserved, got: %v (exists: %v)", role, exists)
	}
}

func TestUserIdentities_MultiProviderLinking(t *testing.T) {
	client := &mockStorageClient{}
	u := &UsersClient{}
	u.Storage = client
	u.BucketName = "test-bucket"
	u.ObjectName = "users.v1.pb"
	u.Client = u
	u.ProtoMsg = &u.users

	// 1. Add a user with Google provider
	err := u.AddUserWithIdentity("alice@example.com", "google-sub-100", "google", "google-sub-100")
	if err != nil {
		t.Fatalf("AddUserWithIdentity failed: %v", err)
	}

	// 2. Lookup by Google identity
	foundUser := u.GetUserByIdentity("google", "google-sub-100")
	if foundUser == nil {
		t.Fatalf("Expected to find user by Google identity")
	}
	if foundUser.Email != "alice@example.com" {
		t.Errorf("Expected email alice@example.com, got %s", foundUser.Email)
	}

	// 3. User later logs in via Microsoft: Link Microsoft identity to existing user
	err = u.LinkUserIdentity(foundUser.ID, "microsoft", "ms-sub-200")
	if err != nil {
		t.Fatalf("LinkUserIdentity failed: %v", err)
	}

	// 4. Lookup by Microsoft identity
	foundMS := u.GetUserByIdentity("microsoft", "ms-sub-200")
	if foundMS == nil {
		t.Fatalf("Expected to find user by Microsoft identity")
	}
	if foundMS.ID != "google-sub-100" || foundMS.Email != "alice@example.com" {
		t.Errorf("Expected linked user, got ID=%s Email=%s", foundMS.ID, foundMS.Email)
	}

	// 5. Lookup by Google identity still works
	foundGoogle := u.GetUserByIdentity("google", "google-sub-100")
	if foundGoogle == nil || foundGoogle.Email != "alice@example.com" {
		t.Errorf("Expected Google identity lookup to still work")
	}
}
