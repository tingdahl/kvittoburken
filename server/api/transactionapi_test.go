package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"bokforing/common"
	"bokforing/companies"
	"bokforing/storage"
	"bokforing/transactions"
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

func (m *mockStorageClient) ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, exists := m.data[object]
	if !exists {
		return nil, "", errors.New("storage: object doesn't exist")
	}
	return data, m.revisions[object], nil
}

func (m *mockStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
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

func (m *mockStorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	return "https://mock-s3-link.com/" + bucket + "/" + object, nil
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

func setupAPIEnv(mockStore *mockStorageClient) {
	storage.SetStorageConstructor(func() (storage.StorageClient, error) {
		return mockStore, nil
	})
	storage.BucketName = "test-bucket"
	mockStore.data["users.pb"] = []byte{}
	mockStore.revisions["users.pb"] = ""
	companies.SetStorageClientForTest(mockStore, "test-bucket")
	users.Init()
}

func TestHandleGetFiles(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "company-abc"
	ctxUser := &users.User{
		ID:    "user-123",
		Email: "user@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsers().AddUser(ctxUser.Email, ctxUser.ID)
	_ = users.GetUsers().SetCompanyRole(ctxUser.ID, compID, users.RoleReader)

	// Populate mock files in store
	transactionsData := []byte("mock transactions protobuf data")
	mockStore.data[companies.TransactionsObjectName(compID)] = transactionsData
	mockStore.revisions[companies.TransactionsObjectName(compID)] = "rev-tx"

	accountsData := []byte("mock accounts protobuf data")
	mockStore.data[companies.AccountsObjectName(compID)] = accountsData
	mockStore.revisions[companies.AccountsObjectName(compID)] = "rev-ac"

	mux := http.NewServeMux()
	HandleTransactionRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Test handleGetTransactionsFile (Success)
	req1 := httptest.NewRequest("GET", "/api/v1/companies/"+compID+"/transactions", nil)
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
	expectedLoc1 := "https://mock-s3-link.com/test-bucket/" + companies.TransactionsObjectName(compID)
	if res1["url"] != expectedLoc1 {
		t.Errorf("Expected URL %s, got %s", expectedLoc1, res1["url"])
	}

	// 2. Test handleGetAccountsFile (Success)
	req2 := httptest.NewRequest("GET", "/api/v1/companies/"+compID+"/accounts", nil)
	req2 = req2.WithContext(users.WithUser(req2.Context(), ctxUser))
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusOK {
		t.Fatalf("Expected status 200 OK, got %d. Body: %s", rr2.Code, rr2.Body.String())
	}
	var res2 map[string]string
	if err := json.Unmarshal(rr2.Body.Bytes(), &res2); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}
	expectedLoc2 := "https://mock-s3-link.com/test-bucket/" + companies.AccountsObjectName(compID)
	if res2["url"] != expectedLoc2 {
		t.Errorf("Expected URL %s, got %s", expectedLoc2, res2["url"])
	}

	// 3. Test handleGetTransactionsFile (Forbidden)
	forbiddenUser := &users.User{
		ID:    "user-456",
		Email: "other@example.com",
	}
	_ = users.GetUsers().AddUser(forbiddenUser.Email, forbiddenUser.ID)

	req3 := httptest.NewRequest("GET", "/api/v1/companies/"+compID+"/transactions", nil)
	req3 = req3.WithContext(users.WithUser(req3.Context(), forbiddenUser))
	rr3 := httptest.NewRecorder()
	mux.ServeHTTP(rr3, req3)

	if rr3.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 Forbidden for unauthorized access, got %d", rr3.Code)
	}

	// 4. Test handleGetTransactionsFile (Not Found)
	req4 := httptest.NewRequest("GET", "/api/v1/companies/nonexistent/transactions", nil)
	req4 = req4.WithContext(users.WithUser(req4.Context(), ctxUser))
	rr4 := httptest.NewRecorder()
	mux.ServeHTTP(rr4, req4)

	if rr4.Code != http.StatusForbidden { // Wait, user has no rights to nonexistent, so it returns 403 Forbidden before 404!
		t.Errorf("Expected status 403 Forbidden for missing company rights, got %d", rr4.Code)
	}
}

func TestHandleCreateTransaction(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "company-tx-test"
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
	_ = users.GetUsers().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsers().SetCompanyRole(adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsers().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsers().SetCompanyRole(readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleTransactionRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Successful creation of single transaction via TransactionTableProto
	validTx := &transactions.TransactionRowProto{
		DateId:      20260820,
		Description: "Inköp kontorsmaterial",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	tableReq1 := &transactions.TransactionTableProto{
		Rows: []*transactions.TransactionRowProto{validTx},
	}
	payload, _ := proto.Marshal(tableReq1)

	req1 := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(payload))
	req1 = req1.WithContext(users.WithUser(req1.Context(), adminUser))
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, req1)

	if rr1.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created, got %d. Body: %s", rr1.Code, rr1.Body.String())
	}

	var respTable1 transactions.TransactionTableProto
	if err := proto.Unmarshal(rr1.Body.Bytes(), &respTable1); err != nil {
		t.Fatalf("Failed to decode response proto: %v", err)
	}
	if len(respTable1.Rows) != 1 {
		t.Fatalf("Expected 1 row in response, got %d", len(respTable1.Rows))
	}
	createdTx1 := respTable1.Rows[0]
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
	validTx2 := &transactions.TransactionRowProto{
		DateId:      20260821,
		Description: "Kundfaktura",
		Columns: map[int32]int64{
			1510: 120000,
			3001: -120000,
		},
	}
	validTx3 := &transactions.TransactionRowProto{
		DateId:      20251231,
		Description: "Bokslut 2025",
		Columns: map[int32]int64{
			1930: -1000,
			6990: 1000,
		},
	}
	tableReq2 := &transactions.TransactionTableProto{
		Rows: []*transactions.TransactionRowProto{validTx2, validTx3},
	}
	payload2, _ := proto.Marshal(tableReq2)
	req2 := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(payload2))
	req2 = req2.WithContext(users.WithUser(req2.Context(), adminUser))
	rr2 := httptest.NewRecorder()
	mux.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created for batch tx, got %d", rr2.Code)
	}
	var respTable2 transactions.TransactionTableProto
	_ = proto.Unmarshal(rr2.Body.Bytes(), &respTable2)
	if len(respTable2.Rows) != 2 {
		t.Fatalf("Expected 2 rows in batch response, got %d", len(respTable2.Rows))
	}
	if respTable2.Rows[0].TransactionId != 20260002 {
		t.Errorf("Expected TransactionId 20260002, got %d", respTable2.Rows[0].TransactionId)
	}
	if respTable2.Rows[1].TransactionId != 20250001 {
		t.Errorf("Expected TransactionId 20250001, got %d", respTable2.Rows[1].TransactionId)
	}

	// 3. Validation error: Unbalanced transaction in batch
	unbalancedTx := &transactions.TransactionRowProto{
		DateId:      20260822,
		Description: "Obalanserad",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -40000,
		},
	}
	unbalTable := &transactions.TransactionTableProto{Rows: []*transactions.TransactionRowProto{unbalancedTx}}
	unbalPayload, _ := proto.Marshal(unbalTable)
	reqUnbal := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(unbalPayload))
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
	noDescTx := &transactions.TransactionRowProto{
		DateId:      20260822,
		Description: "   ",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -50000,
		},
	}
	noDescTable := &transactions.TransactionTableProto{Rows: []*transactions.TransactionRowProto{noDescTx}}
	noDescPayload, _ := proto.Marshal(noDescTable)
	reqNoDesc := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(noDescPayload))
	reqNoDesc = reqNoDesc.WithContext(users.WithUser(reqNoDesc.Context(), adminUser))
	rrNoDesc := httptest.NewRecorder()
	mux.ServeHTTP(rrNoDesc, reqNoDesc)

	if rrNoDesc.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for missing description, got %d", rrNoDesc.Code)
	}

	// 5. Validation error: Invalid date
	invalidDateTx := &transactions.TransactionRowProto{
		DateId:      20269999,
		Description: "Fel datum",
		Columns: map[int32]int64{
			1930: 50000,
			2440: -50000,
		},
	}
	invDateTable := &transactions.TransactionTableProto{Rows: []*transactions.TransactionRowProto{invalidDateTx}}
	invDatePayload, _ := proto.Marshal(invDateTable)
	reqInvDate := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(invDatePayload))
	reqInvDate = reqInvDate.WithContext(users.WithUser(reqInvDate.Context(), adminUser))
	rrInvDate := httptest.NewRecorder()
	mux.ServeHTTP(rrInvDate, reqInvDate)

	if rrInvDate.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for invalid date, got %d", rrInvDate.Code)
	}

	// 6. Forbidden for Reader role
	reqForbidden := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(payload))
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), readerUser))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrForbidden.Code)
	}

	// 7. Unauthorized for nil user
	reqUnauth := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(payload))
	rrUnauth := httptest.NewRecorder()
	mux.ServeHTTP(rrUnauth, reqUnauth)

	if rrUnauth.Code != http.StatusUnauthorized {
		t.Errorf("Expected 401 Unauthorized for nil user, got %d", rrUnauth.Code)
	}
}

