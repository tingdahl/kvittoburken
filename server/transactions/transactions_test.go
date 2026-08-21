package transactions

import (
	"context"
	"testing"
)

func TestGetTransactionYear(t *testing.T) {
	tests := []struct {
		name     string
		id       int32
		expected int16
	}{
		{"Small ID (unpadded)", 2026, 2026},
		{"Short ID (1 digit sequence)", 20261, 2026},
		{"Standard padded 1", 20260001, 2026},
		{"Standard padded 11", 20260011, 2026},
		{"Standard padded 1234", 20261234, 2026},
		{"Extended padded 12345", 202612345, 2026},
		{"Long padded (5 digit sequence)", 202600001, 2026},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := getTransactionYear(tc.id)
			if result != tc.expected {
				t.Errorf("getTransactionYear(%d) = %d; want %d", tc.id, result, tc.expected)
			}
		})
	}
}

func TestGetTransactionNumber(t *testing.T) {
	tests := []struct {
		name     string
		id       int32
		expected int16
	}{
		{"Small ID (unpadded)", 2026, 0},
		{"Short ID (1 digit sequence)", 20261, 1},
		{"Standard padded 1", 20260001, 1},
		{"Standard padded 11", 20260011, 11},
		{"Standard padded 1234", 20261234, 1234},
		{"Extended padded 12345", 202612345, 12345},
		{"Long padded (5 digit sequence)", 202600001, 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := getTransactionNumber(tc.id)
			if result != tc.expected {
				t.Errorf("getTransactionNumber(%d) = %d; want %d", tc.id, result, tc.expected)
			}
		})
	}
}

func TestGetTransactionID(t *testing.T) {
	tests := []struct {
		name     string
		year     int16
		number   int16
		expected int32
	}{
		{"Zero number", 2026, 0, 20260000},
		{"Number 1", 2026, 1, 20260001},
		{"Number 11", 2026, 11, 20260011},
		{"Number 1234", 2026, 1234, 20261234},
		{"Number 12345", 2026, 12345, 202612345},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := getTransactionID(tc.year, tc.number)
			if result != tc.expected {
				t.Errorf("getTransactionID(%d, %d) = %d; want %d", tc.year, tc.number, result, tc.expected)
			}
		})
	}
}

func TestAddTransactionRows(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctx := context.Background()
	compID := "company-unit-test"
	txs := CreateTransactionsClient(ctx, compID)

	// 1. Add first single transaction for 2026
	row1 := &TransactionRowProto{
		DateId:      20260115,
		Description: "First Entry",
		Columns:     map[int32]int64{1930: 1000, 2440: -1000},
	}
	res1, err := txs.AddTransactionRows(ctx, []*TransactionRowProto{row1}, "user-1")
	if err != nil {
		t.Fatalf("Failed to add first transaction: %v", err)
	}
	if len(res1) != 1 || res1[0].TransactionId != 20260001 {
		t.Errorf("Expected TransactionId 20260001, got %v", res1[0].TransactionId)
	}
	if string(res1[0].CreatedBy) != "user-1" {
		t.Errorf("Expected CreatedBy 'user-1', got '%s'", string(res1[0].CreatedBy))
	}
	if res1[0].CreatedAtUnixMs == 0 {
		t.Errorf("Expected non-zero CreatedAtUnixMs")
	}

	// 2. Add batch of two transactions atomically (one for 2026, one for 2025)
	batch := []*TransactionRowProto{
		{
			DateId:      20260220,
			Description: "Second Entry 2026",
			Columns:     map[int32]int64{1930: -500, 5010: 500},
		},
		{
			DateId:      20251210,
			Description: "Previous Year Entry 2025",
			Columns:     map[int32]int64{1930: 200, 2440: -200},
		},
	}
	resBatch, err := txs.AddTransactionRows(ctx, batch, "user-2")
	if err != nil {
		t.Fatalf("Failed to add batch transactions: %v", err)
	}
	if len(resBatch) != 2 {
		t.Fatalf("Expected 2 transactions in batch result, got %d", len(resBatch))
	}
	if resBatch[0].TransactionId != 20260002 {
		t.Errorf("Expected second 2026 transaction to be 20260002, got %d", resBatch[0].TransactionId)
	}
	if resBatch[1].TransactionId != 20250001 {
		t.Errorf("Expected 2025 transaction to be 20250001, got %d", resBatch[1].TransactionId)
	}

	// 3. Atomicity verification: if one row in batch is invalid, none are committed
	invalidBatch := []*TransactionRowProto{
		{
			DateId:      20260301,
			Description: "Valid row",
			Columns:     map[int32]int64{1930: 100, 2440: -100},
		},
		{
			DateId:      20260301,
			Description: "Unbalanced invalid row",
			Columns:     map[int32]int64{1930: 100, 2440: -50},
		},
	}
	_, errInvalid := txs.AddTransactionRows(ctx, invalidBatch, "user-1")
	if errInvalid == nil {
		t.Fatal("Expected error on invalid batch, got nil")
	}

	// Verify ledger still only has the 3 previous transactions
	all := txs.GetAll()
	if len(all) != 3 {
		t.Fatalf("Expected exactly 3 transactions in table after failed batch, got %d", len(all))
	}
	if all[0].TransactionId != 20260001 || all[1].TransactionId != 20260002 || all[2].TransactionId != 20250001 {
		t.Errorf("Unexpected transaction order: %v, %v, %v", all[0].TransactionId, all[1].TransactionId, all[2].TransactionId)
	}
}


