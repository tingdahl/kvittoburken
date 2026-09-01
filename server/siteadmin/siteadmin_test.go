package siteadmin

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"bokforing/storage"
)

type mockStorage struct {
	mu         sync.Mutex
	data       map[string][]byte
	revisions  map[string]string
	timestamps map[string]time.Time
}

func newMockStorage() *mockStorage {
	return &mockStorage{
		data:       make(map[string][]byte),
		revisions:  make(map[string]string),
		timestamps: make(map[string]time.Time),
	}
}

func (m *mockStorage) ReadRawObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.data[object]
	if !ok {
		return nil, "", errors.New("storage: object doesn't exist")
	}
	return d, m.revisions[object], nil
}

func (m *mockStorage) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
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

func (m *mockStorage) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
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

func (m *mockStorage) GetCurrentRevision(ctx context.Context, bucket string, object string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revisions[object], nil
}

func (m *mockStorage) WriteObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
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

func (m *mockStorage) WriteRawObject(ctx context.Context, bucket string, object string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[object] = data
	m.revisions[object] = "rev-raw"
	return "rev-raw", nil
}

func (m *mockStorage) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "https://mock.link/" + object, nil
}

func (m *mockStorage) GetUploadLink(ctx context.Context, bucket string, object string, duration int, contentType string) (string, error) {
	return "https://mock.upload/" + object, nil
}

func (m *mockStorage) DeleteObject(ctx context.Context, bucket string, object string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, object)
	delete(m.revisions, object)
	return nil
}

func (m *mockStorage) ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error) {
	return nil, nil
}

func (m *mockStorage) ListObjects(ctx context.Context, bucket string, prefix string) ([]storage.StorageObject, error) {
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

func setupSiteAdminTestEnv() (*mockStorage, *SiteAdminClient) {
	storage.BucketName = "test-bucket"
	mockStore := newMockStorage()
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})

	SetStorageClientForTest(mockStore, "test-bucket")
	return mockStore, GetSiteAdminClient()
}

func TestSiteAdminLifecycle(t *testing.T) {
	_, client := setupSiteAdminTestEnv()
	ctx := context.Background()
	companyID := int64(1001)

	// 1. Initial get returns default empty settings
	s := client.GetCompanyAdminSettings(companyID)
	if s.CompanyId != companyID || s.PaidUntilDateid != 0 || len(s.Receipts) != 0 {
		t.Fatalf("Unexpected initial settings: %+v", s)
	}

	// 2. SetPaidUntil
	updatedSetting, err := client.SetPaidUntil(ctx, companyID, 20270101, "admin-test")
	if err != nil {
		t.Fatalf("SetPaidUntil failed: %v", err)
	}
	if updatedSetting.PaidUntilDateid != 20270101 {
		t.Errorf("Expected updatedSetting.PaidUntilDateid 20270101, got %d", updatedSetting.PaidUntilDateid)
	}

	s = client.GetCompanyAdminSettings(companyID)
	if s.PaidUntilDateid != 20270101 {
		t.Errorf("Expected PaidUntilDateid 20270101, got %d", s.PaidUntilDateid)
	}

	// 3. Add receipt with PDF blob
	pdfContent := []byte("%PDF-1.4 sample invoice")
	receipt := &PaymentReceiptProto{
		Id:                 "rec-12345",
		InvoiceId:          "INV-2026-001",
		DateId:             20260831,
		AmountCents:        19900,
		Currency:           "SEK",
		ExtendedUntilDateid: 20270630,
	}

	savedReceipt, err := client.AddReceipt(ctx, companyID, &AddReceiptRequestProto{
		Receipt:     receipt,
		PdfContent:  pdfContent,
		PdfFilename: "faktura-001.pdf",
	}, "admin-test")
	if err != nil {
		t.Fatalf("AddReceipt failed: %v", err)
	}

	if savedReceipt.ReceiptFileId <= 0 {
		t.Errorf("Expected valid ReceiptFileId, got %d", savedReceipt.ReceiptFileId)
	}

	// Settings should reflect new paid_until and receipt
	s = client.GetCompanyAdminSettings(companyID)
	if s.PaidUntilDateid != 20270630 {
		t.Errorf("Expected PaidUntilDateid to update to 20270630, got %d", s.PaidUntilDateid)
	}
	if len(s.Receipts) != 1 {
		t.Fatalf("Expected 1 receipt, got %d", len(s.Receipts))
	}
	if s.Receipts[0].InvoiceId != "INV-2026-001" || s.Receipts[0].ReceiptFileId != savedReceipt.ReceiptFileId {
		t.Errorf("Receipt data mismatch: %+v", s.Receipts[0])
	}

	// 4. Retrieve PDF bytes and download link
	readPdf, fileMeta, err := client.GetReceiptPDF(ctx, companyID, "rec-12345")
	if err != nil {
		t.Fatalf("GetReceiptPDF failed: %v", err)
	}

	if string(readPdf) != string(pdfContent) {
		t.Errorf("PDF content mismatch: got %s, expected %s", string(readPdf), string(pdfContent))
	}
	if fileMeta.Name != "faktura-001.pdf" {
		t.Errorf("Filename mismatch: got %s, expected faktura-001.pdf", fileMeta.Name)
	}

	downloadUrl, dlMeta, err := client.GetReceiptDownloadLink(ctx, companyID, "rec-12345", 60)
	if err != nil {
		t.Fatalf("GetReceiptDownloadLink failed: %v", err)
	}
	if downloadUrl == "" || dlMeta.Name != "faktura-001.pdf" {
		t.Errorf("Unexpected GetReceiptDownloadLink result: %s, %+v", downloadUrl, dlMeta)
	}

	// 5. GetAllCompanySettings
	_, _ = client.SetPaidUntil(ctx, int64(1002), 20261231, "admin-test")
	allSettings := client.GetAllCompanySettings()
	if len(allSettings) != 2 {
		t.Fatalf("Expected 2 company settings, got %d", len(allSettings))
	}
	if allSettings[1001].PaidUntilDateid != 20270630 || allSettings[1002].PaidUntilDateid != 20261231 {
		t.Errorf("Mismatched allSettings: %+v", allSettings)
	}

	// 6. Global Settings (Grace Days)
	if client.GetCompanyDeletionGraceDays() != 30 {
		t.Errorf("Expected default grace days 30, got %d", client.GetCompanyDeletionGraceDays())
	}
	updatedSettings, err := client.SetCompanyDeletionGraceDays(ctx, 60, "admin-test")
	if err != nil {
		t.Fatalf("SetCompanyDeletionGraceDays failed: %v", err)
	}
	if updatedSettings.CompanyDeletionGraceDays != 60 {
		t.Errorf("Expected updated grace days 60, got %d", updatedSettings.CompanyDeletionGraceDays)
	}
	if client.GetCompanyDeletionGraceDays() != 60 {
		t.Errorf("Expected updated grace days 60, got %d", client.GetCompanyDeletionGraceDays())
	}
}
