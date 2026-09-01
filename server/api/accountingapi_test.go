package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"bokforing/accounting"
	"bokforing/banking"
	"bokforing/common"
	"bokforing/companies"
	"bokforing/files"
	"bokforing/siteadmin"
	"bokforing/storage"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

type mockStorageClient struct {
	mu        sync.Mutex
	data      map[string][]byte
	revisions map[string]string
	prefixes  []string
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
	data, rev, err := m.ReadRawObject(ctx, bucket, object)
	if err != nil {
		return nil, "", err
	}
	if storage.IsBrotliKey(object) {
		decompressed, err := storage.DecompressBrotli(data)
		if err != nil {
			return nil, "", err
		}
		data = decompressed
	}
	return data, rev, nil
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	currentRev := m.revisions[object]
	if revision != currentRev {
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
	return "https://mock-s3-upload-link.com/" + bucket + "/" + object, nil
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
	var objects []storage.StorageObject
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			objects = append(objects, storage.StorageObject{
				Key: k,
			})
		}
	}
	return objects, nil
}

func setupAPIEnv(mockStore *mockStorageClient) {
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})
	storage.BucketName = "test-bucket"
	mockStore.data["users.v1.pb"] = []byte{}
	mockStore.revisions["users.v1.pb"] = ""
	companies.SetStorageClientForTest(mockStore, "test-bucket")
	users.Init()
	siteadmin.Init()
}

func TestHandleGetFiles(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100001
	compIDStr := fmt.Sprintf("%d", compID)
	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsersClient().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), ctxUser.ID, compID, users.RoleReader)

	// Populate mock accounting file in store
	accountingData := []byte("mock accounting protobuf data")
	mockStore.data[accounting.AccountingObjectName(compIDStr)] = accountingData
	mockStore.revisions[accounting.AccountingObjectName(compIDStr)] = "rev-acc"

	mux := http.NewServeMux()
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Test handleGetAccountingFile (Success)
	req1 := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/accounting", nil)
	req1 = req1.WithContext(users.WithUser(req1.Context(), ctxUser))
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, req1)

	if rr1.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr1.Code, rr1.Body.String())
	}
	var res1 map[string]string
	if err := json.Unmarshal(rr1.Body.Bytes(), &res1); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}
	expectedLoc1 := "https://mock-s3-link.com/test-bucket/" + accounting.AccountingObjectName(compIDStr)
	if res1["url"] != expectedLoc1 {
		t.Errorf("Expected URL %s, got %s", expectedLoc1, res1["url"])
	}

	// 2. Test handleGetAccountingFile (Forbidden)
	forbiddenUser := &users.User{
		ID:    "user-456",
		Email: "other@example.com",
	}
	_ = users.GetUsersClient().AddUser(forbiddenUser.Email, forbiddenUser.ID)

	req2 := httptest.NewRequest("GET", "/api/v1/companies/"+compIDStr+"/accounting", nil)
	req2 = req2.WithContext(users.WithUser(req2.Context(), forbiddenUser))
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden for unauthorized access, got %d", rr2.Code)
	}

	// 3. Test handleGetAccountingFile (Not Found / Forbidden for nonexistent company)
	req3 := httptest.NewRequest("GET", "/api/v1/companies/99999999/accounting", nil)
	req3 = req3.WithContext(users.WithUser(req3.Context(), ctxUser))
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, req3)

	if rr3.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden for missing company rights, got %d", rr3.Code)
	}
}

