package companies

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"bokforing/common"

	"github.com/tingdahl/goutils/storage"
)

type mockStorageClient struct {
	*storage.MockStorageClient
	mu           sync.Mutex
	writeCalls   int
	failRevision bool
	prefixes     []string
}

func newMockStorageClient() *mockStorageClient {
	return &mockStorageClient{
		MockStorageClient: storage.NewMockStorageClient(),
	}
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	m.writeCalls++
	if m.failRevision {
		m.failRevision = false
		m.mu.Unlock()
		return "", storage.RevisionWriteError
	}
	m.mu.Unlock()
	return m.MockStorageClient.WriteObjectIfRevisionMatch(ctx, object, data, revision)
}

func (m *mockStorageClient) ListPrefixes(ctx context.Context, prefix string, delimiter string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.prefixes) > 0 {
		return m.prefixes, nil
	}
	return m.MockStorageClient.ListPrefixes(ctx, prefix, delimiter)
}

func TestCompanyLifecycle(t *testing.T) {
	mockStore := newMockStorageClient()
	SetStorageClientForTest(mockStore)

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
	typeChanged, err := UpdateCompany(ctx, id, "Updated Name Inc.", legalID, vatID, CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	if err != nil {
		t.Fatalf("UpdateCompany failed: %v", err)
	}
	if !typeChanged {
		t.Errorf("Expected typeChanged=true when switching company type from INCORPORATED to PRIVATE")
	}

	// Reload & check
	err = comp.UpdateFromStorage()
	if err != nil {
		t.Fatalf("UpdateFromStorage reload failed: %v", err)
	}
	if comp.Data.Name != "Updated Name Inc." || comp.Data.VatId != vatID || comp.Data.CompanyType != CompanyProtoRow_COMPANY_TYPE_PRIVATE {
		t.Errorf("Update fields mismatched: %+v", &comp.Data)
	}

	// Updating again with the same company type should report typeChanged=false
	typeChanged, err = UpdateCompany(ctx, id, "Updated Name Inc.", legalID, vatID, CompanyProtoRow_COMPANY_TYPE_PRIVATE)
	if err != nil {
		t.Fatalf("Second UpdateCompany failed: %v", err)
	}
	if typeChanged {
		t.Errorf("Expected typeChanged=false when company type did not change")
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


