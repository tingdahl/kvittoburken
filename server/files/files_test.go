package files

import (
	"context"
	"errors"
	"fmt"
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

func (m *mockFilesStorage) ReadRawObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.data[object]
	if !ok {
		return nil, "", errors.New("storage: object doesn't exist")
	}
	return d, m.revisions[object], nil
}

func (m *mockFilesStorage) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	d, rev, err := m.ReadRawObject(ctx, bucket, object)
	if err != nil {
		return nil, "", err
	}
	if storage.IsBrotliKey(object) {
		decompressed, err := storage.DecompressBrotli(d)
		if err != nil {
			return nil, "", err
		}
		return decompressed, rev, nil
	}
	return d, rev, nil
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

func (m *mockFilesStorage) WriteRawObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[object] = data
	m.revisions[object] = "rev-raw"
	return "rev-raw", nil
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

	// Add unassigned file (allocates file_id 1)
	file1 := &FileMetadataProto{
		Name:      "Receipt_Lunch.jpg",
		SizeBytes: 2048,
		Thumbnail: []byte("fake-thumb-1"),
	}
	added1, err := client.AddFile(ctx, file1, userId)
	if err != nil {
		t.Fatalf("AddFile failed: %v", err)
	}
	if added1.FileId != 1 {
		t.Errorf("Expected file_id 1, got %d", added1.FileId)
	}

	// Add file linked to transaction 1001 (allocates file_id 2)
	file2 := &FileMetadataProto{
		Name:      "Invoice_Hardware.pdf",
		SizeBytes: 1048576,
		Reference: &FileReferenceProto{
			Type: ReferenceType_TRANSACTION,
			Id:   1001,
		},
	}
	added2, err := client.AddFile(ctx, file2, userId)
	if err != nil {
		t.Fatalf("AddFile file2 failed: %v", err)
	}
	if added2.FileId != 2 {
		t.Errorf("Expected file_id 2, got %d", added2.FileId)
	}

	// Verify GetFiles
	fileList := client.GetFiles()
	if len(fileList) != 2 {
		t.Fatalf("Expected 2 files, got %d", len(fileList))
	}

	// Verify GetFilesByReference
	txFiles := client.GetFilesByReference(ReferenceType_TRANSACTION, 1001)
	if len(txFiles) != 1 || txFiles[0].FileId != 2 {
		t.Fatalf("Expected 1 file for tx 1001, got %v", txFiles)
	}

	unassigned := client.GetFilesByReference(ReferenceType_UNASSIGNED, 0)
	if len(unassigned) != 1 || unassigned[0].FileId != 1 {
		t.Fatalf("Expected 1 unassigned file, got %v", unassigned)
	}

	// Link file1 (id 1) to transaction 1002
	if err := client.SetReference(ctx, 1, &FileReferenceProto{
		Type: ReferenceType_TRANSACTION,
		Id:   1002,
	}, userId); err != nil {
		t.Fatalf("SetReference failed: %v", err)
	}

	updatedFile1 := client.GetFile(1)
	if updatedFile1 == nil || updatedFile1.Reference.Id != 1002 {
		t.Fatalf("Expected reference ID 1002, got %v", updatedFile1)
	}

	// Remove file2 (id 2)
	removed, err := client.RemoveFile(ctx, 2)
	if err != nil {
		t.Fatalf("RemoveFile failed: %v", err)
	}
	if removed.FileId != 2 {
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
		Name:      "Valid.jpg",
		SizeBytes: 100,
	}
	addedValid, _ := client.AddFile(ctx, validFile, userId)
	_, _ = mockStore.WriteObject(ctx, "test-bucket", fmt.Sprintf("companies/comp-maint-test/files/%d", addedValid.FileId), []byte("raw-bytes"))
	mockStore.timestamps[fmt.Sprintf("companies/comp-maint-test/files/%d", addedValid.FileId)] = time.Now().Add(-72 * time.Hour)

	// 2. Recent orphan raw storage object (< 48 hours old, e.g. 1 hour old in-flight upload)
	_, _ = mockStore.WriteObject(ctx, "test-bucket", "companies/comp-maint-test/files/9998", []byte("recent-bytes"))
	mockStore.timestamps["companies/comp-maint-test/files/9998"] = time.Now().Add(-1 * time.Hour)

	// 3. Old orphan raw storage object (> 48 hours old, e.g. 72 hours old)
	_, _ = mockStore.WriteObject(ctx, "test-bucket", "companies/comp-maint-test/files/9999", []byte("old-bytes"))
	mockStore.timestamps["companies/comp-maint-test/files/9999"] = time.Now().Add(-72 * time.Hour)

	// Run maintenance with default 48h minAge
	deleted, err := client.RunMaintenance(ctx, 0)
	if err != nil {
		t.Fatalf("RunMaintenance failed: %v", err)
	}

	if deleted != 1 {
		t.Fatalf("Expected only 1 old orphan file deleted, got %d", deleted)
	}

	// Verify valid file still exists in mock storage
	if _, _, err := mockStore.ReadObject(ctx, "test-bucket", fmt.Sprintf("companies/comp-maint-test/files/%d", addedValid.FileId)); err != nil {
		t.Errorf("Valid file was deleted unexpectedly")
	}

	// Verify recent orphan was PROTECTED and still exists
	if _, _, err := mockStore.ReadObject(ctx, "test-bucket", "companies/comp-maint-test/files/9998"); err != nil {
		t.Errorf("Recent orphan (<48h) was deleted unexpectedly")
	}

	// Verify old orphan was deleted from storage
	if _, _, err := mockStore.ReadObject(ctx, "test-bucket", "companies/comp-maint-test/files/9999"); err == nil {
		t.Errorf("Old orphan raw file (>48h) still exists in storage")
	}
}