func TestHandleCreateTransaction(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100002
	compIDStr := fmt.Sprintf("%d", compID)
	adminUser := &users.User{
		ID:    "admin-user-1",
		Email: "admin@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readerUser := &users.User{
		ID:    "reader-user-2",
		Email: "reader@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsersClient().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Successful creation of single transaction via AccountingProto
	validTx := &accounting.TransactionRowProto{
		DateId:      20260820,
		Description: "Inköp kontorsmaterial",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	tableReq1 := &accounting.AccountingProto{
		Transactions: []*accounting.TransactionRowProto{validTx},
	}
	payload, _ := proto.Marshal(tableReq1)

	req1 := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(payload))
	req1 = req1.WithContext(users.WithUser(req1.Context(), adminUser))
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, req1)

	if rr1.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created, got %d. Body: %s", rr1.Code, rr1.Body.String())
	}

	var respTable1 accounting.AccountingProto
	if err := proto.Unmarshal(rr1.Body.Bytes(), &respTable1); err != nil {
		t.Fatalf("Failed to decode response proto: %v", err)
	}
	if len(respTable1.Transactions) != 1 {
		t.Fatalf("Expected 1 row in response, got %d", len(respTable1.Transactions))
	}
	createdTx1 := respTable1.Transactions[0]
	if createdTx1.TransactionId != 20260001 {
		t.Errorf("Expected TransactionId 20260001, got %d", createdTx1.TransactionId)
	}
	if createdTx1.Description != "Inköp kontorsmaterial" {
		t.Errorf("Expected description 'Inköp kontorsmaterial', got '%s'", createdTx1.Description)
	}
	if string(createdTx1.CreatedBy) != adminUser.ID {
		t.Errorf("Expected CreatedBy %s, got %s", adminUser.ID, string(createdTx1.CreatedBy))
	}

	// 2. Atomic creation of multiple transactions in a single batch (20260002, 20250001)
	validTx2 := &accounting.TransactionRowProto{
		DateId:      20260821,
		Description: "Kundfaktura",
		Columns: map[int32]int64{
			1510: 120000,
			3001: -120000,
		},
	}
	validTx3 := &accounting.TransactionRowProto{
		DateId:      20251231,
		Description: "Bokslut 2025",
		Columns: map[int32]int64{
			1930: -1000,
			6990: 1000,
		},
	}
	tableReq2 := &accounting.AccountingProto{
		Transactions: []*accounting.TransactionRowProto{validTx2, validTx3},
	}
	payload2, _ := proto.Marshal(tableReq2)
	req2 := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(payload2))
	req2 = req2.WithContext(users.WithUser(req2.Context(), adminUser))
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created for batch tx, got %d", rr2.Code)
	}
	var respTable2 accounting.AccountingProto
	_ = proto.Unmarshal(rr2.Body.Bytes(), &respTable2)
	if len(respTable2.Transactions) != 2 {
		t.Fatalf("Expected 2 rows in batch response, got %d", len(respTable2.Transactions))
	}
	if respTable2.Transactions[0].TransactionId != 20260002 {
		t.Errorf("Expected TransactionId 20260002, got %d", respTable2.Transactions[0].TransactionId)
	}
	if respTable2.Transactions[1].TransactionId != 20250001 {
		t.Errorf("Expected TransactionId 20250001, got %d", respTable2.Transactions[1].TransactionId)
	}

	// 3. Validation error: Unbalanced transaction in batch
	unbalancedTx := &accounting.TransactionRowProto{
		DateId:      20260822,
		Description: "Obalanserad",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -40000,
		},
	}
	unbalTable := &accounting.AccountingProto{Transactions: []*accounting.TransactionRowProto{unbalancedTx}}
	unbalPayload, _ := proto.Marshal(unbalTable)
	reqUnbal := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(unbalPayload))
	reqUnbal = reqUnbal.WithContext(users.WithUser(reqUnbal.Context(), adminUser))
	rrUnbal := httptest.NewRecorder()
	mux.ServeHTTP(rrUnbal, reqUnbal)

	if rrUnbal.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 UnprocessableEntity for unbalanced, got %d", rrUnbal.Code)
	}
	var apiErr common.ApiError
	_ = proto.Unmarshal(rrUnbal.Body.Bytes(), &apiErr)
	if apiErr.ErrorKey != "ERROR_NOT_BALANCED" {
		t.Errorf("Expected ERROR_NOT_BALANCED, got %s", apiErr.ErrorKey)
	}

	// 4. Validation error: Missing description
	noDescTx := &accounting.TransactionRowProto{
		DateId:      20260822,
		Description: "   ",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -50000,
		},
	}
	noDescTable := &accounting.AccountingProto{Transactions: []*accounting.TransactionRowProto{noDescTx}}
	noDescPayload, _ := proto.Marshal(noDescTable)
	reqNoDesc := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(noDescPayload))
	reqNoDesc = reqNoDesc.WithContext(users.WithUser(reqNoDesc.Context(), adminUser))
	rrNoDesc := httptest.NewRecorder()
	mux.ServeHTTP(rrNoDesc, reqNoDesc)

	if rrNoDesc.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for missing description, got %d", rrNoDesc.Code)
	}

	// 5. Validation error: Invalid date
	invalidDateTx := &accounting.TransactionRowProto{
		DateId:      20269999,
		Description: "Fel datum",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -50000,
		},
	}
	invalidDateTable := &accounting.AccountingProto{Transactions: []*accounting.TransactionRowProto{invalidDateTx}}
	invalidDatePayload, _ := proto.Marshal(invalidDateTable)
	reqInvalidDate := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(invalidDatePayload))
	reqInvalidDate = reqInvalidDate.WithContext(users.WithUser(reqInvalidDate.Context(), adminUser))
	rrInvalidDate := httptest.NewRecorder()
	mux.ServeHTTP(rrInvalidDate, reqInvalidDate)

	if rrInvalidDate.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for invalid date, got %d", rrInvalidDate.Code)
	}

	// 6. Validation error: Insufficient account splits (< 2)
	oneSplitTx := &accounting.TransactionRowProto{
		DateId:      20260822,
		Description: "Bara ett konto",
		Columns: map[int32]int64{
			1930: 0,
		},
	}
	oneSplitTable := &accounting.AccountingProto{Transactions: []*accounting.TransactionRowProto{oneSplitTx}}
	oneSplitPayload, _ := proto.Marshal(oneSplitTable)
	reqOneSplit := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(oneSplitPayload))
	reqOneSplit = reqOneSplit.WithContext(users.WithUser(reqOneSplit.Context(), adminUser))
	rrOneSplit := httptest.NewRecorder()
	mux.ServeHTTP(rrOneSplit, reqOneSplit)

	if rrOneSplit.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for single split, got %d", rrOneSplit.Code)
	}

	// 7. Forbidden for Reader role
	reqForbidden := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(payload))
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), readerUser))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrForbidden.Code)
	}
}

