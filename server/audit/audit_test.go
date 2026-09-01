package audit

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"bokforing/storage"
	"bokforing/telemetry"
)

type mockStorageClient struct {
	mu        sync.Mutex
	data      map[string][]byte
	revisions map[string]string
}

func newMockStorageClient() *mockStorageClient {
	return &mockStorageClient{
		data:      make(map[string][]byte),
		revisions: make(map[string]string),
	}
}

func (m *mockStorageClient) ReadRawObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, exists := m.data[object]
	if !exists {
		return nil, "", errors.New("storage: object doesn't exist")
	}
	return data, m.revisions[object], nil
}

func (m *mockStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	return m.ReadRawObject(ctx, bucket, object)
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[object] = data
	m.revisions[object] = "rev-1"
	return "rev-1", nil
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

func (m *mockStorageClient) WriteRawObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[object] = data
	m.revisions[object] = "rev-raw"
	return "rev-raw", nil
}

func (m *mockStorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "https://mock-s3-link.com/" + bucket + "/" + object, nil
}

func (m *mockStorageClient) GetUploadLink(ctx context.Context, bucket string, object string, duration int, contentType string) (string, error) {
	return "https://mock-s3-upload.com/" + bucket + "/" + object, nil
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
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []storage.StorageObject
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			list = append(list, storage.StorageObject{Key: k, LastModified: time.Now()})
		}
	}
	return list, nil
}

func setupTestStorage(mockStore *mockStorageClient) {
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})
	storage.BucketName = "test-bucket"
}

func TestAuditLogSingleAndGet(t *testing.T) {
	mockStore := newMockStorageClient()
	setupTestStorage(mockStore)

	ctx := context.Background()
	ctx = telemetry.WithClientIP(ctx, "192.168.1.50")
	ctx = telemetry.WithUserAgent(ctx, "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)")
	ctx = telemetry.WithUserMetadata(ctx, "user-123", "alice@example.com", "Alice Lindgren", "https://accounts.google.com", "sub-99887766")

	companyID := "1001"
	err := Log(ctx, companyID, AuditEntry{
		Module:       ModuleAccounting,
		Action:       "TRANSACTION_UPDATE",
		HumanSummary: "Updated transaction #20260001: cancelled with reversal #20260002, created #20260003",
		TechnicalDetails: map[string]string{
			"old_tx_id":      "20260001",
			"reversal_tx_id": "20260002",
			"new_tx_id":      "20260003",
		},
	})
	if err != nil {
		t.Fatalf("Log failed: %v", err)
	}

	entries, err := GetAuditLogs(ctx, companyID, 100)
	if err != nil {
		t.Fatalf("GetAuditLogs failed: %v", err)
	}

	if len(entries) != 1 {
		t.Fatalf("Expected 1 audit entry, got %d", len(entries))
	}

	entry := entries[0]
	if entry.UserID != "user-123" || entry.UserEmail != "alice@example.com" || entry.UserName != "Alice Lindgren" || entry.OIDCSub != "sub-99887766" {
		t.Errorf("Unexpected user details: %+v", entry)
	}
	if entry.OIDCIssuer != "https://accounts.google.com" {
		t.Errorf("Expected OIDCIssuer https://accounts.google.com, got %s", entry.OIDCIssuer)
	}
	if entry.IPAddress != "192.168.1.50" {
		t.Errorf("Expected IP 192.168.1.50, got %s", entry.IPAddress)
	}
	if entry.Module != ModuleAccounting {
		t.Errorf("Expected module ACCOUNTING, got %s", entry.Module)
	}
	if entry.TechnicalDetails["old_tx_id"] != "20260001" {
		t.Errorf("Expected technical_details old_tx_id=20260001, got %v", entry.TechnicalDetails)
	}
	if !strings.Contains(entry.TimestampFormatted, "CET") && !strings.Contains(entry.TimestampFormatted, "CEST") {
		t.Errorf("Expected CET/CEST in formatted timestamp, got %s", entry.TimestampFormatted)
	}
}

func TestAuditLogConcurrency(t *testing.T) {
	mockStore := newMockStorageClient()
	setupTestStorage(mockStore)

	companyID := "2002"
	const numWriters = 20
	const writesPerRoutine = 5

	var wg sync.WaitGroup
	wg.Add(numWriters)

	for i := 0; i < numWriters; i++ {
		go func(writerID int) {
			defer wg.Done()
			for j := 0; j < writesPerRoutine; j++ {
				ctx := context.Background()
				ctx = telemetry.WithClientIP(ctx, fmt.Sprintf("10.0.0.%d", writerID))
				ctx = telemetry.WithUserMetadata(ctx, fmt.Sprintf("user-%d", writerID), fmt.Sprintf("user%d@example.com", writerID), "", "", "")

				err := Log(ctx, companyID, AuditEntry{
					Module:       ModuleBanking,
					Action:       "TRANSACTION_RECONCILE",
					HumanSummary: fmt.Sprintf("Writer %d write %d reconciled transaction", writerID, j),
				})
				if err != nil {
					t.Errorf("Concurrent Log error: %v", err)
				}
			}
		}(i)
	}

	wg.Wait()

	entries, err := GetAuditLogs(context.Background(), companyID, 200)
	if err != nil {
		t.Fatalf("GetAuditLogs failed: %v", err)
	}

	expectedTotal := numWriters * writesPerRoutine
	if len(entries) != expectedTotal {
		t.Fatalf("Expected %d audit entries, got %d", expectedTotal, len(entries))
	}
}