func TestHandleInitialBalanceRoutes(t *testing.T) {

	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "company-ib-api-test"
	adminUser := &users.User{
		ID:    "admin-ib-user",
		Email: "admin@ib.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	_ = users.GetUsers().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsers().SetCompanyRole(adminUser.ID, compID, users.RoleAdmin)

	mux := http.NewServeMux()
	HandleTransactionRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. Create/Update Initial Balance (PUT /api/v1/companies/{compid}/transaction/0)
	initTx := &transactions.TransactionRowProto{
		DateId:      0,
		Description: "Ingående balans",
		Columns: map[int32]int64{
			1930: 2500000,
			2081: -2500000,
		},
	}
	payload, _ := proto.Marshal(initTx)

	req1 := httptest.NewRequest("PUT", "/api/v1/companies/"+compID+"/transaction/0", bytes.NewReader(payload))
	req1 = req1.WithContext(users.WithUser(req1.Context(), adminUser))
	rr1 := httptest.NewRecorder()
	mux.ServeHTTP(rr1, req1)

	if rr1.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for setting initial balance, got %d. Body: %s", rr1.Code, rr1.Body.String())
	}

	var createdIB transactions.TransactionRowProto
	if err := proto.Unmarshal(rr1.Body.Bytes(), &createdIB); err != nil {
		t.Fatalf("Failed to decode response proto: %v", err)
	}
	if createdIB.TransactionId != 0 {
		t.Errorf("Expected TransactionId 0, got %d", createdIB.TransactionId)
	}
	if createdIB.DateId != 0 {
		t.Errorf("Expected DateId 0, got %d", createdIB.DateId)
	}
	if createdIB.Columns[1930] != 2500000 {
		t.Errorf("Expected column 1930 = 2500000, got %d", createdIB.Columns[1930])
	}

	// 2. Validation error on unbalanced initial balance
	unbalTx := &transactions.TransactionRowProto{
		Columns: map[int32]int64{
			1930: 2500000,
			2081: -2000000,
		},
	}
	unbalPayload, _ := proto.Marshal(unbalTx)
	reqUnbal := httptest.NewRequest("PUT", "/api/v1/companies/"+compID+"/transaction/0", bytes.NewReader(unbalPayload))
	reqUnbal = reqUnbal.WithContext(users.WithUser(reqUnbal.Context(), adminUser))
	rrUnbal := httptest.NewRecorder()
	mux.ServeHTTP(rrUnbal, reqUnbal)

	if rrUnbal.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for unbalanced initial balance, got %d", rrUnbal.Code)
	}

	// 3. Update existing initial balance
	updateTx := &transactions.TransactionRowProto{
		Description: "Uppdaterad IB",
		Columns: map[int32]int64{
			1930: 3000000,
			2081: -3000000,
		},
	}
	updPayload, _ := proto.Marshal(updateTx)
	reqUpd := httptest.NewRequest("PUT", "/api/v1/companies/"+compID+"/transaction/0", bytes.NewReader(updPayload))
	reqUpd = reqUpd.WithContext(users.WithUser(reqUpd.Context(), adminUser))
	rrUpd := httptest.NewRecorder()
	mux.ServeHTTP(rrUpd, reqUpd)

	if rrUpd.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for updating initial balance, got %d. Body: %s", rrUpd.Code, rrUpd.Body.String())
	}

	txDoc := transactions.CreateTransactionsClient(context.Background(), compID)
	ib := txDoc.GetInitialBalance()
	if ib == nil || ib.Columns[1930] != 3000000 {
		t.Errorf("Expected updated initial balance in docstore, got %v", ib)
	}
}

