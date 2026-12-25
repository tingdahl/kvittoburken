package banking

import (
	"context"
	"errors"
	"os"
	"testing"

	"bokforing/accounting"
	"github.com/google/uuid"
	"github.com/tingdahl/goutils/storage"
	"google.golang.org/protobuf/proto"
)

var testStorage = storage.NewMockStorageClient()

func TestMain(m *testing.M) {
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return testStorage, nil
	})
	os.Exit(m.Run())
}


func setupTestBankingClient(t *testing.T) (*BankingClient, string) {
	ctx := context.Background()
	companyId := uuid.New().String()

	bc, err := CreateBankingClient(ctx, companyId)
	if err != nil {
		t.Fatalf("Failed to create banking client: %v", err)
	}

	// Initialize empty catalog
	_ = bc.Update(ctx, func(msg proto.Message) error {
		return nil
	})

	return bc, companyId
}

func setupTestAccountingClient(t *testing.T, companyId string) *accounting.AccountingClient {
	ctx := context.Background()
	ac, err := accounting.CreateAccountingClient(ctx, companyId)
	if err != nil {
		t.Fatalf("Failed to create accounting client: %v", err)
	}
	_ = ac.Update(ctx, func(msg proto.Message) error {
		return nil
	})
	return ac
}

func TestBankAccountCRUDAndValidation(t *testing.T) {
	ctx := context.Background()
	bc, _ := setupTestBankingClient(t)
	userId := "user-1"

	// 1. Add Bank Account with valid currency
	acc1, err := bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Handelsbanken",
		AccountName:             "Företagskonto",
		ClearingNumber:          "6846",
		AccountNumber:           "470373628",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}, "SEK", userId)
	if err != nil {
		t.Fatalf("Failed to add bank account: %v", err)
	}
	if acc1.AccountId != 1 {
		t.Errorf("Expected account_id 1, got %d", acc1.AccountId)
	}

	// 2. Reject mismatched currency
	_, err = bc.AddAccount(ctx, &BankAccountProto{
		BankName:      "SEB",
		AccountNumber: "123456",
		Currency:      "EUR",
	}, "SEK", userId)
	if err != ErrInvalidCurrency {
		t.Errorf("Expected ErrInvalidCurrency, got %v", err)
	}

	// 3. Reject duplicate accounting account number (1930)
	_, err = bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Swedbank",
		AccountNumber:           "999999",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}, "SEK", userId)
	if err != ErrAccountingAccountAlreadyLinked {
		t.Errorf("Expected ErrAccountingAccountAlreadyLinked, got %v", err)
	}

	// 4. Add second account with different BAS number
	acc2, err := bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Swedbank",
		AccountName:             "Sparkonto",
		ClearingNumber:          "8000",
		AccountNumber:           "999999",
		Currency:                "SEK",
		AccountingAccountNumber: 1940,
	}, "SEK", userId)
	if err != nil {
		t.Fatalf("Failed to add second account: %v", err)
	}
	if acc2.AccountId != 2 {
		t.Errorf("Expected sequential account_id 2, got %d", acc2.AccountId)
	}

	// 5. Update account metadata
	updated, err := bc.UpdateAccount(ctx, 1, &BankAccountProto{
		BankName:                "Handelsbanken AB",
		AccountName:             "Huvudkonto",
		ClearingNumber:          "6846",
		AccountNumber:           "470373628",
		AccountingAccountNumber: 1930,
	}, "SEK", userId)
	if err != nil {
		t.Fatalf("Failed to update account: %v", err)
	}
	if updated.BankName != "Handelsbanken AB" {
		t.Errorf("Expected updated bank name, got %s", updated.BankName)
	}

	// 6. Delete account
	err = bc.DeleteAccount(ctx, 2, userId)
	if err != nil {
		t.Fatalf("Failed to delete account: %v", err)
	}
	if len(bc.GetAccounts()) != 1 {
		t.Errorf("Expected 1 account remaining, got %d", len(bc.GetAccounts()))
	}
}

