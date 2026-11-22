package accounting

import (
	"context"
	"errors"
	"testing"
)

func setupTestAccountingClient(t *testing.T) *AccountingClient {
	t.Helper()
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)
	client, err := CreateAccountingClient(context.Background(), "100001")
	if err != nil {
		t.Fatalf("CreateAccountingClient failed: %v", err)
	}
	return client
}

func TestImportAccounting_ReplacePeriodAndAppend(t *testing.T) {
	ctx := context.Background()
	client := setupTestAccountingClient(t)

	// Seed 2023 and 2024 transactions
	_, err := client.AddTransactionRows(ctx, []*TransactionRowProto{
		{
			DateId:      20230530,
			Description: "Aktiekapital",
			Columns:     map[int32]int64{1930: 2500000, 2081: -2500000},
		},
		{
			DateId:      20240115,
			Description: "Old 2024 tx",
			Columns:     map[int32]int64{1930: -5000, 6570: 5000},
		},
	}, "user-1")
	if err != nil {
		t.Fatalf("seed failed: %v", err)
	}

	var mutated []int32
	RegisterTransactionMutationListener(func(ctx context.Context, companyId string, oldTxId int32, newTx *TransactionRowProto, accountingDoc *AccountingClient, userId string) error {
		mutated = append(mutated, oldTxId)
		return nil
	})

	// Replace 2024 atomically
	payload := &AccountingProto{
		Accounts: []*AccountProto{
			{Number: 9123, Name: "Custom Import Account"},
		},
		Transactions: []*TransactionRowProto{
			{
				DateId:      20240201,
				Description: "Imported 2024 tx",
				Columns:     map[int32]int64{1930: -10000, 9123: 10000},
			},
		},
	}

	res, err := client.ImportAccounting(ctx, payload, ImportOptions{
		Mode:      ImportModeReplacePeriod,
		StartDate: 20240101,
		EndDate:   20241231,
	}, "user-1")
	if err != nil {
		t.Fatalf("ImportAccounting failed: %v", err)
	}

	if res.CreatedCount != 1 || res.ReplacedCount != 1 || res.AccountsAdded != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}

	// Verify 2023 tx untouched, old 2024 tx cancelled, new 2024 tx added
	txs := client.GetAllTransactions()
	if len(txs) != 4 { // 2023 + old 2024 + cancel 2024 + new 2024
		t.Fatalf("expected 4 transactions (including reversal), got %d", len(txs))
	}
	if len(mutated) != 1 || mutated[0] != 20240001 {
		t.Fatalf("expected mutation listener called for 20240001, got %v", mutated)
	}

	// Append mode should not cancel anything
	appendRes, err := client.ImportAccounting(ctx, &AccountingProto{
		Transactions: []*TransactionRowProto{
			{
				DateId:      20240301,
				Description: "Appended tx",
				Columns:     map[int32]int64{1930: -2000, 6570: 2000},
			},
		},
	}, ImportOptions{Mode: ImportModeAppend}, "user-1")
	if err != nil {
		t.Fatalf("Append ImportAccounting failed: %v", err)
	}
	if appendRes.CreatedCount != 1 || appendRes.ReplacedCount != 0 {
		t.Fatalf("unexpected append result: %+v", appendRes)
	}
	if len(client.GetAllTransactions()) != 5 {
		t.Fatalf("expected 5 transactions after append, got %d", len(client.GetAllTransactions()))
	}
}

func TestImportAccounting_ReplaceAllAndLocks(t *testing.T) {
	ctx := context.Background()
	client := setupTestAccountingClient(t)

	_, err := client.AddTransactionRows(ctx, []*TransactionRowProto{
		{
			DateId:      20240110,
			Description: "Test fiddle tx",
			Columns:     map[int32]int64{1930: -1000, 6570: 1000},
		},
	}, "user-1")
	if err != nil {
		t.Fatalf("seed failed: %v", err)
	}

	// Lock period -> replace_all must be rejected
	_, err = client.UpdateSettings(ctx, &AccountingSettingsProto{LockedUntilDateId: 20240131}, "user-1")
	if err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}

	_, err = client.ImportAccounting(ctx, &AccountingProto{
		Transactions: []*TransactionRowProto{
			{
				DateId:      20240201,
				Description: "Clean tx",
				Columns:     map[int32]int64{1930: -5000, 6570: 5000},
			},
		},
	}, ImportOptions{Mode: ImportModeReplaceAll}, "user-1")
	if !errors.Is(err, ErrDateLocked) {
		t.Fatalf("expected ErrDateLocked, got %v", err)
	}

	// Unlock -> replace_all resets cleanly with #1 numbering and initial balance
	_, err = client.UpdateSettings(ctx, &AccountingSettingsProto{LockedUntilDateId: 0}, "user-1")
	if err != nil {
		t.Fatalf("unlock failed: %v", err)
	}

	res, err := client.ImportAccounting(ctx, &AccountingProto{
		InitialBalance: &TransactionRowProto{
			Columns: map[int32]int64{1930: 2500000, 2081: -2500000},
		},
		Transactions: []*TransactionRowProto{
			{
				DateId:      20240201,
				Description: "Clean tx",
				Columns:     map[int32]int64{1930: -5000, 6570: 5000},
			},
		},
	}, ImportOptions{Mode: ImportModeReplaceAll}, "user-1")
	if err != nil {
		t.Fatalf("replace_all failed: %v", err)
	}
	if res.CreatedCount != 1 || res.ReplacedCount != 1 {
		t.Fatalf("unexpected replace_all result: %+v", res)
	}

	txs := client.GetAllTransactions()
	if len(txs) != 1 || txs[0].TransactionId != 20240001 {
		t.Fatalf("expected 1 clean tx with ID 20240001, got %+v", txs)
	}
	ib := client.GetInitialBalance()
	if ib == nil || ib.Columns[1930] != 2500000 {
		t.Fatalf("expected initial balance set, got %+v", ib)
	}
}
