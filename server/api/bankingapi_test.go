package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"bokforing/accounting"
	"bokforing/banking"
	"bokforing/companies"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func setupBankingTestUserAndCompany(mockStore *mockStorageClient) (*users.User, string) {
	setupAPIEnv(mockStore)

	compID, _ := companies.CreateCompany(context.Background(), "Banking Test AB", "556677-8899", companies.CompanyProtoRow_COMPANY_TYPE_INCORPORATED)
	compIDStr := fmt.Sprintf("%d", compID)

	user := &users.User{
		ID:    "user-bank-1",
		Email: "bankadmin@example.com",
		CompanyRights: []users.CompanyRight{
			{CompanyID: compID, Role: users.RoleAdmin},
		},
	}
	_ = users.GetUsersClient().AddUser(user.Email, user.ID)
	_ = users.GetUsersClient().SetCompanyRole(context.Background(), user.ID, compID, users.RoleAdmin)

	return user, compIDStr
}

func TestBankingAPIAccountsCRUD(t *testing.T) {
	mockStore := newMockStorageClient()
	user, compID := setupBankingTestUserAndCompany(mockStore)

	mux := http.NewServeMux()
	HandleBankingRoutes(mux, func(next http.Handler) http.Handler { return next })

	// 1. GET Banking catalog URL
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/companies/%s/banking", compID), nil)
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for GET catalog, got %d: %s", rr.Code, rr.Body.String())
	}
	var getResp map[string]string
	_ = json.Unmarshal(rr.Body.Bytes(), &getResp)
	if getResp["url"] == "" {
		t.Fatalf("Expected non-empty url in GET catalog response")
	}

	// 2. Create Bank Account (POST /accounts)
	createReq := &banking.CreateBankAccountRequestProto{
		BankName:                "Handelsbanken",
		AccountName:             "Affärskonto",
		ClearingNumber:          "6846",
		AccountNumber:           "470373628",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}
	body, _ := proto.Marshal(createReq)
	req = httptest.NewRequest("POST", fmt.Sprintf("/api/v1/companies/%s/banking/accounts", compID), bytes.NewReader(body))
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created for POST account, got %d: %s", rr.Code, rr.Body.String())
	}
	var createdAccount banking.BankAccountProto
	_ = proto.Unmarshal(rr.Body.Bytes(), &createdAccount)
	if createdAccount.AccountId != 1 {
		t.Errorf("Expected account_id 1, got %d", createdAccount.AccountId)
	}

	// 3. Reject Currency Mismatch (POST /accounts with EUR)
	badCurrencyReq := &banking.CreateBankAccountRequestProto{
		BankName:      "SEB",
		AccountNumber: "999",
		Currency:      "EUR",
	}
	body, _ = proto.Marshal(badCurrencyReq)
	req = httptest.NewRequest("POST", fmt.Sprintf("/api/v1/companies/%s/banking/accounts", compID), bytes.NewReader(body))
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("Expected 422 for invalid currency, got %d", rr.Code)
	}

	// 4. Reject Duplicate BAS Account (POST /accounts with 1930)
	dupBasReq := &banking.CreateBankAccountRequestProto{
		BankName:                "Swedbank",
		AccountNumber:           "888",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}
	body, _ = proto.Marshal(dupBasReq)
	req = httptest.NewRequest("POST", fmt.Sprintf("/api/v1/companies/%s/banking/accounts", compID), bytes.NewReader(body))
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("Expected 422 for duplicate BAS account, got %d", rr.Code)
	}

	// 5. Update Bank Account (PUT /accounts/1)
	updateReq := &banking.UpdateBankAccountRequestProto{
		BankName:                "Handelsbanken AB",
		AccountName:             "Huvudkonto",
		ClearingNumber:          "6846",
		AccountNumber:           "470373628",
		AccountingAccountNumber: 1930,
	}
	body, _ = proto.Marshal(updateReq)
	req = httptest.NewRequest("PUT", fmt.Sprintf("/api/v1/companies/%s/banking/accounts/1", compID), bytes.NewReader(body))
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for PUT account, got %d: %s", rr.Code, rr.Body.String())
	}

	// 6. Delete Bank Account (DELETE /accounts/1)
	req = httptest.NewRequest("DELETE", fmt.Sprintf("/api/v1/companies/%s/banking/accounts/1", compID), nil)
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for DELETE account, got %d", rr.Code)
	}
}

