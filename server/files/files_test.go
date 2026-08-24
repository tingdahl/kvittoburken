package files

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"bokforing/storage"
)

type mockFilesStorage struct {
	mu         sync.Mutex
	data       map[string][]byte
	revisions  map[string]string
	timestamps map[string]time.Time
}

func newMockFilesStorage() *mockFilesStorage {
	return &mockFilesStorage{
		data:       make(map[string][]byte),
		revisions:  make(map[string]string),
		timestamps: make(map[string]time.Time),
	}
}

func (m *mockFilesStorage) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.data[object]
	if !ok {
		return nil, "", errors.New("storage: object doesn't exist")
	}
	if storage.IsBrotliKey(object) {
		decompressed, err := storage.DecompressBrotli(d)
		if err != nil {
			return nil, "", err
		}
		return decompressed, m.revisions[object], nil
	}
	return d, m.revisions[object], nil
}

func (m *mockFilesStorage) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	curr := m.revisions[object]
	if revision != curr {
		return "", storage.RevisionWriteError
	}
	payload := data
	if storage.IsBrotliKey(object) {
		compressed, err := storage.CompressBrotli(data)
		if err != nil {
			return "", err
		}
		payload = compressed
	}
	m.data[object] = payload
	newRev := "rev-" + time.Now().Format(time.RFC3339Nano)
	m.revisions[object] = newRev
	return newRev, nil
}

func (m *mockFilesStorage) GetCurrentRevision(ctx context.Context, bucket string, object string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revisions[object], nil
}

func (m *mockFilesStorage) WriteObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	payload := data
	if storage.IsBrotliKey(object) {
		compressed, err := storage.CompressBrotli(data)
		if err != nil {
			return "", err
		}
		payload = compressed
	}
	m.data[object] = payload
	m.revisions[object] = "rev-simple"
	return "rev-simple", nil
}

func (m *mockFilesStorage) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "https://mock.link/" + object, nil
}

func (m *mockFilesStorage) GetUploadLink(ctx context.Context, bucket string, object string, duration int, contentType string) (string, error) {
	return "https://mock.upload/" + object, nil
}

func (m *mockFilesStorage) DeleteObject(ctx context.Context, bucket string, object string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, object)
	delete(m.revisions, object)
	return nil
}

func (m *mockFilesStorage) ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error) {
	return nil, nil
}

func (m *mockFilesStorage) ListObjects(ctx context.Context, bucket string, prefix string) ([]storage.StorageObject, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var objects []storage.StorageObject
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			objects = append(objects, storage.StorageObject{
				Key:          k,
				LastModified: m.timestamps[k],
			})
		}
	}
	return objects, nil
}

func TestFilesLifecycle(t *testing.T) {
	storage.BucketName = "test-bucket"
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	companyId := "comp-test-123"

	client, err := CreateFilesClient(ctx, companyId)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}

	userId := []byte("user-1")

	// Add unassigned file
	file1 := &FileMetadataProto{
		FileId:    "uuid-file-1",
		Name:      "Receipt_Lunch.jpg",
		SizeBytes: 2048,
		Thumbnail: []byte("fake-thumb-1"),
	}
	if err := client.AddFile(ctx, file1, userId); err != nil {
		t.Fatalf("AddFile failed: %v", err)
	}

	// Add file linked to transaction 1001
	file2 := &FileMetadataProto{
		FileId:    "uuid-file-2",
		Name:      "Invoice_Hardware.pdf",
		SizeBytes: 1048576,
		Reference: &FileReferenceProto{
			Type: ReferenceType_TRANSACTION,
			Id:   1001,
		},
	}
	if err := client.AddFile(ctx, file2, userId); err != nil {
		t.Fatalf("AddFile file2 failed: %v", err)
	}

	// Verify GetFiles
	files := client.GetFiles()
	if len(files) != 2 {
		t.Fatalf("Expected 2 files, got %d", len(files))
	}

	// Verify GetFilesByReference
	txFiles := client.GetFilesByReference(ReferenceType_TRANSACTION, 1001)
	if len(txFiles) != 1 || txFiles[0].FileId != "uuid-file-2" {
		t.Fatalf("Expected 1 file for tx 1001, got %v", txFiles)
	}

	unassigned := client.GetFilesByReference(ReferenceType_UNASSIGNED, 0)
	if len(unassigned) != 1 || unassigned[0].FileId != "uuid-file-1" {
		t.Fatalf("Expected 1 unassigned file, got %v", unassigned)
	}

	// Link file1 to transaction 1002
	if err := client.SetReference(ctx, "uuid-file-1", &FileReferenceProto{
		Type: ReferenceType_TRANSACTION,
		Id:   1002,
	}, userId); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}

	updatedFile1 := client.GetFile("uuid-file-1")
	if updatedFile1 == nil || updatedFile1.Reference.Id != 1002 {
		t.Fatalf("Expected reference ID 1002, got %v", updatedFile1)
	}

	// Remove file2
	removed, err := client.RemoveFile(ctx, "uuid-file-2")
	if err != nil {
		t.Fatalf("RemoveFile failed: %v", err)
	}
	if removed.FileId != "uuid-file-2" {
		t.Fatalf("Removed wrong file: %v", removed)
	}

	if len(client.GetFiles()) != 1 {
		t.Fatalf("Expected 1 file remaining, got %d", len(client.GetFiles()))
	}
}