func TestHandleUpdateTransaction(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100003
	compIDStr := fmt.Sprintf("%d", compID)
	adminUser := &users.User{
		ID:    "admin-update-user",
		Email: "admin@update.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readerUser := &users.User{
		ID:    "reader-update-user",
		Email: "reader@update.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsersClient().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	// First, create a transaction to update
	validTx := &accounting.TransactionRowProto{
		DateId:      20260820,
		Title:       "Original Title",
		Description: "Inköp kontorsmaterial",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	tableReq := &accounting.AccountingProto{Transactions: []*accounting.TransactionRowProto{validTx}}
	createPayload, _ := proto.Marshal(tableReq)

	reqCreate := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(createPayload))
	reqCreate = reqCreate.WithContext(users.WithUser(reqCreate.Context(), adminUser))
	rrCreate := httptest.NewRecorder()
	mux.ServeHTTP(rrCreate, reqCreate)

	if rrCreate.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created, got %d", rrCreate.Code)
	}

	// Attach a file to 20260001
	filesClient, _ := files.CreateFilesClient(context.Background(), compIDStr)
	attachedFile, _ := filesClient.AddFile(context.Background(), &files.FileMetadataProto{
		Name:      "Receipt.jpg",
		Reference: &files.FileReferenceProto{Type: files.ReferenceType_TRANSACTION, Id: 20260001},
	}, []byte(adminUser.ID))

	// Add a bank account and bank transaction linked to 20260001
	bankingClient, _ := banking.CreateBankingClient(context.Background(), compIDStr)
	bankAcc, _ := bankingClient.AddAccount(context.Background(), &banking.BankAccountProto{
		BankName:                "Handelsbanken",
		AccountingAccountNumber: 1930,
	}, "SEK", adminUser.ID)
	_, _ = bankingClient.AddTransactions(context.Background(), bankAcc.AccountId, []*banking.BankTransactionProto{
		{
			TransactionId:  1,
			Amount:         -50000,
			TransactionIds: []int32{20260001},
		},
	}, adminUser.ID)

	// 1. Successful metadata update (Title / Description)
	metaUpdateDraft := &accounting.TransactionRowProto{
		DateId:      20260820,
		Title:       "Updated Title",
		Description: "Uppdaterad beskrivning",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	metaPayload, _ := proto.Marshal(metaUpdateDraft)
	reqUpdateMeta := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/transaction/20260001", bytes.NewReader(metaPayload))
	reqUpdateMeta = reqUpdateMeta.WithContext(users.WithUser(reqUpdateMeta.Context(), adminUser))
	rrUpdateMeta := httptest.NewRecorder()
	mux.ServeHTTP(rrUpdateMeta, reqUpdateMeta)

	if rrUpdateMeta.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for meta update, got %d. Body: %s", rrUpdateMeta.Code, rrUpdateMeta.Body.String())
	}
	var respMeta accounting.TransactionRowProto
	_ = proto.Unmarshal(rrUpdateMeta.Body.Bytes(), &respMeta)
	if respMeta.Title != "Updated Title" || respMeta.Description != "Uppdaterad beskrivning" {
		t.Errorf("Meta update fields mismatch: %+v", &respMeta)
	}
	if string(respMeta.ModifiedBy) != adminUser.ID {
		t.Errorf("Expected ModifiedBy %s, got %s", adminUser.ID, string(respMeta.ModifiedBy))
	}

	// Verify bank transaction is still linked to [20260001] after metadata update
	_ = bankingClient.UpdateFromStorage()
	bAccMeta := bankingClient.GetAccount(bankAcc.AccountId)
	if len(bAccMeta.Transactions[0].TransactionIds) != 1 || bAccMeta.Transactions[0].TransactionIds[0] != 20260001 {
		t.Errorf("Expected bank transaction to still point to [20260001], got %+v", bAccMeta.Transactions[0].TransactionIds)
	}

	// 2. Successful financial/date update with same amounts (creates cancel + new row 20260003)
	finUpdateDraft := &accounting.TransactionRowProto{
		DateId:      20260821,
		Title:       "Financial Updated Title",
		Description: "Nytt datum samma belopp",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	finPayload, _ := proto.Marshal(finUpdateDraft)
	reqUpdateFin := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/transaction/20260001", bytes.NewReader(finPayload))
	reqUpdateFin = reqUpdateFin.WithContext(users.WithUser(reqUpdateFin.Context(), adminUser))
	rrUpdateFin := httptest.NewRecorder()
	mux.ServeHTTP(rrUpdateFin, reqUpdateFin)

	if rrUpdateFin.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for financial update, got %d. Body: %s", rrUpdateFin.Code, rrUpdateFin.Body.String())
	}
	var respFin accounting.TransactionRowProto
	_ = proto.Unmarshal(rrUpdateFin.Body.Bytes(), &respFin)
	if respFin.TransactionId != 20260003 {
		t.Errorf("Expected new transaction ID 20260003, got %d", respFin.TransactionId)
	}
	if respFin.Columns[1930] != -50000 {
		t.Errorf("Expected updated column 1930=-50000, got %d", respFin.Columns[1930])
	}

	// Verify file is updated to 20260003
	_ = filesClient.UpdateFromStorage()
	fUpdated := filesClient.GetFile(attachedFile.FileId)
	if fUpdated.Reference.Type != files.ReferenceType_TRANSACTION || fUpdated.Reference.Id != 20260003 {
		t.Errorf("Expected file to point to new transaction 20260003, got %+v", fUpdated.Reference)
	}

	// Verify bank transaction (-50000) is updated to [20260003] because amounts match
	_ = bankingClient.UpdateFromStorage()
	bAccUpdated := bankingClient.GetAccount(bankAcc.AccountId)
	if len(bAccUpdated.Transactions[0].TransactionIds) != 1 || bAccUpdated.Transactions[0].TransactionIds[0] != 20260003 {
		t.Errorf("Expected bank transaction to point to [20260003], got %+v", bAccUpdated.Transactions[0].TransactionIds)
	}

	// Now update 20260003 to amount -70000 (creates cancel + new row 20260005)
	finUpdateMismatch := &accounting.TransactionRowProto{
		DateId:      20260822,
		Title:       "Mismatch Amount",
		Description: "Belopp stämmer inte med bank",
		Columns: map[int32]int64{
			1930: -70000,
			6110: 70000,
		},
	}
	mismatchPayload, _ := proto.Marshal(finUpdateMismatch)
	reqUpdateMismatch := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/transaction/20260003", bytes.NewReader(mismatchPayload))
	reqUpdateMismatch = reqUpdateMismatch.WithContext(users.WithUser(reqUpdateMismatch.Context(), adminUser))
	rrUpdateMismatch := httptest.NewRecorder()
	mux.ServeHTTP(rrUpdateMismatch, reqUpdateMismatch)

	if rrUpdateMismatch.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for financial update 2, got %d", rrUpdateMismatch.Code)
	}

	// Verify file is updated to 20260005
	_ = filesClient.UpdateFromStorage()
	fUpdated2 := filesClient.GetFile(attachedFile.FileId)
	if fUpdated2.Reference.Type != files.ReferenceType_TRANSACTION || fUpdated2.Reference.Id != 20260005 {
		t.Errorf("Expected file to point to new transaction 20260005, got %+v", fUpdated2.Reference)
	}

	// Verify bank transaction (-60000 != -70000) was DE-COUPLED (nil)
	_ = bankingClient.UpdateFromStorage()
	bAccMismatch := bankingClient.GetAccount(bankAcc.AccountId)
	if len(bAccMismatch.Transactions[0].TransactionIds) != 0 {
		t.Errorf("Expected bank transaction to be de-coupled on mismatch, got %+v", bAccMismatch.Transactions[0].TransactionIds)
	}

	// 3. Update Initial Balance (Transaction ID = 0)
	initBalDraft := &accounting.TransactionRowProto{
		Description: "Ingående balans",
		Columns: map[int32]int64{
			1930: 1000000,
			2081: -1000000,
		},
	}
	initPayload, _ := proto.Marshal(initBalDraft)
	reqUpdateIB := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/transaction/0", bytes.NewReader(initPayload))
	reqUpdateIB = reqUpdateIB.WithContext(users.WithUser(reqUpdateIB.Context(), adminUser))
	rrUpdateIB := httptest.NewRecorder()
	mux.ServeHTTP(rrUpdateIB, reqUpdateIB)

	if rrUpdateIB.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for initial balance update, got %d. Body: %s", rrUpdateIB.Code, rrUpdateIB.Body.String())
	}
	var respIB accounting.TransactionRowProto
	_ = proto.Unmarshal(rrUpdateIB.Body.Bytes(), &respIB)
	if respIB.TransactionId != 0 || respIB.Columns[1930] != 1000000 {
		t.Errorf("Unexpected initial balance response: %+v", &respIB)
	}

	// 4. Forbidden for reader
	reqForbidden := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/transaction/20260005", bytes.NewReader(finPayload))
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), readerUser))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrForbidden.Code)
	}
}

