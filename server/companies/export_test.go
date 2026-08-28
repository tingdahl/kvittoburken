package companies

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestExportCompanyZip(t *testing.T) {
	mockStore := newMockStorageClient()
	SetStorageClientForTest(mockStore, "test-bucket")

	ctx := context.Background()
	compID := int64(42)

	// Populate company files in mock storage
	compPrefix := fmt.Sprintf("companies/%d/", compID)
	_, _ = mockStore.WriteObject(ctx, "test-bucket", compPrefix+"company.v1.pb", []byte("company-proto-data"))
	_, _ = mockStore.WriteObject(ctx, "test-bucket", compPrefix+"accounting.v1.pb.br", []byte("accounting-compressed-data"))
	_, _ = mockStore.WriteObject(ctx, "test-bucket", compPrefix+"files/1", []byte("file-1-raw-pdf"))

	// Other company data that should NOT be exported
	_, _ = mockStore.WriteObject(ctx, "test-bucket", "companies/99/company.v1.pb", []byte("other-company-data"))

	var buf bytes.Buffer
	count, err := ExportCompanyZip(ctx, compID, &buf)
	if err != nil {
		t.Fatalf("ExportCompanyZip failed: %v", err)
	}

	if count != 3 {
		t.Fatalf("Expected 3 exported files, got %d", count)
	}

	zipReader, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("Failed to parse zip archive: %v", err)
	}

	if len(zipReader.File) != 3 {
		t.Fatalf("Expected 3 files in zip, got %d", len(zipReader.File))
	}

	for _, f := range zipReader.File {
		if !strings.HasPrefix(f.Name, compPrefix) {
			t.Errorf("Expected zip entry %s to start with %s", f.Name, compPrefix)
		}
		rc, err := f.Open()
		if err != nil {
			t.Errorf("Failed to open zip entry %s: %v", f.Name, err)
			continue
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Errorf("Failed to read zip entry %s: %v", f.Name, err)
		}
		if len(data) == 0 {
			t.Errorf("Expected non-empty content in %s", f.Name)
		}
	}
}