func TestBankingAPITransactionsAndReconciliation(t *testing.T) {
	mockStore := newMockStorageClient()
	user, compID := setupBankingTestUserAndCompany(mockStore)

	mux := http.NewServeMux()
	HandleBankingRoutes(mux, func(next http.Handler) http.Handler { return next })
	HandleAccountingRoutes(mux, func(next http.Handler) http.Handler { return next })

	ctx := context.Background()

	// 1. Create Bank Account
	bc, _ := banking.CreateBankingClient(ctx, compID)
	acc, _ := bc.AddAccount(ctx, &banking.BankAccountProto{
		BankName:                "Handelsbanken",
		AccountNumber:           "470373628",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}, "SEK", user.ID)

	// 2. Add Bank Transactions (POST /accounts/0/transactions)
	txsReq := &banking.AddBankTransactionsRequestProto{
		Transactions: []*banking.BankTransactionProto{
			{
				DateId:       20260801,
				Amount:       -50000,
				BalanceAfter: 500000,
				Text:         "Kontorsmaterial",
			},
			{
				DateId:       20260802,
				Amount:       -10000,
				BalanceAfter: 490000,
				Text:         "Kaffe",
			},
		},
	}
	body, _ := proto.Marshal(txsReq)
	req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/companies/%s/banking/accounts/%d/transactions", compID, acc.AccountId), bytes.NewReader(body))
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("Expected 201 Created for add transactions, got %d: %s", rr.Code, rr.Body.String())
	}

	// 3. Add Accounting Transaction via AccountingClient
	ac, _ := accounting.CreateAccountingClient(ctx, compID)
	accTxs, err := ac.AddTransactionRows(ctx, []*accounting.TransactionRowProto{
		{
			DateId:      20260801,
			Description: "Kontorsmaterial",
			Columns: map[int32]int64{
				1930: -50000,
				6110: 50000,
			},
		},
	}, user.ID)
	if err != nil {
		t.Fatalf("Failed to add accounting tx: %v", err)
	}
	accTxId := accTxs[0].TransactionId

	// 4. Reconcile 1:1 match (POST /banking/reconcile)
	recReq := &banking.ReconcileTransactionsRequestProto{
		AccountId:                 acc.AccountId,
		BankTransactionIds:       []int32{1},
		AccountingTransactionIds: []int32{accTxId},
	}
	body, _ = proto.Marshal(recReq)
	req = httptest.NewRequest("POST", fmt.Sprintf("/api/v1/companies/%s/banking/reconcile", compID), bytes.NewReader(body))
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for reconcile, got %d: %s", rr.Code, rr.Body.String())
	}

	// Verify link
	_ = bc.UpdateFromStorage()
	if len(bc.GetAccount(acc.AccountId).Transactions[0].TransactionIds) != 1 {
		t.Errorf("Expected 1 linked accounting transaction")
	}

	// 5. Unreconcile (POST /banking/unreconcile)
	unrecReq := &banking.UnlinkBankTransactionsRequestProto{
		AccountId:           acc.AccountId,
		BankTransactionIds: []int32{1},
	}
	body, _ = proto.Marshal(unrecReq)
	req = httptest.NewRequest("POST", fmt.Sprintf("/api/v1/companies/%s/banking/unreconcile", compID), bytes.NewReader(body))
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for unreconcile, got %d: %s", rr.Code, rr.Body.String())
	}

	// 6. Delete Bank Transaction (DELETE /accounts/1/transactions/2)
	req = httptest.NewRequest("DELETE", fmt.Sprintf("/api/v1/companies/%s/banking/accounts/%d/transactions/2", compID, acc.AccountId), nil)
	req = req.WithContext(users.WithUser(req.Context(), user))
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK for delete transaction, got %d: %s", rr.Code, rr.Body.String())
	}
}
