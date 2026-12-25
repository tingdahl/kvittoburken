package files

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/tingdahl/goutils/storage"
	"google.golang.org/protobuf/proto"
)

type mockFilesStorage struct {
	*storage.MockStorageClient
	mu         sync.Mutex
	timestamps map[string]time.Time
}

func newMockFilesStorage() *mockFilesStorage {
	return &mockFilesStorage{
		MockStorageClient: storage.NewMockStorageClient(),
		timestamps:        make(map[string]time.Time),
	}
}

func (m *mockFilesStorage) ListObjects(ctx context.Context, prefix string) ([]storage.StorageObject, error) {
	objects, err := m.MockStorageClient.ListObjects(ctx, prefix)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range objects {
		if ts, ok := m.timestamps[objects[i].Key]; ok {
			objects[i].LastModified = ts
		}
	}
	return objects, nil
}


func TestFilesLifecycle(t *testing.T) {
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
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
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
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
	_, _ = mockStore.WriteObject(ctx, fmt.Sprintf("companies/comp-maint-test/files/%d", addedValid.FileId), []byte("raw-bytes"))
	mockStore.timestamps[fmt.Sprintf("companies/comp-maint-test/files/%d", addedValid.FileId)] = time.Now().Add(-72 * time.Hour)

	// 2. Recent orphan raw storage object (< 48 hours old, e.g. 1 hour old in-flight upload)
	_, _ = mockStore.WriteObject(ctx, "companies/comp-maint-test/files/9998", []byte("recent-bytes"))
	mockStore.timestamps["companies/comp-maint-test/files/9998"] = time.Now().Add(-1 * time.Hour)

	// 3. Old orphan raw storage object (> 48 hours old, e.g. 72 hours old)
	_, _ = mockStore.WriteObject(ctx, "companies/comp-maint-test/files/9999", []byte("old-bytes"))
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
	if _, _, err := mockStore.ReadObject(ctx, fmt.Sprintf("companies/comp-maint-test/files/%d", addedValid.FileId)); err != nil {
		t.Errorf("Valid file was deleted unexpectedly")
	}

	// Verify recent orphan was PROTECTED and still exists
	if _, _, err := mockStore.ReadObject(ctx, "companies/comp-maint-test/files/9998"); err != nil {
		t.Errorf("Recent orphan (<48h) was deleted unexpectedly")
	}

	// Verify old orphan was deleted from storage
	if _, _, err := mockStore.ReadObject(ctx, "companies/comp-maint-test/files/9999"); err == nil {
		t.Errorf("Old orphan raw file (>48h) still exists in storage")
	}

	// 4. Pending uploads: recent (<15m) preserved; stale (>15m) without and with bytes pruned
	recentPending, err := client.AddFile(ctx, &FileMetadataProto{
		Name:      "recent-pending.pdf",
		SizeBytes: 120,
		Status:    FileStatus_FILE_STATUS_PENDING,
	}, userId)
	if err != nil {
		t.Fatalf("AddFile recentPending failed: %v", err)
	}
	stalePendingNoBytes, err := client.AddFile(ctx, &FileMetadataProto{
		Name:      "stale-pending-nobytes.pdf",
		SizeBytes: 120,
		Status:    FileStatus_FILE_STATUS_PENDING,
	}, userId)
	if err != nil {
		t.Fatalf("AddFile stalePendingNoBytes failed: %v", err)
	}
	stalePendingWithBytes, err := client.AddFile(ctx, &FileMetadataProto{
		Name:      "stale-pending-withbytes.pdf",
		SizeBytes: 120,
		Status:    FileStatus_FILE_STATUS_PENDING,
	}, userId)
	if err != nil {
		t.Fatalf("AddFile stalePendingWithBytes failed: %v", err)
	}
	_, _ = mockStore.WriteObject(ctx, fmt.Sprintf("companies/comp-maint-test/files/%d", stalePendingWithBytes.FileId), []byte("unconfirmed-bytes"))

	staleCreatedMs := time.Now().Add(-30 * time.Minute).UnixMilli()
	if err := client.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*FilesCatalogProto)
		for _, item := range doc.Files {
			if item.FileId == stalePendingNoBytes.FileId || item.FileId == stalePendingWithBytes.FileId {
				item.CreatedAtUnixMs = staleCreatedMs
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("failed to age pending entries: %v", err)
	}

	deletedPending, err := client.RunMaintenance(ctx, 0)
	if err != nil {
		t.Fatalf("RunMaintenance (pending) failed: %v", err)
	}
	if deletedPending != 2 {
		t.Fatalf("expected 2 stale pending entries pruned, got %d", deletedPending)
	}
	if client.GetFile(recentPending.FileId) == nil {
		t.Errorf("recent pending upload (<15m) was pruned unexpectedly")
	}
	if client.GetFile(stalePendingNoBytes.FileId) != nil {
		t.Errorf("stale pending upload without bytes still present in catalog")
	}
	if client.GetFile(stalePendingWithBytes.FileId) != nil {
		t.Errorf("stale pending upload with bytes still present in catalog")
	}
	if _, _, err := mockStore.ReadObject(ctx, fmt.Sprintf("companies/comp-maint-test/files/%d", stalePendingWithBytes.FileId)); err == nil {
		t.Errorf("stale pending raw storage object still exists after maintenance")
	}
}