func TestHandleUpdateTransactionRoutes(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "company-tx-update-api-test"
	adminUser := &users.User{
		ID:    "admin-tx-user",
		Email: "admin@tx.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	readerUser := &users.User{
		ID:    "reader-tx-user",
		Email: "reader@tx.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleReader},
		},
	}
	_ = users.GetUsers().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsers().SetCompanyRole(adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsers().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsers().SetCompanyRole(readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleTransactionRoutes(mux, func(next http.Handler) http.Handler { return next })

	// First, create a transaction to update
	validTx := &transactions.TransactionRowProto{
		DateId:      20260820,
		Title:       "Original Title",
		Description: "Inköp kontorsmaterial",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	tableReq := &transactions.TransactionTableProto{Rows: []*transactions.TransactionRowProto{validTx}}
	createPayload, _ := proto.Marshal(tableReq)

	reqCreate := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(createPayload))
	reqCreate = reqCreate.WithContext(users.WithUser(reqCreate.Context(), adminUser))
	rrCreate := httptest.NewRecorder()
	mux.ServeHTTP(rrCreate, reqCreate)

	if rrCreate.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created, got %d", rrCreate.Code)
	}

	// 1. Metadata-only update (Title and Description)
	metaUpdate := &transactions.TransactionRowProto{
		DateId:      20260820,
		Title:       "Updated Title",
		Description: "Uppdaterad beskrivning",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	metaPayload, _ := proto.Marshal(metaUpdate)

	reqMeta := httptest.NewRequest("PUT", "/api/v1/companies/"+compID+"/transaction/20260001", bytes.NewReader(metaPayload))
	reqMeta = reqMeta.WithContext(users.WithUser(reqMeta.Context(), adminUser))
	rrMeta := httptest.NewRecorder()
	mux.ServeHTTP(rrMeta, reqMeta)

	if rrMeta.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for metadata update, got %d. Body: %s", rrMeta.Code, rrMeta.Body.String())
	}
	var respMeta transactions.TransactionRowProto
	if err := proto.Unmarshal(rrMeta.Body.Bytes(), &respMeta); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if respMeta.TransactionId != 20260001 {
		t.Errorf("Expected TransactionId 20260001, got %d", respMeta.TransactionId)
	}
	if respMeta.Title != "Updated Title" {
		t.Errorf("Expected title 'Updated Title', got '%s'", respMeta.Title)
	}
	if respMeta.Description != "Uppdaterad beskrivning" {
		t.Errorf("Expected description 'Uppdaterad beskrivning', got '%s'", respMeta.Description)
	}

	// 2. Financial update (amounts changed)
	finUpdate := &transactions.TransactionRowProto{
		DateId:      20260820,
		Title:       "Corrected Title",
		Description: "Inköp kontorsmaterial korrigerat",
		Columns: map[int32]int64{
			1930: -60000,
			6110: 60000,
		},
	}
	finPayload, _ := proto.Marshal(finUpdate)

	reqFin := httptest.NewRequest("PUT", "/api/v1/companies/"+compID+"/transaction/20260001", bytes.NewReader(finPayload))
	reqFin = reqFin.WithContext(users.WithUser(reqFin.Context(), adminUser))
	rrFin := httptest.NewRecorder()
	mux.ServeHTTP(rrFin, reqFin)

	if rrFin.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for financial update, got %d. Body: %s", rrFin.Code, rrFin.Body.String())
	}
	var respFin transactions.TransactionRowProto
	if err := proto.Unmarshal(rrFin.Body.Bytes(), &respFin); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}
	if respFin.TransactionId != 20260003 {
		t.Errorf("Expected new transaction ID 20260003, got %d", respFin.TransactionId)
	}
	if respFin.Columns[1930] != -60000 {
		t.Errorf("Expected column 1930 = -60000, got %d", respFin.Columns[1930])
	}

	// 3. Validation error: Unbalanced draft
	unbalUpdate := &transactions.TransactionRowProto{
		DateId:      20260820,
		Description: "Obalanserad",
		Columns: map[int32]int64{
			1930: -60000,
			6110: 50000,
		},
	}
	unbalPayload, _ := proto.Marshal(unbalUpdate)

	reqUnbal := httptest.NewRequest("PUT", "/api/v1/companies/"+compID+"/transaction/20260003", bytes.NewReader(unbalPayload))
	reqUnbal = reqUnbal.WithContext(users.WithUser(reqUnbal.Context(), adminUser))
	rrUnbal := httptest.NewRecorder()
	mux.ServeHTTP(rrUnbal, reqUnbal)

	if rrUnbal.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for unbalanced update, got %d", rrUnbal.Code)
	}

	// 4. Not Found error: Updating non-existent transaction
	reqNotFound := httptest.NewRequest("PUT", "/api/v1/companies/"+compID+"/transaction/20269999", bytes.NewReader(finPayload))
	reqNotFound = reqNotFound.WithContext(users.WithUser(reqNotFound.Context(), adminUser))
	rrNotFound := httptest.NewRecorder()
	mux.ServeHTTP(rrNotFound, reqNotFound)

	if rrNotFound.Code != http.StatusNotFound && rrNotFound.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 404 or 422 for not found transaction, got %d", rrNotFound.Code)
	}

	// 5. Forbidden for reader
	reqForbidden := httptest.NewRequest("PUT", "/api/v1/companies/"+compID+"/transaction/20260003", bytes.NewReader(finPayload))
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), readerUser))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrForbidden.Code)
	}
}

