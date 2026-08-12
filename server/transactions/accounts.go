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

type Accounts struct {
	docstore.Document
	AccountsProto AccountsTableProto
}

type Account struct {
	rowProto *AccountProto
}

func (a *Accounts) ReadFromProto(data []byte) error {
	return proto.Unmarshal(data, &a.AccountsProto)
}

// CreateAccounts initializes Accounts for a given company ID.
func CreateAccounts(ctx context.Context, companyId string) (*Accounts, error) {
	var accounts Accounts
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for accounts", "error", err)
	}
	accounts.Storage = client
	accounts.BucketName = storage.BucketName
	accounts.ObjectName = companies.AccountsObjectName(companyId)
	accounts.Handler = &accounts
	accounts.ProtoMsg = &accounts.AccountsProto
	_ = accounts.UpdateFromStorage()

	return &accounts, nil
}

// ResetToDefault clears existing accounts and populates the default Swedish BAS kontoplan.
// Disables accounts according to incorporated eligibility.
func (a *Accounts) ResetToDefault(ctx context.Context, incorporated bool) error {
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
				CreatedAtUnixMs: now,
				UpdatedAtUnixMs: now,
			})
		}
		return nil
	})
}

// Adds or updates an account in the General Ledger. If the account number
// already exists, it will be updated. If it does not exist, it will be added.
func (a *Accounts) SetAccount(ctx context.Context, account *Account) error {
	return a.Update(ctx, func(msg proto.Message) error {
		for i, existingAccount := range a.AccountsProto.Accounts {
			if existingAccount.Number == account.rowProto.Number {
				a.AccountsProto.Accounts[i] = account.rowProto
				return nil
			}
		}

		a.AccountsProto.Accounts = append(a.AccountsProto.Accounts, account.rowProto)
		return nil
	})
}

func (a *Accounts) SetAccountDisabled(ctx context.Context, accountNumber int32, disabled bool) error {
	return a.Update(ctx, func(msg proto.Message) error {
		for i, existingAccount := range a.AccountsProto.Accounts {
			if existingAccount.Number == accountNumber {
				a.AccountsProto.Accounts[i].Disabled = disabled
				return nil
			}
		}
		return nil
	})
}
