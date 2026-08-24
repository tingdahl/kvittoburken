package accounting

import (
	"context"
	"log/slog"
	"time"

	"bokforing/companies"
	"bokforing/docstore"
	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

const InitialBalanceTransactionID int32 = 0

type AccountingClient struct {
	docstore.Document
	data      AccountingProto
	companyId string
}

func (a *AccountingClient) ReadFromProto(data []byte) error {
	return proto.Unmarshal(data, &a.data)
}

// CreateAccountingClient initializes the Accounting document for a given company ID.
func CreateAccountingClient(ctx context.Context, companyId string) (*AccountingClient, error) {
	var accounting AccountingClient
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for accounting", "error", err)
		return nil, err
	}
	accounting.Storage = client
	accounting.BucketName = storage.BucketName
	accounting.ObjectName = companies.AccountingObjectName(companyId)
	accounting.Handler = &accounting
	accounting.ProtoMsg = &accounting.data
	accounting.companyId = companyId
	_ = accounting.UpdateFromStorage()

	return &accounting, nil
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

			doc.Accounts = append(doc.Accounts, &AccountProto{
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
	return savedSettings, nil
}