func TestHandleDeleteTransactionRoutes(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "company-tx-delete-api-test"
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
	_ = users.GetUsers().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsers().SetCompanyRole(adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsers().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsers().SetCompanyRole(readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleTransactionRoutes(mux, func(next http.Handler) http.Handler { return next })

	// First, create a transaction to delete
	validTx := &transactions.TransactionRowProto{
		DateId:      20260820,
		Title:       "Original Title",
		Description: "Inköp kontorsmaterial",
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	tableReq := &transactions.TransactionTableProto{Rows: []*transactions.TransactionRowProto{validTx}}
	createPayload, _ := proto.Marshal(tableReq)

	reqCreate := httptest.NewRequest("POST", "/api/v1/companies/"+compID+"/transactions", bytes.NewReader(createPayload))
	reqCreate = reqCreate.WithContext(users.WithUser(reqCreate.Context(), adminUser))
	rrCreate := httptest.NewRecorder()
	mux.ServeHTTP(rrCreate, reqCreate)

	if rrCreate.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created, got %d", rrCreate.Code)
	}

	// 1. Successful deletion (cancellation verification generated)
	reqDelete := httptest.NewRequest("DELETE", "/api/v1/companies/"+compID+"/transaction/20260001", nil)
	reqDelete = reqDelete.WithContext(users.WithUser(reqDelete.Context(), adminUser))
	rrDelete := httptest.NewRecorder()
	mux.ServeHTTP(rrDelete, reqDelete)

	if rrDelete.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for delete transaction, got %d. Body: %s", rrDelete.Code, rrDelete.Body.String())
	}

	txDoc := transactions.CreateTransactionsClient(context.Background(), compID)
	all := txDoc.GetAll()
	if len(all) != 2 {
		t.Fatalf("Expected 2 rows in docstore (original + cancel), got %d", len(all))
	}
	if all[1].TransactionId != 20260002 || all[1].CancelsTransactionId != 20260001 {
		t.Errorf("Unexpected cancel row in docstore: %+v", all[1])
	}

	// 2. Not Found error for non-existent transaction
	reqNotFound := httptest.NewRequest("DELETE", "/api/v1/companies/"+compID+"/transaction/20269999", nil)
	reqNotFound = reqNotFound.WithContext(users.WithUser(reqNotFound.Context(), adminUser))
	rrNotFound := httptest.NewRecorder()
	mux.ServeHTTP(rrNotFound, reqNotFound)

	if rrNotFound.Code != http.StatusNotFound && rrNotFound.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 404 or 422 for not found transaction, got %d", rrNotFound.Code)
	}

	// 3. Forbidden for reader
	reqForbidden := httptest.NewRequest("DELETE", "/api/v1/companies/"+compID+"/transaction/20260001", nil)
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

	compID := "delete-account-api-test"
	mockStore.data[companies.AccountsObjectName(compID)] = []byte{}
	mockStore.revisions[companies.AccountsObjectName(compID)] = ""
	mockStore.data[companies.TransactionsObjectName(compID)] = []byte{}
	mockStore.revisions[companies.TransactionsObjectName(compID)] = ""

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
	_ = users.GetUsers().AddUser(adminUser.Email, adminUser.ID)
	_ = users.GetUsers().SetCompanyRole(adminUser.ID, compID, users.RoleAdmin)
	_ = users.GetUsers().AddUser(readerUser.Email, readerUser.ID)
	_ = users.GetUsers().SetCompanyRole(readerUser.ID, compID, users.RoleReader)

	mux := http.NewServeMux()
	HandleTransactionRoutes(mux, func(next http.Handler) http.Handler { return next })

	ctx := context.Background()
	accountsDoc, _ := transactions.CreateAccountsClient(ctx, compID)
	_ = accountsDoc.ResetToDefault(ctx, true)

	// 1. Attempt to delete standard account (1930) -> 422
	reqStd := httptest.NewRequest("DELETE", "/api/v1/companies/"+compID+"/account/1930", nil)
	reqStd = reqStd.WithContext(users.WithUser(reqStd.Context(), adminUser))
	rrStd := httptest.NewRecorder()
	mux.ServeHTTP(rrStd, reqStd)

	if rrStd.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 for standard account deletion, got %d", rrStd.Code)
	}

	// 2. Add custom account without transactions -> 200 OK
	customAcc := transactions.NewAccount(1999, "Custom Bank", "My bank")
	_ = accountsDoc.SetAccount(ctx, customAcc)

	reqCustom := httptest.NewRequest("DELETE", "/api/v1/companies/"+compID+"/account/1999", nil)
	reqCustom = reqCustom.WithContext(users.WithUser(reqCustom.Context(), adminUser))
	rrCustom := httptest.NewRecorder()
	mux.ServeHTTP(rrCustom, reqCustom)

	if rrCustom.Code != http.StatusOK {
		t.Errorf("Expected 200 OK for custom account deletion, got %d. Body: %s", rrCustom.Code, rrCustom.Body.String())
	}

	// 3. Add custom account WITH a transaction referencing it -> 422
	customAcc2 := transactions.NewAccount(1998, "Custom Expense", "My expense")
	_ = accountsDoc.SetAccount(ctx, customAcc2)

	txDoc := transactions.CreateTransactionsClient(ctx, compID)
	_, _ = txDoc.AddTransactionRows(ctx, []*transactions.TransactionRowProto{
		{
			DateId:      20260820,
			Description: "Tx referencing 1998",
			Columns:     map[int32]int64{1930: 1000, 1998: -1000},
		},
	}, adminUser.ID)

	reqWithTx := httptest.NewRequest("DELETE", "/api/v1/companies/"+compID+"/account/1998", nil)
	reqWithTx = reqWithTx.WithContext(users.WithUser(reqWithTx.Context(), adminUser))
	rrWithTx := httptest.NewRecorder()
	mux.ServeHTTP(rrWithTx, reqWithTx)

	if rrWithTx.Code != http.StatusUnprocessableEntity {
		t.Errorf("Expected 422 when deleting account with transactions, got %d", rrWithTx.Code)
	}

	// 4. Forbidden for reader
	reqForbidden := httptest.NewRequest("DELETE", "/api/v1/companies/"+compID+"/account/1998", nil)
	reqForbidden = reqForbidden.WithContext(users.WithUser(reqForbidden.Context(), readerUser))
	rrForbidden := httptest.NewRecorder()
	mux.ServeHTTP(rrForbidden, reqForbidden)

	if rrForbidden.Code != http.StatusForbidden {
		t.Errorf("Expected 403 Forbidden for reader user, got %d", rrForbidden.Code)
	}
}