func TestHandleDeleteTransaction(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100004
	compIDStr := fmt.Sprintf("%d", compID)
	adminUser := &users.User{
		ID:    "admin-delete-user",
		Email: "admin@delete.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readerUser := &users.User{
		ID:    "reader-delete-user",
		Email: "reader@delete.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsersClient().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	// First, create a transaction to delete
	validTx := &accounting.TransactionRowProto{
		DateId:      20260820,
		Title:       "Original Title",
		Description: "Inköp kontorsmaterial",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	tableReq := &accounting.AccountingProto{Transactions: []*accounting.TransactionRowProto{validTx}}
	createPayload, _ := proto.Marshal(tableReq)

	reqCreate := httptest.NewRequest("POST", "/api/v1/companies/"+compIDStr+"/transactions", bytes.NewReader(createPayload))
	reqCreate = reqCreate.WithContext(users.WithUser(reqCreate.Context(), adminUser))
	rrCreate := httptest.NewRecorder()
	mux.ServeHTTP(rrCreate, reqCreate)

	if rrCreate.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created, got %d", rrCreate.Code)
	}

	// Attach a file to 20260001
	filesClient, _ := files.CreateFilesClient(context.Background(), compIDStr)
	delFile, _ := filesClient.AddFile(context.Background(), &files.FileMetadataProto{
		Name:      "DeleteReceipt.jpg",
		Reference: &files.FileReferenceProto{Type: files.ReferenceType_TRANSACTION, Id: 20260001},
	}, []byte(adminUser.ID))

	// Link a bank transaction to 20260001
	bankingClient, _ := banking.CreateBankingClient(context.Background(), compIDStr)
	delBankAcc, _ := bankingClient.AddAccount(context.Background(), &banking.BankAccountProto{
		BankName:                "Handelsbanken",
		AccountingAccountNumber: 1930,
	}, "SEK", adminUser.ID)
	_, _ = bankingClient.AddTransactions(context.Background(), delBankAcc.AccountId, []*banking.BankTransactionProto{
		{
			TransactionId:  1,
			Amount:         -50000,
			TransactionIds: []int32{20260001},
		},
	}, adminUser.ID)

	// 1. Successful deletion (cancellation verification generated)
	reqDelete := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/transaction/20260001", nil)
	reqDelete = reqDelete.WithContext(users.WithUser(reqDelete.Context(), adminUser))
	rrDelete := httptest.NewRecorder()
	mux.ServeHTTP(rrDelete, reqDelete)

	if rrDelete.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for delete transaction, got %d. Body: %s", rrDelete.Code, rrDelete.Body.String())
	}

	txDoc, _ := accounting.CreateAccountingClient(context.Background(), compIDStr)
	all := txDoc.GetAllTransactions()
	if len(all) != 2 {
		t.Fatalf("Expected 2 rows in docstore (original + cancel), got %d", len(all))
	}
	if all[1].TransactionId != 20260002 || all[1].CancelsTransactionId != 20260001 {
		t.Errorf("Unexpected cancel row in docstore: %+v", all[1])
	}

	// Verify attached file was DE-COUPLED (UNASSIGNED)
	_ = filesClient.UpdateFromStorage()
	fDeleted := filesClient.GetFile(delFile.FileId)
	if fDeleted.Reference.Type != files.ReferenceType_UNASSIGNED || fDeleted.Reference.Id != 0 {
		t.Errorf("Expected file to be unassigned after transaction delete, got %+v", fDeleted.Reference)
	}

	// Verify bank transaction was DE-COUPLED (nil)
	_ = bankingClient.UpdateFromStorage()
	bAccDeleted := bankingClient.GetAccount(delBankAcc.AccountId)
	if len(bAccDeleted.Transactions[0].TransactionIds) != 0 {
		t.Errorf("Expected bank transaction to be de-coupled after transaction delete, got %+v", bAccDeleted.Transactions[0].TransactionIds)
	}

	// 2. Not Found error for non-existent transaction
	reqNotFound := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/transaction/20269999", nil)
	reqNotFound = reqNotFound.WithContext(users.WithUser(reqNotFound.Context(), adminUser))
	rrNotFound := httptest.NewRecorder()
	mux.ServeHTTP(rrNotFound, reqNotFound)

	if rrNotFound.Code != http.StatusNotFound && rrNotFound.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 404 or 422 for not found transaction, got %d", rrNotFound.Code)
	}

	// 3. Forbidden for reader
	reqForbidden := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/transaction/20260001", nil)
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), readerUser))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrForbidden.Code)
	}
}

