package accounting

import (
	"context"
	"strconv"
	"time"

	"bokforing/audit"
	"bokforing/i18n"

	"google.golang.org/protobuf/proto"
)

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

// IsStandardAccount checks whether an account number belongs to the standard BAS kontoplan.
func IsStandardAccount(accountNumber int32) bool {
	for _, tpl := range BASKontoplan {
		if tpl.Number == accountNumber {
			return true
		}
	}
	return false
}

// GetAccounts returns all accounts in the general ledger, merging company overrides with the standard BAS kontoplan.
func (a *AccountingClient) GetAccounts() []*AccountProto {
	a.Rwlock.RLock()
	defer a.Rwlock.RUnlock()

	overrideMap := make(map[int32]*AccountProto)
	for _, acc := range a.data.Accounts {
		overrideMap[acc.Number] = acc
	}

	var accounts []*AccountProto
	seen := make(map[int32]bool)

	for _, tpl := range BASKontoplan {
		seen[tpl.Number] = true
		if override, exists := overrideMap[tpl.Number]; exists {
			name := override.Name
			if name == "" {
				name = tpl.Name
			}
			desc := override.Description
			if desc == "" {
				desc = tpl.Description
			}
			accounts = append(accounts, &AccountProto{
				Number:          tpl.Number,
				Name:            name,
				Description:     desc,
				Disabled:        override.Disabled,
				StandardAccount: true,
				CreatedAtUnixMs: override.CreatedAtUnixMs,
				UpdatedAtUnixMs: override.UpdatedAtUnixMs,
				CreatedBy:       override.CreatedBy,
				ModifiedBy:      override.ModifiedBy,
			})
		} else {
			accounts = append(accounts, &AccountProto{
				Number:          tpl.Number,
				Name:            tpl.Name,
				Description:     tpl.Description,
				Disabled:        false,
				StandardAccount: true,
			})
		}
	}

	// Include custom accounts (not in BASKontoplan)
	for _, acc := range a.data.Accounts {
		if !seen[acc.Number] {
			accounts = append(accounts, proto.Clone(acc).(*AccountProto))
		}
	}

	return accounts
}

// GetAccountByNumber retrieves an account by its number, falling back to standard BAS defaults.
func (a *AccountingClient) GetAccountByNumber(accountNumber int32) *AccountProto {
	a.Rwlock.RLock()
	defer a.Rwlock.RUnlock()

	for _, acc := range a.data.Accounts {
		if acc.Number == accountNumber {
			clone := proto.Clone(acc).(*AccountProto)
			if clone.StandardAccount {
				for _, tpl := range BASKontoplan {
					if tpl.Number == accountNumber {
						if clone.Name == "" {
							clone.Name = tpl.Name
						}
						if clone.Description == "" {
							clone.Description = tpl.Description
						}
						break
					}
				}
			}
			return clone
		}
	}

	// Check if in standard BAS
	for _, tpl := range BASKontoplan {
		if tpl.Number == accountNumber {
			return &AccountProto{
				Number:          tpl.Number,
				Name:            tpl.Name,
				Description:     tpl.Description,
				Disabled:        false,
				StandardAccount: true,
			}
		}
	}

	return nil
}

// SetAccount adds or updates an account in the general ledger.
func (a *AccountingClient) SetAccount(ctx context.Context, account *Account, userId ...string) error {
	now := time.Now().UnixMilli()
	var uid string
	if len(userId) > 0 {
		uid = userId[0]
	}

	err := a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		for i, existing := range doc.Accounts {
			if existing.Number == account.rowProto.Number {
				if existing.StandardAccount && !account.rowProto.StandardAccount {
					account.rowProto.StandardAccount = true
				}
				account.rowProto.CreatedAtUnixMs = existing.CreatedAtUnixMs
				account.rowProto.CreatedBy = existing.CreatedBy
				account.rowProto.UpdatedAtUnixMs = now
				if uid != "" {
					account.rowProto.ModifiedBy = []byte(uid)
				}
				doc.Accounts[i] = account.rowProto
				return nil
			}
		}

		if account.rowProto.CreatedAtUnixMs == 0 {
			account.rowProto.CreatedAtUnixMs = now
		}
		account.rowProto.UpdatedAtUnixMs = now
		if uid != "" {
			if len(account.rowProto.CreatedBy) == 0 {
				account.rowProto.CreatedBy = []byte(uid)
			}
			account.rowProto.ModifiedBy = []byte(uid)
		}

		if IsStandardAccount(account.rowProto.Number) {
			account.rowProto.StandardAccount = true
		}

		doc.Accounts = append(doc.Accounts, account.rowProto)
		return nil
	})
	if err != nil {
		return err
	}

	_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
		Module:       audit.ModuleAccounting,
		Action:       "ACCOUNT_SET",
		HumanSummary: i18n.T(i18n.MsgAuditAccountSet, account.rowProto.Number, account.rowProto.Name),
		TechnicalDetails: map[string]string{
			"account_id": strconv.Itoa(int(account.rowProto.Number)),
			"name":       account.rowProto.Name,
		},
	})

	return nil
}

// SetAccountDisabled sets the disabled status of an account.
func (a *AccountingClient) SetAccountDisabled(ctx context.Context, accountNumber int32, disabled bool) error {
	return a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		for i, existing := range doc.Accounts {
			if existing.Number == accountNumber {
				doc.Accounts[i].Disabled = disabled
				return nil
			}
		}
		if IsStandardAccount(accountNumber) {
			now := time.Now().UnixMilli()
			doc.Accounts = append(doc.Accounts, &AccountProto{
				Number:          accountNumber,
				Disabled:        disabled,
				StandardAccount: true,
				CreatedAtUnixMs: now,
				UpdatedAtUnixMs: now,
			})
			return nil
		}
		return ErrAccountNotFound
	})
}

// DeleteAccount deletes an account by account number.
// An account cannot be deleted if:
// 1. It does not exist (ErrAccountNotFound).
// 2. It is a standard BAS account (ErrCannotDeleteStandardAccount).
// 3. It is referenced by any transaction or initial balance (ErrAccountHasTransactions).
func (a *AccountingClient) DeleteAccount(ctx context.Context, accountNumber int32) error {
	err := a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)

		if IsStandardAccount(accountNumber) {
			return ErrCannotDeleteStandardAccount
		}

		targetIndex := -1
		var targetAccount *AccountProto
		for i, acc := range doc.Accounts {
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

		// Check if referenced in transactions
		for _, tx := range doc.Transactions {
			if val, exists := tx.Columns[accountNumber]; exists && val != 0 {
				return ErrAccountHasTransactions
			}
		}

		// Check if referenced in initial balance
		if doc.InitialBalance != nil {
			if val, exists := doc.InitialBalance.Columns[accountNumber]; exists && val != 0 {
				return ErrAccountHasTransactions
			}
		}

		doc.Accounts = append(doc.Accounts[:targetIndex], doc.Accounts[targetIndex+1:]...)
		return nil
	})
	if err != nil {
		return err
	}

	_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
		Module:       audit.ModuleAccounting,
		Action:       "ACCOUNT_DELETE",
		HumanSummary: i18n.T(i18n.MsgAuditAccountDelete, accountNumber),
		TechnicalDetails: map[string]string{
			"account_id": strconv.Itoa(int(accountNumber)),
		},
	})

	return nil
}