func TestSetAndGetInitialBalance(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctx := context.Background()
	compID := "company-ib-test"
	txs := CreateTransactionsClient(ctx, compID)

	// Initially nil
	if ib := txs.GetInitialBalance(); ib != nil {
		t.Errorf("Expected nil initial balance, got %v", ib)
	}

	// Set initial balance
	initRow := &TransactionRowProto{
		Description: "Ingående balans 2026",
		Columns: map[int32]int64{
			1930: 2500000,
			2081: -2500000,
		},
	}

	savedIB, err := txs.SetInitialBalance(ctx, initRow, "user-admin")
	if err != nil {
		t.Fatalf("Failed to set initial balance: %v", err)
	}
	if savedIB.TransactionId != InitialBalanceTransactionID {
		t.Errorf("Expected TransactionId 0, got %d", savedIB.TransactionId)
	}
	if savedIB.DateId != 0 {
		t.Errorf("Expected DateId 0, got %d", savedIB.DateId)
	}
	if string(savedIB.CreatedBy) != "user-admin" {
		t.Errorf("Expected CreatedBy 'user-admin', got '%s'", string(savedIB.CreatedBy))
	}

	// Verify retrieval via GetInitialBalance
	ib := txs.GetInitialBalance()
	if ib == nil {
		t.Fatal("Expected non-nil initial balance")
	}
	if ib.Columns[1930] != 2500000 || ib.Columns[2081] != -2500000 {
		t.Errorf("Unexpected initial balance columns: %v", ib.Columns)
	}

	// Verify retrieval via GetTransactionByID(0)
	tx0 := txs.GetTransactionByID(0)
	if tx0 == nil {
		t.Fatal("Expected GetTransactionByID(0) to return initial balance")
	}
	if tx0.Columns[1930] != 2500000 {
		t.Errorf("Expected column 1930 = 2500000, got %d", tx0.Columns[1930])
	}

	// Verify GetAll() does NOT include initial balance
	if len(txs.GetAll()) != 0 {
		t.Errorf("Expected GetAll() to have 0 rows, got %d", len(txs.GetAll()))
	}
}

func TestValidateTransaction(t *testing.T) {
	// 1. Valid regular transaction
	validTx := &TransactionRowProto{
		DateId:      20260115,
		Description: "Valid row",
		Columns:     map[int32]int64{1930: 100, 2440: -100},
	}
	if err := ValidateTransaction(validTx, false); err != nil {
		t.Errorf("Expected valid transaction to pass, got: %v", err)
	}

	// 2. Missing date
	noDateTx := &TransactionRowProto{
		DateId:      0,
		Description: "No date",
		Columns:     map[int32]int64{1930: 100, 2440: -100},
	}
	if err := ValidateTransaction(noDateTx, false); err != ErrDateRequired {
		t.Errorf("Expected ErrDateRequired, got: %v", err)
	}

	// 3. Missing description
	noDescTx := &TransactionRowProto{
		DateId:      20260115,
		Description: "   ",
		Columns:     map[int32]int64{1930: 100, 2440: -100},
	}
	if err := ValidateTransaction(noDescTx, false); err != ErrDescriptionRequired {
		t.Errorf("Expected ErrDescriptionRequired, got: %v", err)
	}

	// 4. Unbalanced columns
	unbalTx := &TransactionRowProto{
		DateId:      20260115,
		Description: "Unbalanced",
		Columns:     map[int32]int64{1930: 100, 2440: -50},
	}
	if err := ValidateTransaction(unbalTx, false); err != ErrNotBalanced {
		t.Errorf("Expected ErrNotBalanced, got: %v", err)
	}

	// 5. Less than 2 non-zero splits
	singleColTx := &TransactionRowProto{
		DateId:      20260115,
		Description: "Single",
		Columns:     map[int32]int64{1930: 0, 2440: 0},
	}
	if err := ValidateTransaction(singleColTx, false); err != ErrMinRowsRequired {
		t.Errorf("Expected ErrMinRowsRequired, got: %v", err)
	}

	// 6. Valid initial balance (date_id = 0 allowed)
	validIB := &TransactionRowProto{
		DateId:  0,
		Columns: map[int32]int64{1930: 5000, 2081: -5000},
	}
	if err := ValidateTransaction(validIB, true); err != nil {
		t.Errorf("Expected valid IB to pass, got: %v", err)
	}
	if validIB.Description != "Ingående balans" {
		t.Errorf("Expected default description 'Ingående balans', got '%s'", validIB.Description)
	}
}