func TestHandleDeleteAccount(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100005
	compIDStr := fmt.Sprintf("%d", compID)
	mockStore.data[accounting.AccountingObjectName(compIDStr)] = []byte{}
	mockStore.revisions[accounting.AccountingObjectName(compIDStr)] = ""

	adminUser := &users.User{
		ID:    "user-account-admin",
		Email: "accountadmin@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readerUser := &users.User{
		ID:    "user-account-reader",
		Email: "accountreader@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsersClient().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	ctx := context.Background()
	accountingDoc, _ := accounting.CreateAccountingClient(ctx, compIDStr)
	_ = accountingDoc.ResetToDefault(ctx, true)

	// 1. Attempt to delete standard account (1930) -> 422
	reqStd := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/account/1930", nil)
	reqStd = reqStd.WithContext(users.WithUser(reqStd.Context(), adminUser))
	rrStd := httptest.NewRecorder()
	mux.ServeHTTP(rrStd, reqStd)

	if rrStd.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for standard account deletion, got %d", rrStd.Code)
	}

	// 2. Add custom account without transactions -> 200 OK
	customAcc := accounting.NewAccount(1999, "Custom Bank", "My bank")
	_ = accountingDoc.SetAccount(ctx, customAcc)

	reqCustom := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/account/1999", nil)
	reqCustom = reqCustom.WithContext(users.WithUser(reqCustom.Context(), adminUser))
	rrCustom := httptest.NewRecorder()
	mux.ServeHTTP(rrCustom, reqCustom)

	if rrCustom.Code != http.StatusOK {
		t.Errorf("Expected 200 OK for custom account deletion, got %d. Body: %s", rrCustom.Code, rrCustom.Body.String())
	}

	// 3. Add custom account WITH a transaction referencing it -> 422
	customAcc2 := accounting.NewAccount(1998, "Custom Expense", "My expense")
	_ = accountingDoc.SetAccount(ctx, customAcc2)

	_, _ = accountingDoc.AddTransactionRows(ctx, []*accounting.TransactionRowProto{
		{
			DateId:      20260820,
			Description: "Tx referencing 1998",
			Columns:     map[int32]int64{1930: 1000, 1998: -1000},
		},
	}, adminUser.ID)

	reqWithTx := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/account/1998", nil)
	reqWithTx = reqWithTx.WithContext(users.WithUser(reqWithTx.Context(), adminUser))
	rrWithTx := httptest.NewRecorder()
	mux.ServeHTTP(rrWithTx, reqWithTx)

	if rrWithTx.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 when deleting account with transactions, got %d", rrWithTx.Code)
	}

	// 4. Forbidden for reader
	reqForbidden := httptest.NewRequest("DELETE", "/api/v1/companies/"+compIDStr+"/account/1998", nil)
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), readerUser))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrForbidden.Code)
	}
}