func TestBankTransactionsDeduplication(t *testing.T) {
	ctx := context.Background()
	bc, _ := setupTestBankingClient(t)
	userId := "user-1"

	acc, err := bc.AddAccount(ctx, &BankAccountProto{
		BankName:      "Handelsbanken",
		AccountNumber: "470373628",
		Currency:      "SEK",
	}, "SEK", userId)
	if err != nil {
		t.Fatalf("Failed to add account: %v", err)
	}

	txs1 := []*BankTransactionProto{
		{
			BankTransactionId: "FITID-100",
			DateId:            20260801,
			Amount:            -50000,
			BalanceAfter:      1000000,
			Text:              "ICA Supermarket",
		},
		{
			DateId:          20260802,
			Amount:          -15000,
			BalanceAfter:    985000,
			Text:            "Bokio",
			SwishReference: "SWISH-1",
		},
	}

	added1, err := bc.AddTransactions(ctx, acc.AccountId, txs1, userId)
	if err != nil {
		t.Fatalf("Failed to add transactions: %v", err)
	}
	if len(added1) != 2 {
		t.Fatalf("Expected 2 transactions added, got %d", len(added1))
	}
	if added1[0].TransactionId != 1 || added1[1].TransactionId != 2 {
		t.Errorf("Expected sequential IDs 1 and 2, got %d and %d", added1[0].TransactionId, added1[1].TransactionId)
	}

	// Try inserting duplicates: one matching BankTransactionId, one matching content hash, and one new
	txs2 := []*BankTransactionProto{
		{
			BankTransactionId: "FITID-100", // duplicate
			DateId:            20260801,
			Amount:            -50000,
			BalanceAfter:      1000000,
			Text:              "ICA Supermarket",
		},
		{
			DateId:          20260802, // duplicate by hash
			Amount:          -15000,
			BalanceAfter:    985000,
			Text:            "Bokio",
			SwishReference: "SWISH-1",
		},
		{
			DateId:       20260803, // NEW
			Amount:       18900000,
			BalanceAfter: 19885000,
			Text:         "Kundinbetalning",
		},
	}

	added2, err := bc.AddTransactions(ctx, acc.AccountId, txs2, userId)
	if err != nil {
		t.Fatalf("Failed to add transactions: %v", err)
	}
	if len(added2) != 1 {
		t.Fatalf("Expected only 1 new transaction added (2 duplicates skipped), got %d", len(added2))
	}
	if added2[0].TransactionId != 3 {
		t.Errorf("Expected sequential ID 3, got %d", added2[0].TransactionId)
	}
}