func TestFilesMaintenance(t *testing.T) {
	storage.BucketName = "test-bucket"
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	companyId := "comp-maint-test"

	client, err := CreateFilesClient(ctx, companyId)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}

	userId := []byte("user-1")

	// 1. Valid registered file with storage object
	validFile := &FileMetadataProto{
		FileId:    "valid-file-id",
		Name:      "Valid.jpg",
		SizeBytes: 100,
	}
	_ = client.AddFile(ctx, validFile, userId)
	_, _ = mockStore.WriteObject(ctx, "test-bucket", "companies/comp-maint-test/files/valid-file-id", []byte("raw-bytes"))
	mockStore.timestamps["companies/comp-maint-test/files/valid-file-id"] = time.Now().Add(-72 * time.Hour)

	// 2. Recent orphan raw storage object (< 48 hours old, e.g. 1 hour old in-flight upload)
	_, _ = mockStore.WriteObject(ctx, "test-bucket", "companies/comp-maint-test/files/recent-orphan-id", []byte("recent-bytes"))
	mockStore.timestamps["companies/comp-maint-test/files/recent-orphan-id"] = time.Now().Add(-1 * time.Hour)

	// 3. Old orphan raw storage object (> 48 hours old, e.g. 72 hours old)
	_, _ = mockStore.WriteObject(ctx, "test-bucket", "companies/comp-maint-test/files/old-orphan-id", []byte("old-bytes"))
	mockStore.timestamps["companies/comp-maint-test/files/old-orphan-id"] = time.Now().Add(-72 * time.Hour)

	// Run maintenance with default 48h minAge
	deleted, err := client.RunMaintenance(ctx, 0)
	if err != nil {
		t.Fatalf("RunMaintenance failed: %v", err)
	}

	if deleted != 1 {
		t.Fatalf("Expected only 1 old orphan file deleted, got %d", deleted)
	}

	// Verify valid file still exists in mock storage
	if _, _, err := mockStore.ReadObject(ctx, "test-bucket", "companies/comp-maint-test/files/valid-file-id"); err != nil {
		t.Errorf("Valid file was deleted unexpectedly")
	}

	// Verify recent orphan was PROTECTED and still exists
	if _, _, err := mockStore.ReadObject(ctx, "test-bucket", "companies/comp-maint-test/files/recent-orphan-id"); err != nil {
		t.Errorf("Recent orphan (<48h) was deleted unexpectedly")
	}

	// Verify old orphan was deleted from storage
	if _, _, err := mockStore.ReadObject(ctx, "test-bucket", "companies/comp-maint-test/files/old-orphan-id"); err == nil {
		t.Errorf("Old orphan raw file (>48h) still exists in storage")
	}
}
