package accounting

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"bokforing/audit"
	"bokforing/common"
	"bokforing/i18n"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/docstore"

	"google.golang.org/protobuf/proto"
)

const InitialBalanceTransactionID int32 = 0
const SchemaMinor int32 = 0

func AccountingObjectName(companyId string) string {
	return fmt.Sprintf("%s/accounting.v1.pb.zst", common.CompanyPathPrefix(companyId))
}

type AccountingClient struct {
	docstore.Document
	data      AccountingProto
	companyId string
}

func (a *AccountingClient) ReadFromProto(data []byte) error {
	proto.Reset(&a.data)
	if data == nil {
		return nil
	}
	return proto.Unmarshal(data, &a.data)
}

func (a *AccountingClient) GetSchemaMinorVersion() int32 {
	return a.data.SchemaMinorVersion
}

func (a *AccountingClient) StampVersion(msg proto.Message, schemaMinor int32, commit string) {
	doc := msg.(*AccountingProto)
	doc.SchemaMinorVersion = schemaMinor
	doc.LastModifiedByCommit = commit
}

func (a *AccountingClient) GetDocument() *docstore.Document {
	return &a.Document
}

// CreateAccountingClient initializes the Accounting document for a given company ID.
func CreateAccountingClient(ctx context.Context, companyId string) (*AccountingClient, error) {
	var acc AccountingClient
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for accounting", "error", err)
		return nil, err
	}
	acc.Storage = client
	acc.ObjectName = AccountingObjectName(companyId)
	acc.Client = &acc
	acc.SupportedSchemaMinor = SchemaMinor
	acc.ProtoMsg = &acc.data
	acc.companyId = companyId
	_ = acc.UpdateFromStorage()

	return &acc, nil
}

// GetAccountingClient returns the AccountingClient for a given company ID.
func GetAccountingClient(ctx context.Context, companyId string) (*AccountingClient, error) {
	return CreateAccountingClient(ctx, companyId)
}

// ResetToDefault clears all accounts and transactions, populating the default Swedish BAS kontoplan.
func (a *AccountingClient) ResetToDefault(ctx context.Context, incorporated bool) error {
	return a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		doc.Accounts = nil
		doc.Transactions = nil
		doc.InitialBalance = nil
		doc.Settings = nil

		now := time.Now().UnixMilli()

		for _, tpl := range BASKontoplan {
			disabled := false
			if incorporated {
				if !tpl.Incorporated {
					disabled = true
				}
			} else {
				if !tpl.SoleProprietor {
					disabled = true
				}
			}

			if disabled {
				doc.Accounts = append(doc.Accounts, &AccountProto{
					Number:          tpl.Number,
					Disabled:        true,
					StandardAccount: true,
					CreatedAtUnixMs: now,
					UpdatedAtUnixMs: now,
				})
			}
		}
		return nil
	})
}

// SyncCompanyType updates the enabled/disabled state of standard BAS accounts
// when a company switches between Incorporated (AB) and Sole Proprietor (EF),
// without overwriting custom names/descriptions or disabling accounts already used in transactions.
func (a *AccountingClient) SyncCompanyType(ctx context.Context, incorporated bool) error {
	return a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		now := time.Now().UnixMilli()

		usedAccounts := make(map[int32]bool)
		for _, tx := range doc.Transactions {
			for accNum, val := range tx.Columns {
				if val != 0 {
					usedAccounts[accNum] = true
				}
			}
		}
		if doc.InitialBalance != nil {
			for accNum, val := range doc.InitialBalance.Columns {
				if val != 0 {
					usedAccounts[accNum] = true
				}
			}
		}

		existingByNum := make(map[int32]*AccountProto, len(doc.Accounts))
		for _, acc := range doc.Accounts {
			existingByNum[acc.Number] = acc
		}

		for _, tpl := range BASKontoplan {
			shouldBeEnabled := tpl.SoleProprietor
			if incorporated {
				shouldBeEnabled = tpl.Incorporated
			}

			existing, exists := existingByNum[tpl.Number]
			if shouldBeEnabled {
				if exists && existing.Disabled && existing.StandardAccount {
					existing.Disabled = false
					existing.UpdatedAtUnixMs = now
				}
			} else if usedAccounts[tpl.Number] {
				if exists && existing.Disabled {
					existing.Disabled = false
					existing.UpdatedAtUnixMs = now
				}
			} else {
				if exists {
					if existing.StandardAccount && !existing.Disabled {
						existing.Disabled = true
						existing.UpdatedAtUnixMs = now
					}
				} else {
					doc.Accounts = append(doc.Accounts, &AccountProto{
						Number:          tpl.Number,
						Disabled:        true,
						StandardAccount: true,
						CreatedAtUnixMs: now,
						UpdatedAtUnixMs: now,
					})
				}
			}
		}
		return nil
	})
}

// GetSettings returns the current accounting settings.
func (a *AccountingClient) GetSettings() *AccountingSettingsProto {
	return a.data.Settings
}

// UpdateSettings updates the accounting settings document.
func (a *AccountingClient) UpdateSettings(ctx context.Context, settings *AccountingSettingsProto, userId string) (*AccountingSettingsProto, error) {
	var savedSettings *AccountingSettingsProto
	err := a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		now := time.Now().UnixMilli()
		if doc.Settings == nil {
			doc.Settings = &AccountingSettingsProto{
				CreatedAtUnixMs: now,
				CreatedBy:       []byte(userId),
			}
		}
		doc.Settings.UpdatedAtUnixMs = now
		doc.Settings.ModifiedBy = []byte(userId)
		doc.Settings.LockedUntilDateId = settings.LockedUntilDateId
		doc.Settings.CashBasisAccounting = settings.CashBasisAccounting
		savedSettings = proto.Clone(doc.Settings).(*AccountingSettingsProto)
		return nil
	})
	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
		Module:       audit.ModuleAccounting,
		Action:       "SETTINGS_UPDATE",
		HumanSummary: i18n.T(i18n.MsgAuditSettingsUpdate, settings.LockedUntilDateId),
		TechnicalDetails: map[string]string{
			"locked_until_date_id": fmt.Sprintf("%d", settings.LockedUntilDateId),
		},
	})

	return savedSettings, nil
}

// RunMaintenance performs periodic maintenance on this company's accounting ledger.
func (a *AccountingClient) RunMaintenance(ctx context.Context) error {
	return nil
}