func TestReconciliationMatching(t *testing.T) {
	ctx := context.Background()
	bc, companyId := setupTestBankingClient(t)
	ac := setupTestAccountingClient(t, companyId)
	userId := "user-1"

	// Create Bank Account linked to 1930
	acc, _ := bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Handelsbanken",
		AccountNumber:           "470373628",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}, "SEK", userId)

	// Create Bank Transaction (-500 kr = -50000 öre)
	added, _ := bc.AddTransactions(ctx, acc.AccountId, []*BankTransactionProto{
		{
			DateId:       20260801,
			Amount:       -50000,
			BalanceAfter: 500000,
			Text:         "Kontorsmaterial",
		},
		{
			DateId:       20260802,
			Amount:       -20000,
			BalanceAfter: 480000,
			Text:         "Fika del 1",
		},
		{
			DateId:       20260802,
			Amount:       -30000,
			BalanceAfter: 450000,
			Text:         "Fika del 2",
		},
	}, userId)

	// Create Accounting Transactions
	// Tx 1: 1930 Credit (-50000), 6110 Debit (+50000)
	txs1, err := ac.AddTransactionRows(ctx, []*accounting.TransactionRowProto{
		{
			DateId:      20260801,
			Description: "Kontorsmaterial",
			Columns: map[int32]int64{
				1930: -50000,
				6110: 50000,
			},
		},
	}, "user-1")
	if err != nil {
		t.Fatalf("Failed to add accounting tx: %v", err)
	}
	tx1 := txs1[0]

	// 1. Reconcile 1:1 match
	err = bc.Reconcile(ctx, &ReconcileTransactionsRequestProto{
		AccountId:                 acc.AccountId,
		BankTransactionIds:       []int32{added[0].TransactionId},
		AccountingTransactionIds: []int32{tx1.TransactionId},
	}, ac, userId)
	if err != nil {
		t.Fatalf("Failed 1:1 reconciliation: %v", err)
	}

	// Check linked ID
	accRefreshed := bc.GetAccount(acc.AccountId)
	if len(accRefreshed.Transactions[0].TransactionIds) != 1 || accRefreshed.Transactions[0].TransactionIds[0] != tx1.TransactionId {
		t.Errorf("Expected transaction linked to %d", tx1.TransactionId)
	}

	// 2. Many-to-1 match (Two bank txs (-200 kr and -300 kr) to one accounting tx (-500 kr))
	txs2, _ := ac.AddTransactionRows(ctx, []*accounting.TransactionRowProto{
		{
			DateId:      20260802,
			Description: "Fika",
			Columns: map[int32]int64{
				1930: -50000,
				6110: 50000,
			},
		},
	}, "user-1")
	tx2 := txs2[0]

	err = bc.Reconcile(ctx, &ReconcileTransactionsRequestProto{
		AccountId:                 acc.AccountId,
		BankTransactionIds:       []int32{added[1].TransactionId, added[2].TransactionId},
		AccountingTransactionIds: []int32{tx2.TransactionId},
	}, ac, userId)
	if err != nil {
		t.Fatalf("Failed N:1 reconciliation: %v", err)
	}

	// 3. Reject Mismatched Amount
	txsMismatch, _ := ac.AddTransactionRows(ctx, []*accounting.TransactionRowProto{
		{
			DateId:      20260805,
			Description: "Mismatch",
			Columns: map[int32]int64{
				1930: -100000, // -1000 kr
				6110: 100000,
			},
		},
	}, "user-1")
	txMismatch := txsMismatch[0]

	err = bc.Reconcile(ctx, &ReconcileTransactionsRequestProto{
		AccountId:                 acc.AccountId,
		BankTransactionIds:       []int32{added[0].TransactionId}, // -500 kr
		AccountingTransactionIds: []int32{txMismatch.TransactionId},
	}, ac, userId)
	if !errors.Is(err, ErrReconciliationAmountMismatch) {
		t.Errorf("Expected ErrReconciliationAmountMismatch, got %v", err)
	}

	// 4. Reject Many-to-Many
	err = bc.Reconcile(ctx, &ReconcileTransactionsRequestProto{
		AccountId:                 acc.AccountId,
		BankTransactionIds:       []int32{added[1].TransactionId, added[2].TransactionId},
		AccountingTransactionIds: []int32{tx1.TransactionId, tx2.TransactionId},
	}, ac, userId)
	if !errors.Is(err, ErrInvalidReconciliationCardinality) {
		t.Errorf("Expected ErrInvalidReconciliationCardinality, got %v", err)
	}

	// 5. Unreconcile
	err = bc.Unreconcile(ctx, &UnlinkBankTransactionsRequestProto{
		AccountId:           acc.AccountId,
		BankTransactionIds: []int32{added[0].TransactionId},
	}, userId)
	if err != nil {
		t.Fatalf("Failed to unreconcile: %v", err)
	}
	if len(bc.GetAccount(acc.AccountId).Transactions[0].TransactionIds) != 0 {
		t.Errorf("Expected links cleared after unreconcile")
	}
}

