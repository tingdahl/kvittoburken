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

	accounts, err := CreateAccounts(context.Background(), compID)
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
