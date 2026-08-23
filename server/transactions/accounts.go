package transactions

import (
	"bokforing/companies"
	"bokforing/docstore"
	"bokforing/storage"
	"context"
	"log/slog"
	"time"

	"google.golang.org/protobuf/proto"
)

type AccountsClient struct {
	docstore.Document
	AccountsProto AccountsTableProto
	companyId     string
}

type Account struct {
	rowProto *AccountProto
}

func NewAccount(number int32, name string, description string) *Account {
	now := time.Now().UnixMilli()
	return &Account{
		rowProto: &AccountProto{
			Number:          number,
			Name:            name,
			Description:     description,
			StandardAccount: false,
			CreatedAtUnixMs: now,
			UpdatedAtUnixMs: now,
		},
	}
}

func AccountFromProto(p *AccountProto) *Account {
	return &Account{rowProto: p}
}

func (acc *Account) GetProto() *AccountProto {
	return acc.rowProto
}

func (a *AccountsClient) ReadFromProto(data []byte) error {
	return proto.Unmarshal(data, &a.AccountsProto)
}

// CreateAccounts initializes Accounts for a given company ID.
func CreateAccounts(ctx context.Context, companyId string) (*AccountsClient, error) {
	return CreateAccountsClient(ctx, companyId)
}

// CreateAccountsClient initializes Accounts for a given company ID.
func CreateAccountsClient(ctx context.Context, companyId string) (*AccountsClient, error) {
	var accounts AccountsClient
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for accounts", "error", err)
	}
	accounts.Storage = client
	accounts.BucketName = storage.BucketName
	accounts.ObjectName = companies.AccountsObjectName(companyId)
	accounts.Handler = &accounts
	accounts.ProtoMsg = &accounts.AccountsProto
	accounts.companyId = companyId
	_ = accounts.UpdateFromStorage()

	return &accounts, nil
}

// ResetToDefault clears existing accounts and populates the default Swedish BAS kontoplan.
// Disables accounts according to incorporated eligibility.
func (a *AccountsClient) ResetToDefault(ctx context.Context, incorporated bool) error {
	return a.Update(ctx, func(msg proto.Message) error {
		accountsTable := msg.(*AccountsTableProto)
		accountsTable.Accounts = nil // Overwrite all existing accounts
		now := time.Now().UnixMilli()

		for _, tpl := range BASKontoplan {
			disabled := false
			if incorporated {
				// If company is incorporated (AB), disable accounts not eligible for AB
				if !tpl.Incorporated {
					disabled = true
				}
			} else {
				// If company is not incorporated (Sole Proprietor / Enskild Firma), disable accounts not eligible for sole proprietor
				if !tpl.SoleProprietor {
					disabled = true
				}
			}

			accountsTable.Accounts = append(accountsTable.Accounts, &AccountProto{
				Number:          tpl.Number,
				Name:            tpl.Name,
				Description:     tpl.Description,
				Disabled:        disabled,
				StandardAccount: true,
				CreatedAtUnixMs: now,
				UpdatedAtUnixMs: now,
			})
		}
		return nil
	})
}

// Adds or updates an account in the General Ledger. If the account number
// already exists, it will be updated. If it does not exist, it will be added.
func (a *AccountsClient) SetAccount(ctx context.Context, account *Account) error {
	return a.Update(ctx, func(msg proto.Message) error {
		accountsTable := msg.(*AccountsTableProto)
		for i, existingAccount := range accountsTable.Accounts {
			if existingAccount.Number == account.rowProto.Number {
				// Preserve StandardAccount flag from existing account if not explicitly set
				if existingAccount.StandardAccount && !account.rowProto.StandardAccount {
					account.rowProto.StandardAccount = true
				}
				accountsTable.Accounts[i] = account.rowProto
				return nil
			}
		}

		accountsTable.Accounts = append(accountsTable.Accounts, account.rowProto)
		return nil
	})
}

func (a *AccountsClient) SetAccountDisabled(ctx context.Context, accountNumber int32, disabled bool) error {
	return a.Update(ctx, func(msg proto.Message) error {
		accountsTable := msg.(*AccountsTableProto)
		for i, existingAccount := range accountsTable.Accounts {
			if existingAccount.Number == accountNumber {
				accountsTable.Accounts[i].Disabled = disabled
				return nil
			}
		}
		return nil
	})
}

// DeleteAccount removes an account by account number.
// An account cannot be deleted if:
// 1. It does not exist (ErrAccountNotFound).
// 2. It is a standard account part of the BASKontoplan (ErrCannotDeleteStandardAccount).
// 3. Any transaction or initial balance refers to it (ErrAccountHasTransactions).
func (a *AccountsClient) DeleteAccount(ctx context.Context, accountNumber int32, txClient ...*Transactions) error {
	var txs *Transactions
	if len(txClient) > 0 && txClient[0] != nil {
		txs = txClient[0]
	} else if a.companyId != "" {
		txs = CreateTransactionsClient(ctx, a.companyId)
	}

	if txs != nil {
		if hasTransactionsReferencingAccount(txs, accountNumber) {
			return ErrAccountHasTransactions
		}
	}

	return a.Update(ctx, func(msg proto.Message) error {
		accountsTable := msg.(*AccountsTableProto)

		targetIndex := -1
		var targetAccount *AccountProto
		for i, acc := range accountsTable.Accounts {
			if acc.Number == accountNumber {
				targetIndex = i
				targetAccount = acc
				break
			}
		}

		if targetIndex == -1 || targetAccount == nil {
			return ErrAccountNotFound
		}

		if targetAccount.StandardAccount {
			return ErrCannotDeleteStandardAccount
		}

		// Remove account from slice
		accountsTable.Accounts = append(accountsTable.Accounts[:targetIndex], accountsTable.Accounts[targetIndex+1:]...)
		return nil
	})
}

// hasTransactionsReferencingAccount checks if any transaction or initial balance references the given account number.
func hasTransactionsReferencingAccount(txClient *Transactions, accountNumber int32) bool {
	for _, row := range txClient.GetAll() {
		if val, exists := row.Columns[accountNumber]; exists && val != 0 {
			return true
		}
	}
	if initBal := txClient.GetInitialBalance(); initBal != nil {
		if val, exists := initBal.Columns[accountNumber]; exists && val != 0 {
			return true
		}
	}
	return false
}