func TestAccountingUpdateReconciliationMigration(t *testing.T) {
	ctx := context.Background()
	bc, companyId := setupTestBankingClient(t)
	ac := setupTestAccountingClient(t, companyId)
	userId := "user-1"

	acc, _ := bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Handelsbanken",
		AccountNumber:           "470373628",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}, "SEK", userId)

	added, _ := bc.AddTransactions(ctx, acc.AccountId, []*BankTransactionProto{
		{
			DateId:       20260801,
			Amount:       -50000,
			BalanceAfter: 500000,
			Text:         "Kontorsmaterial",
		},
	}, userId)

	txsOld, _ := ac.AddTransactionRows(ctx, []*accounting.TransactionRowProto{
		{
			DateId:      20260801,
			Description: "Kontorsmaterial",
			Columns: map[int32]int64{
				1930: -50000,
				6110: 50000,
			},
		},
	}, "user-1")
	txOld := txsOld[0]

	_ = bc.Reconcile(ctx, &ReconcileTransactionsRequestProto{
		AccountId:                 acc.AccountId,
		BankTransactionIds:       []int32{added[0].TransactionId},
		AccountingTransactionIds: []int32{txOld.TransactionId},
	}, ac, userId)

	// Scenario A: Update transaction keeping same amount on 1930 -> link is migrated to new ID
	txReplacementSameAmount := &accounting.TransactionRowProto{
		TransactionId: 999,
		DateId:        20260801,
		Columns: map[int32]int64{
			1930: -50000,
			6110: 50000,
		},
	}
	err := bc.OnAccountingTransactionUpdated(ctx, txOld.TransactionId, txReplacementSameAmount, ac, userId)
	if err != nil {
		t.Fatalf("Failed OnAccountingTransactionUpdated: %v", err)
	}

	linkedIds := bc.GetAccount(acc.AccountId).Transactions[0].TransactionIds
	if len(linkedIds) != 1 || linkedIds[0] != 999 {
		t.Errorf("Expected link migrated to 999, got %v", linkedIds)
	}

	// Scenario B: Update transaction with different amount on 1930 -> link is removed (unreconciled)
	txReplacementDifferentAmount := &accounting.TransactionRowProto{
		TransactionId: 1000,
		DateId:        20260801,
		Columns: map[int32]int64{
			1930: -75000, // changed amount
			6110: 75000,
		},
	}
	err = bc.OnAccountingTransactionUpdated(ctx, 999, txReplacementDifferentAmount, ac, userId)
	if err != nil {
		t.Fatalf("Failed OnAccountingTransactionUpdated: %v", err)
	}

	linkedIds = bc.GetAccount(acc.AccountId).Transactions[0].TransactionIds
	if len(linkedIds) != 0 {
		t.Errorf("Expected link removed after mismatching update, got %v", linkedIds)
	}
}

func TestUnreconcileExpandsNTo1Group(t *testing.T) {
	ctx := context.Background()
	bc, companyId := setupTestBankingClient(t)
	ac := setupTestAccountingClient(t, companyId)
	userId := "user-1"

	acc, _ := bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Handelsbanken",
		AccountNumber:           "470373628",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}, "SEK", userId)

	added, _ := bc.AddTransactions(ctx, acc.AccountId, []*BankTransactionProto{
		{DateId: 20260802, Amount: -20000, BalanceAfter: 480000, Text: "Del 1"},
		{DateId: 20260802, Amount: -30000, BalanceAfter: 450000, Text: "Del 2"},
	}, userId)

	txs, _ := ac.AddTransactionRows(ctx, []*accounting.TransactionRowProto{
		{
			DateId:      20260802,
			Description: "Fika N:1",
			Columns:     map[int32]int64{1930: -50000, 6110: 50000},
		},
	}, userId)

	if err := bc.Reconcile(ctx, &ReconcileTransactionsRequestProto{
		AccountId:                acc.AccountId,
		BankTransactionIds:       []int32{added[0].TransactionId, added[1].TransactionId},
		AccountingTransactionIds: []int32{txs[0].TransactionId},
	}, ac, userId); err != nil {
		t.Fatalf("Failed N:1 reconcile: %v", err)
	}

	// Unreconciling only one sibling must unlink the entire N:1 group.
	if err := bc.Unreconcile(ctx, &UnlinkBankTransactionsRequestProto{
		AccountId:          acc.AccountId,
		BankTransactionIds: []int32{added[0].TransactionId},
	}, userId); err != nil {
		t.Fatalf("Failed N:1 unreconcile: %v", err)
	}

	for i, tx := range bc.GetAccount(acc.AccountId).Transactions {
		if len(tx.TransactionIds) != 0 {
			t.Errorf("Expected bank tx %d unlinked after N:1 sibling unreconcile, got %v", i, tx.TransactionIds)
		}
	}
}

