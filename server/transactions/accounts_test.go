package transactions

import (
	"bokforing/companies"
	"context"
	"testing"
)

func TestResetToDefault(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "test-company"
	mockStore.data[companies.AccountsObjectName(compID)] = []byte{}
	mockStore.revisions[companies.AccountsObjectName(compID)] = ""

	accounts, err := CreateAccountsClient(context.Background(), compID)
	if err != nil {
		t.Fatalf("CreateAccounts failed: %v", err)
	}

	// --- 1. Test ResetToDefault for Incorporated Company (Aktiebolag / AB) ---
	err = accounts.ResetToDefault(context.Background(), true)
	if err != nil {
		t.Fatalf("ResetToDefault(incorporated=true) failed: %v", err)
	}

	// Verify that the accounts were populated
	if len(accounts.AccountsProto.Accounts) == 0 {
		t.Fatal("Expected accounts list to be populated, but it was empty")
	}

	// Verify that all accounts are populated with correct properties
	// AB specific accounts (e.g., 2081, 7210, 2510, 8910) should NOT be disabled.
	// Sole proprietor specific accounts (e.g., 2013, 2017) should be disabled.
	for _, acc := range accounts.AccountsProto.Accounts {
		if acc.Number == 2081 || acc.Number == 7210 || acc.Number == 2510 || acc.Number == 8910 {
			if acc.Disabled {
				t.Errorf("Expected AB account %d (%s) to be enabled, but it was disabled", acc.Number, acc.Name)
			}
		}
		if acc.Number == 2013 || acc.Number == 2017 {
			if !acc.Disabled {
				t.Errorf("Expected sole proprietor account %d (%s) to be disabled for AB, but it was enabled", acc.Number, acc.Name)
			}
		}
	}

	// --- 2. Test ResetToDefault for Sole Proprietor (Enskild Firma) ---
	err = accounts.ResetToDefault(context.Background(), false)
	if err != nil {
		t.Fatalf("ResetToDefault(incorporated=false) failed: %v", err)
	}

	// Verify that the accounts were populated
	if len(accounts.AccountsProto.Accounts) == 0 {
		t.Fatal("Expected accounts list to be populated, but it was empty")
	}

	// Verify that all accounts are populated with correct properties
	// AB specific accounts (e.g., 2081, 7210, 2510, 8910) should be disabled.
	// Sole proprietor specific accounts (e.g., 2013, 2017) should NOT be disabled.
	for _, acc := range accounts.AccountsProto.Accounts {
		if !acc.StandardAccount {
			t.Errorf("Expected BAS account %d (%s) to have StandardAccount=true", acc.Number, acc.Name)
		}
		if acc.Number == 2081 || acc.Number == 7210 || acc.Number == 2510 || acc.Number == 8910 {
			if !acc.Disabled {
				t.Errorf("Expected AB account %d (%s) to be disabled for sole proprietor, but it was enabled", acc.Number, acc.Name)
			}
		}
		if acc.Number == 2013 || acc.Number == 2017 {
			if acc.Disabled {
				t.Errorf("Expected sole proprietor account %d (%s) to be enabled, but it was disabled", acc.Number, acc.Name)
			}
		}
	}
}

func TestDeleteAccount(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctx := context.Background()
	compID := "test-delete-account-comp"
	mockStore.data[companies.AccountsObjectName(compID)] = []byte{}
	mockStore.revisions[companies.AccountsObjectName(compID)] = ""
	mockStore.data[companies.TransactionsObjectName(compID)] = []byte{}
	mockStore.revisions[companies.TransactionsObjectName(compID)] = ""

	accounts, err := CreateAccountsClient(ctx, compID)
	if err != nil {
		t.Fatalf("CreateAccounts failed: %v", err)
	}
	err = accounts.ResetToDefault(ctx, true)
	if err != nil {
		t.Fatalf("ResetToDefault failed: %v", err)
	}

	txs := CreateTransactionsClient(ctx, compID)

	// 1. Cannot delete non-existent account
	err = accounts.DeleteAccount(ctx, 99999, txs)
	if err != ErrAccountNotFound {
		t.Errorf("Expected ErrAccountNotFound, got %v", err)
	}

	// 2. Cannot delete standard account (e.g. 1930)
	err = accounts.DeleteAccount(ctx, 1930, txs)
	if err != ErrCannotDeleteStandardAccount {
		t.Errorf("Expected ErrCannotDeleteStandardAccount, got %v", err)
	}

	// 3. Add custom account without transactions -> Delete should succeed
	customAcc1 := NewAccount(1999, "Custom Bank", "My extra bank account")
	err = accounts.SetAccount(ctx, customAcc1)
	if err != nil {
		t.Fatalf("SetAccount failed: %v", err)
	}

	err = accounts.DeleteAccount(ctx, 1999, txs)
	if err != nil {
		t.Errorf("DeleteAccount for custom account failed: %v", err)
	}

	// Verify it was deleted
	for _, acc := range accounts.AccountsProto.Accounts {
		if acc.Number == 1999 {
			t.Errorf("Account 1999 was not removed from accounts list")
		}
	}

	// 4. Add custom account WITH a transaction referencing it -> Delete should fail
	customAcc2 := NewAccount(1998, "Custom Expense", "My custom expense")
	err = accounts.SetAccount(ctx, customAcc2)
	if err != nil {
		t.Fatalf("SetAccount failed: %v", err)
	}

	row1 := &TransactionRowProto{
		DateId:      20260115,
		Description: "Test using custom account",
		Columns:     map[int32]int64{1930: 500, 1998: -500},
	}
	_, err = txs.AddTransactionRows(ctx, []*TransactionRowProto{row1}, "user-1")
	if err != nil {
		t.Fatalf("AddTransactionRows failed: %v", err)
	}

	err = accounts.DeleteAccount(ctx, 1998, txs)
	if err != ErrAccountHasTransactions {
		t.Errorf("Expected ErrAccountHasTransactions, got %v", err)
	}

	// 5. Add custom account WITH an initial balance referencing it -> Delete should fail
	customAcc3 := NewAccount(1997, "Custom Asset", "My custom asset")
	err = accounts.SetAccount(ctx, customAcc3)
	if err != nil {
		t.Fatalf("SetAccount failed: %v", err)
	}

	initBal := &TransactionRowProto{
		DateId:      0,
		Description: "Initial Balance with custom",
		Columns:     map[int32]int64{1930: 1000, 1997: -1000},
	}
	_, err = txs.SetInitialBalance(ctx, initBal, "user-1")
	if err != nil {
		t.Fatalf("SetInitialBalance failed: %v", err)
	}

	err = accounts.DeleteAccount(ctx, 1997, txs)
	if err != ErrAccountHasTransactions {
		t.Errorf("Expected ErrAccountHasTransactions for initial balance, got %v", err)
	}
}
