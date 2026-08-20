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

func TestAddTransactionRow(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctx := context.Background()
	compID := "company-unit-test"
	txs := CreateTransactions(ctx, compID)

	// 1. Add first transaction for 2026
	row1 := &TransactionRowProto{
		DateId:      20260115,
		Description: "First Entry",
		Columns:     map[int32]int64{1930: 1000, 2440: -1000},
	}
	res1, err := txs.AddTransactionRow(ctx, row1, "user-1")
	if err != nil {
		t.Fatalf("Failed to add first transaction: %v", err)
	}
	if res1.TransactionId != 20260001 {
		t.Errorf("Expected TransactionId 20260001, got %d", res1.TransactionId)
	}
	if string(res1.CreatedBy) != "user-1" {
		t.Errorf("Expected CreatedBy 'user-1', got '%s'", string(res1.CreatedBy))
	}
	if res1.CreatedAtUnixMs == 0 {
		t.Errorf("Expected non-zero CreatedAtUnixMs")
	}

	// 2. Add second transaction for 2026
	row2 := &TransactionRowProto{
		DateId:      20260220,
		Description: "Second Entry",
		Columns:     map[int32]int64{1930: -500, 5010: 500},
	}
	res2, err := txs.AddTransactionRow(ctx, row2, "user-2")
	if err != nil {
		t.Fatalf("Failed to add second transaction: %v", err)
	}
	if res2.TransactionId != 20260002 {
		t.Errorf("Expected TransactionId 20260002, got %d", res2.TransactionId)
	}

	// 3. Add transaction for 2025 (should start at 20250001)
	row3 := &TransactionRowProto{
		DateId:      20251210,
		Description: "Previous Year Entry",
		Columns:     map[int32]int64{1930: 200, 2440: -200},
	}
	res3, err := txs.AddTransactionRow(ctx, row3, "user-1")
	if err != nil {
		t.Fatalf("Failed to add previous year transaction: %v", err)
	}
	if res3.TransactionId != 20250001 {
		t.Errorf("Expected TransactionId 20250001, got %d", res3.TransactionId)
	}

	// Verify all rows stored in order
	all := txs.GetAll()
	if len(all) != 3 {
		t.Fatalf("Expected 3 transactions in table, got %d", len(all))
	}
	if all[0].TransactionId != 20260001 || all[1].TransactionId != 20260002 || all[2].TransactionId != 20250001 {
		t.Errorf("Unexpected transaction order: %v, %v, %v", all[0].TransactionId, all[1].TransactionId, all[2].TransactionId)
	}
}

