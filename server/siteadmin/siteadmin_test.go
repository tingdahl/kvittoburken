package siteadmin

import (
	"context"
	"testing"

	"github.com/tingdahl/goutils/storage"
)

func setupSiteAdminTestEnv() (*storage.MockStorageClient, *SiteAdminClient) {
	mockStore := storage.NewMockStorageClient()
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})

	Init()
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