func TestFilesPendingAndConfirmFlow(t *testing.T) {
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	ctx := context.Background()
	client, err := CreateFilesClient(ctx, "comp-confirm-test")
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}

	userId := []byte("user-1")
	added, err := client.AddFile(ctx, &FileMetadataProto{
		Name:      "pending.pdf",
		SizeBytes: 512,
		Status:    FileStatus_FILE_STATUS_PENDING,
		Reference: &FileReferenceProto{Type: ReferenceType_UNASSIGNED, Id: 0},
	}, userId)
	if err != nil {
		t.Fatalf("AddFile failed: %v", err)
	}

	// Pending entries must stay hidden from listing APIs while GetFile finds them
	if len(client.GetFiles()) != 0 {
		t.Fatalf("expected 0 ready files while pending, got %d", len(client.GetFiles()))
	}
	if len(client.GetFilesByReference(ReferenceType_UNASSIGNED, 0)) != 0 {
		t.Fatalf("expected 0 unassigned ready files while pending")
	}
	if client.GetFile(added.FileId) == nil {
		t.Fatalf("expected GetFile(%d) to locate pending entry", added.FileId)
	}

	// Confirm before bytes exist returns ErrFileDataMissing
	if _, err := client.ConfirmFileUpload(ctx, added.FileId, userId); !errors.Is(err, ErrFileDataMissing) {
		t.Fatalf("ConfirmFileUpload without bytes = %v, want ErrFileDataMissing", err)
	}

	// Write raw bytes and confirm -> transitions to READY
	if err := client.WriteFileContent(ctx, added.FileId, []byte("%PDF-1.4\n")); err != nil {
		t.Fatalf("WriteFileContent failed: %v", err)
	}
	confirmed, err := client.ConfirmFileUpload(ctx, added.FileId, userId)
	if err != nil {
		t.Fatalf("ConfirmFileUpload failed: %v", err)
	}
	if confirmed.Status != FileStatus_FILE_STATUS_READY {
		t.Fatalf("confirmed Status = %v, want READY", confirmed.Status)
	}
	if len(client.GetFiles()) != 1 || len(client.GetFilesByReference(ReferenceType_UNASSIGNED, 0)) != 1 {
		t.Fatalf("expected confirmed file to be visible in GetFiles and GetFilesByReference")
	}

	// Repeat confirm is idempotent
	confirmedAgain, err := client.ConfirmFileUpload(ctx, added.FileId, userId)
	if err != nil || confirmedAgain.Status != FileStatus_FILE_STATUS_READY {
		t.Fatalf("idempotent ConfirmFileUpload failed: (%v, %v)", confirmedAgain, err)
	}

	// Unknown file ID returns ErrFileNotFound (if object exists or after check)
	_, _ = mockStore.WriteObject(ctx, "companies/comp-confirm-test/files/999", []byte("orphan"))
	if _, err := client.ConfirmFileUpload(ctx, 999, userId); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("ConfirmFileUpload unknown ID = %v, want ErrFileNotFound", err)
	}
}

type tooLargeReadStorage struct {
	*storage.MockStorageClient
	failKey string
}

func (s *tooLargeReadStorage) ReadRawObject(ctx context.Context, object string) ([]byte, string, error) {
	if object == s.failKey {
		return nil, "", errors.New("storage: object exceeds maximum permitted read size (100 MB)")
	}
	return s.MockStorageClient.ReadRawObject(ctx, object)
}