func TestAccountingUpdateReconciliationMigration_1ToN(t *testing.T) {
	ctx := context.Background()
	bc, companyId := setupTestBankingClient(t)
	ac := setupTestAccountingClient(t, companyId)
	userId := "user-1"

	acc, _ := bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Handelsbanken",
		AccountNumber:           "470373628",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}, "SEK", userId)

	added, _ := bc.AddTransactions(ctx, acc.AccountId, []*BankTransactionProto{
		{DateId: 20260806, Amount: -1548000, BalanceAfter: 500000, Text: "Pension & Spar AB"},
	}, userId)

	txRows, _ := ac.AddTransactionRows(ctx, []*accounting.TransactionRowProto{
		{DateId: 20260806, Description: "Pension del 1", Columns: map[int32]int64{1930: -1000000, 7410: 1000000}},
		{DateId: 20260806, Description: "Pension del 2", Columns: map[int32]int64{1930: -548000, 7410: 548000}},
	}, userId)
	txA, txB := txRows[0], txRows[1]

	if err := bc.Reconcile(ctx, &ReconcileTransactionsRequestProto{
		AccountId:                acc.AccountId,
		BankTransactionIds:       []int32{added[0].TransactionId},
		AccountingTransactionIds: []int32{txA.TransactionId, txB.TransactionId},
	}, ac, userId); err != nil {
		t.Fatalf("Failed 1:N reconcile: %v", err)
	}

	// Replace txA with txA2 keeping the same bank amount (-1000000) -> link migrates to [txA2, txB].
	txA2 := &accounting.TransactionRowProto{
		TransactionId: 20260999,
		DateId:        20260806,
		Columns:       map[int32]int64{1930: -1000000, 7410: 1000000},
	}
	if err := bc.OnAccountingTransactionUpdated(ctx, txA.TransactionId, txA2, ac, userId); err != nil {
		t.Fatalf("Failed OnAccountingTransactionUpdated (same amount): %v", err)
	}

	gotIds := bc.GetAccount(acc.AccountId).Transactions[0].TransactionIds
	hasA2, hasB, hasOldA := false, false, false
	for _, id := range gotIds {
		if id == txA2.TransactionId {
			hasA2 = true
		}
		if id == txB.TransactionId {
			hasB = true
		}
		if id == txA.TransactionId {
			hasOldA = true
		}
	}
	if !hasA2 || !hasB || hasOldA || len(gotIds) != 2 {
		t.Fatalf("Expected migrated 1:N links [%d, %d], got %v", txA2.TransactionId, txB.TransactionId, gotIds)
	}

	// Replace txA2 with a different bank amount -> bank link is cleared.
	txA3 := &accounting.TransactionRowProto{
		TransactionId: 20261000,
		DateId:        20260806,
		Columns:       map[int32]int64{1930: -900000, 7410: 900000},
	}
	if err := bc.OnAccountingTransactionUpdated(ctx, txA2.TransactionId, txA3, ac, userId); err != nil {
		t.Fatalf("Failed OnAccountingTransactionUpdated (changed amount): %v", err)
	}
	if remaining := bc.GetAccount(acc.AccountId).Transactions[0].TransactionIds; len(remaining) != 0 {
		t.Errorf("Expected 1:N links cleared after amount mismatch, got %v", remaining)
	}
}