func TestFilesClient_OnAccountingTransactionHooks(t *testing.T) {
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	companyId := "comp-hooks-test"

	client, err := CreateFilesClient(ctx, companyId)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}

	userId := []byte("user-test")

	// 1. Add file referencing transaction 20260001
	file1, _ := client.AddFile(ctx, &FileMetadataProto{
		Name:      "Receipt1.jpg",
		Reference: &FileReferenceProto{Type: ReferenceType_TRANSACTION, Id: 20260001},
	}, userId)

	// 2. Add unassigned file
	file2, _ := client.AddFile(ctx, &FileMetadataProto{
		Name:      "Unassigned.jpg",
		Reference: &FileReferenceProto{Type: ReferenceType_UNASSIGNED, Id: 0},
	}, userId)

	// Test Update: 20260001 -> 20260002
	err = client.OnAccountingTransactionUpdated(ctx, 20260001, 20260002, userId)
	if err != nil {
		t.Fatalf("OnAccountingTransactionUpdated failed: %v", err)
	}

	f1 := client.GetFile(file1.FileId)
	if f1.Reference.Type != ReferenceType_TRANSACTION || f1.Reference.Id != 20260002 {
		t.Errorf("Expected file1 reference to update to 20260002, got %+v", f1.Reference)
	}

	f2 := client.GetFile(file2.FileId)
	if f2.Reference.Type != ReferenceType_UNASSIGNED || f2.Reference.Id != 0 {
		t.Errorf("Expected file2 reference to remain unassigned, got %+v", f2.Reference)
	}

	// Test Delete / Unassign (newTxId = 0)
	err = client.OnAccountingTransactionUpdated(ctx, 20260002, 0, userId)
	if err != nil {
		t.Fatalf("OnAccountingTransactionUpdated failed for delete: %v", err)
	}

	f1Deleted := client.GetFile(file1.FileId)
	if f1Deleted.Reference.Type != ReferenceType_UNASSIGNED || f1Deleted.Reference.Id != 0 {
		t.Errorf("Expected file1 to become unassigned on delete, got %+v", f1Deleted.Reference)
	}
}

func TestFilesClientForPrefix(t *testing.T) {
	storage.BucketName = "test-bucket"
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	prefix := "siteadmin/receipts"

	client, err := CreateFilesClientForPrefix(ctx, prefix)
	if err != nil {
		t.Fatalf("CreateFilesClientForPrefix failed: %v", err)
	}

	if client.Prefix() != prefix {
		t.Errorf("Expected Prefix() to be %s, got %s", prefix, client.Prefix())
	}
	if client.ObjectName != "siteadmin/receipts/files.v1.pb.br" {
		t.Errorf("Expected ObjectName to be siteadmin/receipts/files.v1.pb.br, got %s", client.ObjectName)
	}

	userId := []byte("admin-1")
	fileMeta, err := client.AddFile(ctx, &FileMetadataProto{
		Name:      "invoice-101.pdf",
		SizeBytes: 1024,
	}, userId)
	if err != nil {
		t.Fatalf("AddFile failed: %v", err)
	}

	if fileMeta.FileId != 1 {
		t.Errorf("Expected FileId 1, got %d", fileMeta.FileId)
	}

	pdfContent := []byte("%PDF-1.4 test receipt content")
	err = client.WriteFileContent(ctx, fileMeta.FileId, pdfContent)
	if err != nil {
		t.Fatalf("WriteFileContent failed: %v", err)
	}

	readBytes, err := client.ReadFileContent(ctx, fileMeta.FileId)
	if err != nil {
		t.Fatalf("ReadFileContent failed: %v", err)
	}

	if string(readBytes) != string(pdfContent) {
		t.Errorf("Read content mismatch: got %s, expected %s", string(readBytes), string(pdfContent))
	}
}

