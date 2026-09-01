package companies

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"bokforing/common"
	"bokforing/storage"
)

type mockStorageClient struct {
	mu           sync.Mutex
	data         map[string][]byte
	revisions    map[string]string
	writeCalls   int
	failRevision bool
	prefixes     []string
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
		return nil, "", errors.New("object not found")
	}
	return data, m.revisions[object], nil
}

func (m *mockStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	return m.ReadRawObject(ctx, bucket, object)
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writeCalls++
	if m.failRevision {
		m.failRevision = false
		return "", storage.RevisionWriteError
	}
	currentRev := m.revisions[object]
	if revision != currentRev {
		return "", storage.RevisionWriteError
	}
	m.data[object] = data
	newRev := "rev-" + revision + "-1"
	m.revisions[object] = newRev
	return newRev, nil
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
	return m.prefixes, nil
}

func (m *mockStorageClient) ListObjects(ctx context.Context, bucket string, prefix string) ([]storage.StorageObject, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var res []storage.StorageObject
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			res = append(res, storage.StorageObject{
				Key:          k,
				LastModified: time.Now(),
			})
		}
	}
	return res, nil
}

func TestCompanyLifecycle(t *testing.T) {
	mockStore := newMockStorageClient()
	SetStorageClientForTest(mockStore, "test-bucket")

	ctx := context.Background()

	// 1. CreateCompany
	companyName := "Test Inc."
	legalID := "123456-7890"
	vatID := "SE123456789001"
	cType := CompanyProtoRow_COMPANY_TYPE_INCORPORATED

	id, err := CreateCompany(ctx, companyName, legalID, cType)
	if err != nil {
		t.Fatalf("CreateCompany failed: %v", err)
	}

	// 2. GetCompany & UpdateFromStorage
	comp := GetCompany(id)
	err = comp.UpdateFromStorage()
	if err != nil {
		t.Fatalf("UpdateFromStorage failed: %v", err)
	}

	if comp.Data.Name != companyName || comp.Data.LegalId != legalID || comp.Data.CompanyType != cType {
		t.Errorf("Mismatched company data: %+v", &comp.Data)
	}

	// 3. UpdateCompany
	err = UpdateCompany(ctx, id, "Updated Name Inc.", legalID, vatID)
	if err != nil {
		t.Fatalf("UpdateCompany failed: %v", err)
	}

	// Reload & check
	err = comp.UpdateFromStorage()
	if err != nil {
		t.Fatalf("UpdateFromStorage reload failed: %v", err)
	}
	if comp.Data.Name != "Updated Name Inc." || comp.Data.VatId != vatID {
		t.Errorf("Update fields mismatched: %+v", &comp.Data)
	}

	// 4. ListCompanies
	mockStore.prefixes = []string{
		fmt.Sprintf("companies/%d/", id),
		"companies/invalid-uuid/",
	}

	companiesList, err := ListCompanies(ctx, false)
	if err != nil {
		t.Fatalf("ListCompanies failed: %v", err)
	}

	// 5. SoftDeleteCompany and ListCompanies
	err = SoftDeleteCompany(ctx, id)
	if err != nil {
		t.Fatalf("SoftDeleteCompany failed: %v", err)
	}

	err = comp.UpdateFromStorage()
	if err != nil {
		t.Fatalf("UpdateFromStorage reload failed: %v", err)
	}
	if comp.Data.DeleteOnDateid == 0 {
		t.Errorf("Expected DeleteOnDateid to be computed and set, got 0")
	}

	// Should not be in ListCompanies(false)
	companiesList, err = ListCompanies(ctx, false)
	if err != nil {
		t.Fatalf("ListCompanies(false) failed: %v", err)
	}
	if len(companiesList) != 0 {
		t.Errorf("Expected 0 companies with includeSoftDeleted=false, got %d", len(companiesList))
	}

	// Should be in ListCompanies(true)
	companiesList, err = ListCompanies(ctx, true)
	if err != nil {
		t.Fatalf("ListCompanies(true) failed: %v", err)
	}
	if len(companiesList) != 1 {
		t.Fatalf("Expected 1 company with includeSoftDeleted=true, got %d", len(companiesList))
	}

	// 6. UndeleteCompany
	err = UndeleteCompany(ctx, id)
	if err != nil {
		t.Fatalf("UndeleteCompany failed: %v", err)
	}

	err = comp.UpdateFromStorage()
	if err != nil {
		t.Fatalf("UpdateFromStorage reload failed: %v", err)
	}
	if comp.Data.DeleteOnDateid != 0 {
		t.Errorf("Expected DeleteOnDateid to be 0 after undelete, got %d", comp.Data.DeleteOnDateid)
	}

	companiesList, err = ListCompanies(ctx, false)
	if err != nil {
		t.Fatalf("ListCompanies(false) failed: %v", err)
	}
	if len(companiesList) != 1 {
		t.Errorf("Expected 1 company with includeSoftDeleted=false after undelete, got %d", len(companiesList))
	}
}

func TestGenerateRandomCompanyID_NeverSiteAdmin(t *testing.T) {
	for i := 0; i < 1000; i++ {
		id, err := GenerateRandomCompanyID()
		if err != nil {
			t.Fatalf("GenerateRandomCompanyID returned error: %v", err)
		}
		if id == common.SiteAdminCompanyID {
			t.Fatalf("generateRandomCompanyID generated reserved SiteAdminCompanyID (%d)", common.SiteAdminCompanyID)
		}
		if id <= 0 {
			t.Fatalf("generateRandomCompanyID generated non-positive ID: %d", id)
		}
	}
}


