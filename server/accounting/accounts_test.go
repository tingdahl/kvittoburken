package accounting

import (
	"context"
	"testing"
)

func TestResetToDefault(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	compID := "test-company"

	accounting, err := CreateAccountingClient(context.Background(), compID)
	if err != nil {
		t.Fatalf("CreateAccountingClient failed: %v", err)
	}

	// --- 1. Test ResetToDefault for Incorporated Company (Aktiebolag / AB) ---
	err = accounting.ResetToDefault(context.Background(), true)
	if err != nil {
		t.Fatalf("ResetToDefault(incorporated=true) failed: %v", err)
	}

	accs := accounting.GetAccounts()
	if len(accs) == 0 {
		t.Fatal("Expected accounts list to be populated, but it was empty")
	}

	for _, acc := range accs {
		if !acc.StandardAccount {
			t.Errorf("Expected BAS account %d (%s) to have StandardAccount=true", acc.Number, acc.Name)
		}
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
	err = accounting.ResetToDefault(context.Background(), false)
	if err != nil {
		t.Fatalf("ResetToDefault(incorporated=false) failed: %v", err)
	}

	accs = accounting.GetAccounts()
	if len(accs) == 0 {
		t.Fatal("Expected accounts list to be populated, but it was empty")
	}

	for _, acc := range accs {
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

	accounting, err := CreateAccountingClient(ctx, compID)
	if err != nil {
		t.Fatalf("CreateAccountingClient failed: %v", err)
	}
	err = accounting.ResetToDefault(ctx, true)
	if err != nil {
		t.Fatalf("ResetToDefault failed: %v", err)
	}

	// 1. Cannot delete non-existent account
	err = accounting.DeleteAccount(ctx, 99999)
	if err != ErrAccountNotFound {
		t.Errorf("Expected ErrAccountNotFound, got %v", err)
	}

	// 2. Cannot delete standard account (e.g. 1930)
	err = accounting.DeleteAccount(ctx, 1930)
	if err != ErrCannotDeleteStandardAccount {
		t.Errorf("Expected ErrCannotDeleteStandardAccount, got %v", err)
	}

	// 3. Add custom account without transactions -> Delete should succeed
	customAcc1 := NewAccount(1999, "Custom Bank", "My extra bank account")
	err = accounting.SetAccount(ctx, customAcc1)
	if err != nil {
		t.Fatalf("SetAccount failed: %v", err)
	}

	err = accounting.DeleteAccount(ctx, 1999)
	if err != nil {
		t.Errorf("DeleteAccount for custom account failed: %v", err)
	}

	// Verify it was deleted
	for _, acc := range accounting.GetAccounts() {
		if acc.Number == 1999 {
			t.Errorf("Account 1999 was not removed from accounts list")
		}
	}

	// 4. Add custom account WITH a transaction referencing it -> Delete should fail
	customAcc2 := NewAccount(1998, "Custom Expense", "My custom expense")
	err = accounting.SetAccount(ctx, customAcc2)
	if err != nil {
		t.Fatalf("SetAccount failed: %v", err)
	}

	row1 := &TransactionRowProto{
		DateId:      20260115,
		Description: "Test using custom account",
		Columns:     map[int32]int64{1930: 500, 1998: -500},
	}
	_, err = accounting.AddTransactionRows(ctx, []*TransactionRowProto{row1}, "user-1")
	if err != nil {
		t.Fatalf("AddTransactionRows failed: %v", err)
	}

	err = accounting.DeleteAccount(ctx, 1998)
	if err != ErrAccountHasTransactions {
		t.Errorf("Expected ErrAccountHasTransactions, got %v", err)
	}

	// 5. Add custom account WITH an initial balance referencing it -> Delete should fail
	customAcc3 := NewAccount(1997, "Custom Asset", "My custom asset")
	err = accounting.SetAccount(ctx, customAcc3)
	if err != nil {
		t.Fatalf("SetAccount failed: %v", err)
	}

	initBal := &TransactionRowProto{
		DateId:      0,
		Description: "Initial Balance with custom",
		Columns:     map[int32]int64{1930: 1000, 1997: -1000},
	}
	_, err = accounting.SetInitialBalance(ctx, initBal, "user-1")
	if err != nil {
		t.Fatalf("SetInitialBalance failed: %v", err)
	}

	err = accounting.DeleteAccount(ctx, 1997)
	if err != ErrAccountHasTransactions {
		t.Errorf("Expected ErrAccountHasTransactions for initial balance, got %v", err)
	}
}

func TestSyncCompanyType(t *testing.T) {
	mockStore := newMockStorageClient()
	setupAPIEnv(mockStore)

	ctx := context.Background()
	compID := "test-sync-company-type"

	acc, err := CreateAccountingClient(ctx, compID)
	if err != nil {
		t.Fatalf("CreateAccountingClient failed: %v", err)
	}

	// Start as Sole Proprietor (Enskild Firma)
	if err := acc.ResetToDefault(ctx, false); err != nil {
		t.Fatalf("ResetToDefault(false) failed: %v", err)
	}

	// Record a transaction using EF-only account 2018
	_, err = acc.AddTransactionRows(ctx, []*TransactionRowProto{
		{
			DateId:      20260110,
			Description: "Egen insättning",
			Columns:     map[int32]int64{1930: 100000, 2018: -100000},
		},
	}, "user-1")
	if err != nil {
		t.Fatalf("AddTransactionRows failed: %v", err)
	}

	// Switch to Incorporated (AB)
	if err := acc.SyncCompanyType(ctx, true); err != nil {
		t.Fatalf("SyncCompanyType(true) failed: %v", err)
	}

	byNum := make(map[int32]*AccountProto)
	for _, a := range acc.GetAccounts() {
		byNum[a.Number] = a
	}

	// AB-only accounts should now be enabled with BAS names
	for _, num := range []int32{2081, 2091} {
		a := byNum[num]
		if a == nil || a.Disabled {
			t.Errorf("Expected AB account %d to be enabled after switch, got %+v", num, a)
		}
		if a != nil && a.Name == "" {
			t.Errorf("Expected AB account %d to have a non-empty BAS name", num)
		}
	}

	// Unused EF-only accounts (e.g. 2010) should be disabled
	if a := byNum[2010]; a == nil || !a.Disabled {
		t.Errorf("Expected unused EF account 2010 to be disabled after switch, got %+v", a)
	}

	// Used EF-only account (2018) must remain enabled
	if a := byNum[2018]; a == nil || a.Disabled {
		t.Errorf("Expected used EF account 2018 to remain enabled after switch, got %+v", a)
	}
}