func TestFilesConfirmUpload_SizeEnforcement(t *testing.T) {
	baseStore := newMockFilesStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return baseStore, nil
	})

	ctx := context.Background()
	companyId := "comp-size-test"
	client, err := CreateFilesClient(ctx, companyId)
	if err != nil {
		t.Fatalf("CreateFilesClient failed: %v", err)
	}
	userId := []byte("user-1")

	t.Run("rejects upload larger than announced size and cleans up", func(t *testing.T) {
		added, err := client.AddFile(ctx, &FileMetadataProto{
			Name:      "receipt.jpg",
			SizeBytes: 100,
			Status:    FileStatus_FILE_STATUS_PENDING,
		}, userId)
		if err != nil {
			t.Fatalf("AddFile failed: %v", err)
		}
		if err := client.WriteFileContent(ctx, added.FileId, make([]byte, 150)); err != nil {
			t.Fatalf("WriteFileContent failed: %v", err)
		}

		if _, err := client.ConfirmFileUpload(ctx, added.FileId, userId); !errors.Is(err, ErrUploadSizeExceeded) {
			t.Fatalf("expected ErrUploadSizeExceeded, got %v", err)
		}
		if client.GetFile(added.FileId) != nil {
			t.Fatalf("expected pending catalog entry removed")
		}
		if _, _, err := baseStore.ReadRawObject(ctx, client.RawObjectName(added.FileId)); err == nil {
			t.Fatalf("expected oversized raw object deleted")
		}
	})

	t.Run("rejects upload exceeding per-type maximum even if announced higher", func(t *testing.T) {
		added, err := client.AddFile(ctx, &FileMetadataProto{
			Name:      "photo.png",
			SizeBytes: MaxImageUploadSizeBytes + 100,
			Status:    FileStatus_FILE_STATUS_PENDING,
		}, userId)
		if err != nil {
			t.Fatalf("AddFile failed: %v", err)
		}
		if err := client.WriteFileContent(ctx, added.FileId, make([]byte, MaxImageUploadSizeBytes+10)); err != nil {
			t.Fatalf("WriteFileContent failed: %v", err)
		}

		if _, err := client.ConfirmFileUpload(ctx, added.FileId, userId); !errors.Is(err, ErrUploadSizeExceeded) {
			t.Fatalf("expected ErrUploadSizeExceeded, got %v", err)
		}
		if client.GetFile(added.FileId) != nil {
			t.Fatalf("expected pending catalog entry removed")
		}
		if _, _, err := baseStore.ReadRawObject(ctx, client.RawObjectName(added.FileId)); err == nil {
			t.Fatalf("expected raw object deleted")
		}
	})

	t.Run("rejects empty zero-byte upload and deletes raw object", func(t *testing.T) {
		added, err := client.AddFile(ctx, &FileMetadataProto{
			Name:      "empty.pdf",
			SizeBytes: 50,
			Status:    FileStatus_FILE_STATUS_PENDING,
		}, userId)
		if err != nil {
			t.Fatalf("AddFile failed: %v", err)
		}
		if err := client.WriteFileContent(ctx, added.FileId, []byte{}); err != nil {
			t.Fatalf("WriteFileContent failed: %v", err)
		}

		if _, err := client.ConfirmFileUpload(ctx, added.FileId, userId); !errors.Is(err, ErrFileDataMissing) {
			t.Fatalf("expected ErrFileDataMissing, got %v", err)
		}
		if _, _, err := baseStore.ReadRawObject(ctx, client.RawObjectName(added.FileId)); err == nil {
			t.Fatalf("expected empty raw object deleted")
		}
	})

	t.Run("rejects when storage reports object too large on read", func(t *testing.T) {
		customStore := &tooLargeReadStorage{MockStorageClient: storage.NewMockStorageClient()}
		storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
			return customStore, nil
		})
		fc, err := CreateFilesClient(ctx, "comp-toolarge-test")
		if err != nil {
			t.Fatalf("CreateFilesClient failed: %v", err)
		}
		added, err := fc.AddFile(ctx, &FileMetadataProto{
			Name:      "huge.pdf",
			SizeBytes: 1024,
			Status:    FileStatus_FILE_STATUS_PENDING,
		}, userId)
		if err != nil {
			t.Fatalf("AddFile failed: %v", err)
		}
		rawObj := fc.RawObjectName(added.FileId)
		customStore.failKey = rawObj
		_, _ = customStore.WriteRawObject(ctx, rawObj, []byte("%PDF-1.4"))

		if _, err := fc.ConfirmFileUpload(ctx, added.FileId, userId); !errors.Is(err, ErrUploadSizeExceeded) {
			t.Fatalf("expected ErrUploadSizeExceeded, got %v", err)
		}
		if fc.GetFile(added.FileId) != nil {
			t.Fatalf("expected pending catalog entry removed")
		}
		if rev, _ := customStore.GetCurrentRevision(ctx, rawObj); rev != "" {
			t.Fatalf("expected raw object deleted")
		}
	})

	t.Run("accepts upload smaller than announced and records actual size", func(t *testing.T) {
		storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
			return baseStore, nil
		})
		added, err := client.AddFile(ctx, &FileMetadataProto{
			Name:      "smaller.pdf",
			SizeBytes: 1000,
			Status:    FileStatus_FILE_STATUS_PENDING,
		}, userId)
		if err != nil {
			t.Fatalf("AddFile failed: %v", err)
		}
		payload := []byte("%PDF-1.4\nactual content")
		if err := client.WriteFileContent(ctx, added.FileId, payload); err != nil {
			t.Fatalf("WriteFileContent failed: %v", err)
		}

		confirmed, err := client.ConfirmFileUpload(ctx, added.FileId, userId)
		if err != nil {
			t.Fatalf("ConfirmFileUpload failed: %v", err)
		}
		if confirmed.SizeBytes != int64(len(payload)) {
			t.Fatalf("SizeBytes = %d, want actual size %d", confirmed.SizeBytes, len(payload))
		}
	})
}

func TestFilesClient_OnAccountingTransactionHooks(t *testing.T) {
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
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
	mockStore := newMockFilesStorage()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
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
	if client.ObjectName != "siteadmin/receipts/files.v1.pb.zst" {
		t.Errorf("Expected ObjectName to be siteadmin/receipts/files.v1.pb.zst, got %s", client.ObjectName)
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