func TestUpdateAccountingSettingsAPI(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	var compID int64 = 100006
	compIDStr := fmt.Sprintf("%d", compID)
	mockStore.data[accounting.AccountingObjectName(compIDStr)] = []byte{}
	mockStore.revisions[accounting.AccountingObjectName(compIDStr)] = ""

	adminUser := &users.User{
		ID:    "user-settings-admin",
		Email: "settingsadmin@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readerUser := &users.User{
		ID:    "user-settings-reader",
		Email: "settingsreader@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsersClient().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	ctx := context.Background()
	accountingDoc, _ := accounting.CreateAccountingClient(ctx, compIDStr)
	_ = accountingDoc.ResetToDefault(ctx, true)

	// 1. Update settings with admin -> 200 OK
	settingsReq := &accounting.AccountingSettingsProto{
		LockedUntilDateId:   20260630,
		CashBasisAccounting: true,
	}
	payload, _ := proto.Marshal(settingsReq)

	req := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/accounting/settings", bytes.NewReader(payload))
	req = req.WithContext(users.WithUser(req.Context(), adminUser))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp accounting.AccountingSettingsProto
	if err := proto.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if resp.LockedUntilDateId != 20260630 {
		t.Errorf("Expected LockedUntilDateId 20260630, got %d", resp.LockedUntilDateId)
	}
	if !resp.CashBasisAccounting {
		t.Errorf("Expected CashBasisAccounting true, got %v", resp.CashBasisAccounting)
	}
	if string(resp.ModifiedBy) != adminUser.ID {
		t.Errorf("Expected ModifiedBy %s, got %s", adminUser.ID, string(resp.ModifiedBy))
	}

	// Verify locking is active on AccountingClient
	_ = accountingDoc.UpdateFromStorage()
	if !accountingDoc.IsDateLocked(20260630) {
		t.Errorf("Expected date 20260630 to be locked")
	}
	if !accountingDoc.IsDateLocked(20260501) {
		t.Errorf("Expected date 20260501 to be locked")
	}
	if accountingDoc.IsDateLocked(20260701) {
		t.Errorf("Expected date 20260701 to NOT be locked")
	}

	// 2. Forbidden for reader
	reqReader := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/accounting/settings", bytes.NewReader(payload))
	reqReader = reqReader.WithContext(users.WithUser(reqReader.Context(), readerUser))
	rrReader := httptest.NewRecorder()
	mux.ServeHTTP(rrReader, reqReader)

	if rrReader.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrReader.Code)
	}
}

