package docstore

import (
	"context"
	"sync"
	"testing"

	"bokforing/common"
	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

type mockStorageClient struct {
	mu        sync.Mutex
	data      map[string][]byte
	revisions map[string]string
}

func newMockStorage() *mockStorageClient {
	return &mockStorageClient{
		data:      make(map[string][]byte),
		revisions: make(map[string]string),
	}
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
	m.revisions[object] = "rev-1"
	return "rev-1", nil
}

func (m *mockStorageClient) WriteRawObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[object] = data
	m.revisions[object] = "rev-raw"
	return "rev-raw", nil
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current := m.revisions[object]
	if current != revision {
		return "", storage.RevisionWriteError
	}
	m.data[object] = data
	m.revisions[object] = current + "-next"
	return m.revisions[object], nil
}

func (m *mockStorageClient) ReadRawObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, exists := m.data[object]
	if !exists {
		return nil, "", storage.RevisionWriteError
	}
	return data, m.revisions[object], nil
}

func (m *mockStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	return m.ReadRawObject(ctx, bucket, object)
}

func (m *mockStorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "", nil
}

func (m *mockStorageClient) GetUploadLink(ctx context.Context, bucket string, object string, duration int, contentType string) (string, error) {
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
	return nil, nil
}

func (m *mockStorageClient) ListObjects(ctx context.Context, bucket string, prefix string) ([]storage.StorageObject, error) {
	return nil, nil
}

type testClient struct {
	data                 common.ApiError
	schemaMinor          int32
	lastModifiedByCommit string
}

func (tc *testClient) ReadFromProto(data []byte) error {
	if data == nil {
		proto.Reset(&tc.data)
		return nil
	}
	return proto.Unmarshal(data, &tc.data)
}

func (tc *testClient) GetSchemaMinorVersion() int32 {
	return tc.schemaMinor
}

func (tc *testClient) StampVersion(msg proto.Message, schemaMinor int32, commit string) {
	tc.schemaMinor = schemaMinor
	tc.lastModifiedByCommit = commit
}

func TestDocstore_VersionGuard_AllowsSameOrOlderMinor(t *testing.T) {
	store := newMockStorage()
	initialData, _ := proto.Marshal(&common.ApiError{Error: "test"})
	store.data["doc.v1.pb"] = initialData
	store.revisions["doc.v1.pb"] = "rev-0"

	tc := &testClient{
		schemaMinor: 0,
	}

	doc := &Document{
		Client:               tc,
		Storage:              store,
		BucketName:           "test-bucket",
		ObjectName:           "doc.v1.pb",
		SupportedSchemaMinor: 1,
		ProtoMsg:             &tc.data,
	}

	err := doc.Update(context.Background(), func(msg proto.Message) error {
		return nil
	})
	if err != nil {
		t.Fatalf("Expected update to succeed when data minor (0) <= supported minor (1), got: %v", err)
	}

	if tc.schemaMinor != 1 {
		t.Errorf("Expected SchemaMinorVersion stamped to 1, got %d", tc.schemaMinor)
	}
	if tc.lastModifiedByCommit != common.GetGitCommit() {
		t.Errorf("Expected commit stamped to %q, got %q", common.GetGitCommit(), tc.lastModifiedByCommit)
	}
}

func TestDocstore_VersionGuard_BlocksNewerMinor(t *testing.T) {
	store := newMockStorage()
	initialData, _ := proto.Marshal(&common.ApiError{Error: "test"})
	store.data["doc.v1.pb"] = initialData
	store.revisions["doc.v1.pb"] = "rev-0"

	// Existing data was written with minor version 2
	tc := &testClient{
		schemaMinor: 2,
	}

	// This runtime only supports minor version 1
	doc := &Document{
		Client:               tc,
		Storage:              store,
		BucketName:           "test-bucket",
		ObjectName:           "doc.v1.pb",
		SupportedSchemaMinor: 1,
		ProtoMsg:             &tc.data,
	}

	err := doc.Update(context.Background(), func(msg proto.Message) error {
		return nil
	})
	if err != ErrNewerSchemaVersionWriteForbidden {
		t.Fatalf("Expected ErrNewerSchemaVersionWriteForbidden when data minor (2) > supported minor (1), got: %v", err)
	}
}