func TestLastStatementImportedTimestamp(t *testing.T) {
	ctx := context.Background()
	bc, _ := setupTestBankingClient(t)
	userId := "user-1"

	acc, err := bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Handelsbanken",
		AccountName:             "Företagskonto",
		AccountNumber:           "470373628",
		Currency:                "SEK",
		AccountingAccountNumber: 1930,
	}, "SEK", userId)
	if err != nil {
		t.Fatalf("Failed to add account: %v", err)
	}
	if acc.LastStatementImportedAtUnixMs != 0 {
		t.Fatalf("Expected initial LastStatementImportedAtUnixMs 0, got %d", acc.LastStatementImportedAtUnixMs)
	}

	// 1. AddTransactions stamps timestamp even on initial import
	tx := &BankTransactionProto{
		BankTransactionId: "tx-1",
		DateId:            20261201,
		Amount:            10000,
		Text:              "Deposit",
	}
	if _, err := bc.AddTransactions(ctx, acc.AccountId, []*BankTransactionProto{tx}, userId); err != nil {
		t.Fatalf("Failed to add transactions: %v", err)
	}
	firstImportTs := bc.GetAccount(acc.AccountId).LastStatementImportedAtUnixMs
	if firstImportTs <= 0 {
		t.Fatalf("Expected LastStatementImportedAtUnixMs > 0 after import, got %d", firstImportTs)
	}

	// 2. Duplicate-only / empty AddTransactions still updates timestamp (non-decreasing)
	if _, err := bc.AddTransactions(ctx, acc.AccountId, []*BankTransactionProto{
		{BankTransactionId: "tx-1", DateId: 20261201, Amount: 10000, Text: "Deposit"},
	}, userId); err != nil {
		t.Fatalf("Failed duplicate AddTransactions: %v", err)
	}
	dupImportTs := bc.GetAccount(acc.AccountId).LastStatementImportedAtUnixMs
	if dupImportTs < firstImportTs {
		t.Fatalf("Expected duplicate import timestamp %d >= %d", dupImportTs, firstImportTs)
	}

	if _, err := bc.AddTransactions(ctx, acc.AccountId, nil, userId); err != nil {
		t.Fatalf("Failed empty AddTransactions: %v", err)
	}
	emptyImportTs := bc.GetAccount(acc.AccountId).LastStatementImportedAtUnixMs
	if emptyImportTs < dupImportTs {
		t.Fatalf("Expected empty import timestamp %d >= %d", emptyImportTs, dupImportTs)
	}

	// 3. RecordStatementImport stamps timestamp on an existing account
	acc2, err := bc.AddAccount(ctx, &BankAccountProto{
		BankName:                "Skatteverket",
		AccountName:             "Skattekonto",
		AccountNumber:           "165560360793",
		Currency:                "SEK",
		AccountingAccountNumber: 1630,
	}, "SEK", userId)
	if err != nil {
		t.Fatalf("Failed to add second account: %v", err)
	}
	if err := bc.RecordStatementImport(ctx, acc2.AccountId, userId); err != nil {
		t.Fatalf("RecordStatementImport failed: %v", err)
	}
	if got := bc.GetAccount(acc2.AccountId).LastStatementImportedAtUnixMs; got <= 0 {
		t.Fatalf("Expected RecordStatementImport to set timestamp > 0, got %d", got)
	}

	// 4. RecordStatementImport returns ErrAccountNotFound for unknown account
	if err := bc.RecordStatementImport(ctx, 9999, userId); !errors.Is(err, ErrAccountNotFound) {
		t.Fatalf("Expected ErrAccountNotFound, got %v", err)
	}
}