func TestSetAccountAPI(t *testing.T) {
	var compID int64 = 100007
	compIDStr := fmt.Sprintf("%d", compID)
	adminUser := &users.User{
		ID:    "user-admin-sa",
		Email: "admin-sa@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	_ = users.GetUsersClient().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), adminUser.ID, compID, users.RoleAdmin)

	mux := http.NewServeMux()
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	ctx := context.Background()
	accountingDoc, _ := accounting.CreateAccountingClient(ctx, compIDStr)
	_ = accountingDoc.ResetToDefault(ctx, true)

	// 1. Create a new custom account via PUT /api/v1/companies/{compid}/account/1990
	accountReq := &accounting.AccountProto{
		Number:      1990,
		Name:        "Test Account",
		Description: "A custom test account",
	}
	payload, _ := proto.Marshal(accountReq)

	req := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/account/1990", bytes.NewReader(payload))
	req = req.WithContext(users.WithUser(req.Context(), adminUser))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp accounting.AccountProto
	if err := proto.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if resp.Number != 1990 || resp.Name != "Test Account" {
		t.Errorf("Unexpected response: %+v", &resp)
	}

	// 2. Mismatch between path and payload -> 400 Bad Request
	mismatchReq := &accounting.AccountProto{
		Number: 1991,
		Name:   "Mismatch",
	}
	mismatchPayload, _ := proto.Marshal(mismatchReq)
	reqMismatch := httptest.NewRequest("PUT", "/api/v1/companies/"+compIDStr+"/account/1990", bytes.NewReader(mismatchPayload))
	reqMismatch = reqMismatch.WithContext(users.WithUser(reqMismatch.Context(), adminUser))
	rrMismatch := httptest.NewRecorder()
	mux.ServeHTTP(rrMismatch, reqMismatch)

	if rrMismatch.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 Bad Request for mismatched account number, got %d", rrMismatch.Code)
	}
}
