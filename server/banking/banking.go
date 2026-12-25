package banking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"bokforing/accounting"
	"bokforing/audit"
	"bokforing/common"
	"bokforing/i18n"
	"github.com/tingdahl/goutils/storage"
	"github.com/tingdahl/goutils/storage/docstore"

	"google.golang.org/protobuf/proto"
)

var (
	ErrAccountNotFound                  = errors.New("bank account not found")
	ErrTransactionNotFound              = errors.New("bank transaction not found")
	ErrInvalidCurrency                  = errors.New("bank account currency does not match company currency")
	ErrAccountingAccountAlreadyLinked   = errors.New("accounting account number is already linked to another bank account")
	ErrInvalidReconciliationCardinality = errors.New("reconciliation must be 1:1, 1:N, or N:1")
	ErrReconciliationAmountMismatch     = errors.New("reconciliation amounts do not match")
	ErrMissingAccountingAccount         = errors.New("bank account is not linked to an accounting account")
)

var initOnce sync.Once

// Init registers banking domain listeners with the accounting module.
func Init() {
	initOnce.Do(func() {
		accounting.RegisterTransactionMutationListener(func(ctx context.Context, companyId string, oldTxId int32, newTx *accounting.TransactionRowProto, accountingDoc *accounting.AccountingClient, userId string) error {
			bc, err := CreateBankingClient(ctx, companyId)
			if err != nil {
				return err
			}
			return bc.OnAccountingTransactionUpdated(ctx, oldTxId, newTx, accountingDoc, userId)
		})
	})
}

func init() {
	Init()
}

const SchemaMinor int32 = 1

func BankingCatalogObjectName(companyId string) string {
	return fmt.Sprintf("%s/banking.v1.pb.zst", common.CompanyPathPrefix(companyId))
}

// CalculateImportHash generates a deterministic SHA-256 hash for a bank transaction record.
func CalculateImportHash(accountNumber string, dateId int32, amount int64, balanceAfter int64, text string, swishRef string) string {
	raw := fmt.Sprintf("%s|%d|%d|%d|%s|%s",
		strings.TrimSpace(accountNumber),
		dateId,
		amount,
		balanceAfter,
		strings.TrimSpace(text),
		strings.TrimSpace(swishRef),
	)
	h := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(h[:])
}

type BankingClient struct {
	docstore.Document
	data      BankingProto
	companyId string
}

func (b *BankingClient) ReadFromProto(data []byte) error {
	proto.Reset(&b.data)
	if data == nil {
		return nil
	}
	if err := proto.Unmarshal(data, &b.data); err != nil {
		return err
	}
	b.data.ProtoReflect().SetUnknown(nil)
	return nil
}

func (b *BankingClient) GetSchemaMinorVersion() int32 {
	return b.data.SchemaMinorVersion
}

func (b *BankingClient) StampVersion(msg proto.Message, schemaMinor int32, commit string) {
	doc := msg.(*BankingProto)
	doc.SchemaMinorVersion = schemaMinor
	doc.LastModifiedByCommit = commit
}

func (b *BankingClient) GetDocument() *docstore.Document {
	return &b.Document
}

// CreateBankingClient initializes the Banking document for a given company ID.
func CreateBankingClient(ctx context.Context, companyId string) (*BankingClient, error) {
	var bc BankingClient
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for banking", "error", err)
		return nil, err
	}
	bc.Storage = client
	bc.ObjectName = BankingCatalogObjectName(companyId)
	bc.Client = &bc
	bc.SupportedSchemaMinor = SchemaMinor
	bc.ProtoMsg = &bc.data
	bc.companyId = companyId
	_ = bc.UpdateFromStorage()

	return &bc, nil
}

// GetBankingClient returns the BankingClient for a given company ID.
func GetBankingClient(ctx context.Context, companyId string) (*BankingClient, error) {
	return CreateBankingClient(ctx, companyId)
}

// GetAccounts returns all bank accounts in the company.
func (b *BankingClient) GetAccounts() []*BankAccountProto {
	return b.data.Accounts
}

// GetAccount finds a bank account by its integer account_id.
func (b *BankingClient) GetAccount(accountId int32) *BankAccountProto {
	for _, acc := range b.data.Accounts {
		if acc.AccountId == accountId {
			return acc
		}
	}
	return nil
}

// AddAccount creates a new bank account with currency and chart-of-accounts uniqueness checks.
func (b *BankingClient) AddAccount(ctx context.Context, account *BankAccountProto, companyCurrency string, userId string) (*BankAccountProto, error) {
	if companyCurrency == "" {
		companyCurrency = "SEK"
	}
	if account.Currency == "" {
		account.Currency = companyCurrency
	}
	if !strings.EqualFold(account.Currency, companyCurrency) {
		return nil, ErrInvalidCurrency
	}

	var createdAccount *BankAccountProto
	rawUserId := []byte(userId)

	err := b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)

		// Check chart of accounts uniqueness
		if account.AccountingAccountNumber > 0 {
			for _, existing := range doc.Accounts {
				if existing.AccountingAccountNumber == account.AccountingAccountNumber {
					return ErrAccountingAccountAlreadyLinked
				}
			}
		}

		now := time.Now().UnixMilli()
		account.CreatedAtUnixMs = now
		account.UpdatedAtUnixMs = now
		account.CreatedBy = rawUserId
		account.ModifiedBy = rawUserId

		// Allocate sequential account_id starting from 1
		var maxId int32 = 0
		for _, acc := range doc.Accounts {
			if acc.AccountId > maxId {
				maxId = acc.AccountId
			}
		}
		account.AccountId = maxId + 1

		doc.Accounts = append(doc.Accounts, account)
		createdAccount = account
		return nil
	})

	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
		Module:       audit.ModuleBanking,
		Action:       "BANK_ACCOUNT_CREATE",
		HumanSummary: i18n.T(i18n.MsgAuditBankAccountCreate, createdAccount.AccountName, createdAccount.BankName, createdAccount.AccountNumber),
		TechnicalDetails: map[string]string{
			"account_id":     strconv.Itoa(int(createdAccount.AccountId)),
			"account_number": createdAccount.AccountNumber,
			"currency":       createdAccount.Currency,
		},
	})

	return createdAccount, nil
}

// UpdateAccount updates metadata on an existing bank account.
func (b *BankingClient) UpdateAccount(ctx context.Context, accountId int32, updated *BankAccountProto, companyCurrency string, userId string) (*BankAccountProto, error) {
	if companyCurrency == "" {
		companyCurrency = "SEK"
	}
	if updated.Currency != "" && !strings.EqualFold(updated.Currency, companyCurrency) {
		return nil, ErrInvalidCurrency
	}

	var savedAccount *BankAccountProto
	rawUserId := []byte(userId)

	err := b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)

		var target *BankAccountProto
		for _, acc := range doc.Accounts {
			if acc.AccountId == accountId {
				target = acc
				break
			}
		}
		if target == nil {
			return ErrAccountNotFound
		}

		// Check chart of accounts uniqueness across other accounts
		if updated.AccountingAccountNumber > 0 {
			for _, other := range doc.Accounts {
				if other.AccountId != accountId && other.AccountingAccountNumber == updated.AccountingAccountNumber {
					return ErrAccountingAccountAlreadyLinked
				}
			}
		}

		now := time.Now().UnixMilli()
		target.UpdatedAtUnixMs = now
		target.ModifiedBy = rawUserId

		target.BankName = updated.BankName
		target.AccountName = updated.AccountName
		target.ClearingNumber = updated.ClearingNumber
		target.AccountNumber = updated.AccountNumber
		target.Iban = updated.Iban
		target.Bic = updated.Bic
		if updated.Currency != "" {
			target.Currency = updated.Currency
		}
		target.AccountingAccountNumber = updated.AccountingAccountNumber

		savedAccount = target
		return nil
	})

	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
		Module:       audit.ModuleBanking,
		Action:       "BANK_ACCOUNT_UPDATE",
		HumanSummary: i18n.T(i18n.MsgAuditBankAccountUpdate, accountId, savedAccount.AccountName),
		TechnicalDetails: map[string]string{
			"account_id":   strconv.Itoa(int(accountId)),
			"account_name": savedAccount.AccountName,
		},
	})

	return savedAccount, nil
}

// DeleteAccount removes a bank account and its transactions.
func (b *BankingClient) DeleteAccount(ctx context.Context, accountId int32, userId string) error {
	err := b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)

		foundIndex := -1
		for i, acc := range doc.Accounts {
			if acc.AccountId == accountId {
				foundIndex = i
				break
			}
		}
		if foundIndex == -1 {
			return ErrAccountNotFound
		}

		doc.Accounts = append(doc.Accounts[:foundIndex], doc.Accounts[foundIndex+1:]...)
		return nil
	})
	if err != nil {
		return err
	}

	_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
		Module:       audit.ModuleBanking,
		Action:       "BANK_ACCOUNT_DELETE",
		HumanSummary: i18n.T(i18n.MsgAuditBankAccountDelete, accountId),
		TechnicalDetails: map[string]string{
			"account_id": strconv.Itoa(int(accountId)),
		},
	})

	return nil
}

// AddTransactions inserts incoming transactions into a bank account, skipping duplicates based on bank_transaction_id or import_hash.
func (b *BankingClient) AddTransactions(ctx context.Context, accountId int32, txs []*BankTransactionProto, userId string) ([]*BankTransactionProto, error) {
	var added []*BankTransactionProto
	rawUserId := []byte(userId)

	err := b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)

		var target *BankAccountProto
		for _, acc := range doc.Accounts {
			if acc.AccountId == accountId {
				target = acc
				break
			}
		}
		if target == nil {
			return ErrAccountNotFound
		}

		// Build existing lookup sets for deduplication
		existingBankTxIds := make(map[string]bool)
		existingHashes := make(map[string]bool)
		var maxTxId int32 = 0

		for _, existing := range target.Transactions {
			if existing.TransactionId > maxTxId {
				maxTxId = existing.TransactionId
			}
			if existing.BankTransactionId != "" {
				existingBankTxIds[existing.BankTransactionId] = true
			}
			if existing.ImportHash != "" {
				existingHashes[existing.ImportHash] = true
			}
		}

		now := time.Now().UnixMilli()
		added = nil

		for _, tx := range txs {
			// Compute deterministic import_hash if not provided
			if tx.ImportHash == "" {
				tx.ImportHash = CalculateImportHash(target.AccountNumber, tx.DateId, tx.Amount, tx.BalanceAfter, tx.Text, tx.SwishReference)
			}

			// Check duplicate by bank_transaction_id
			if tx.BankTransactionId != "" && existingBankTxIds[tx.BankTransactionId] {
				continue
			}
			// Check duplicate by import_hash
			if tx.ImportHash != "" && existingHashes[tx.ImportHash] {
				continue
			}

			// Append new transaction
			maxTxId++
			tx.TransactionId = maxTxId
			tx.CreatedAtUnixMs = now
			tx.UpdatedAtUnixMs = now
			tx.CreatedBy = rawUserId
			tx.ModifiedBy = rawUserId

			if tx.BankTransactionId != "" {
				existingBankTxIds[tx.BankTransactionId] = true
			}
			if tx.ImportHash != "" {
				existingHashes[tx.ImportHash] = true
			}

			target.Transactions = append(target.Transactions, tx)
			added = append(added, tx)
		}

		target.UpdatedAtUnixMs = now
		target.LastStatementImportedAtUnixMs = now
		target.ModifiedBy = rawUserId
		return nil
	})

	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
		Module:       audit.ModuleBanking,
		Action:       "BANK_TRANSACTIONS_IMPORT",
		HumanSummary: i18n.T(i18n.MsgAuditBankTransactionsImport, len(added), accountId),
		TechnicalDetails: map[string]string{
			"account_id": strconv.Itoa(int(accountId)),
			"count":      strconv.Itoa(len(added)),
		},
	})

	return added, nil
}

// RecordStatementImport stamps last_statement_imported_at_unix_ms on the target bank account
// (used when a statement sync succeeds with zero transactions).
func (b *BankingClient) RecordStatementImport(ctx context.Context, accountId int32, userId string) error {
	rawUserId := []byte(userId)
	return b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)

		var target *BankAccountProto
		for _, acc := range doc.Accounts {
			if acc.AccountId == accountId {
				target = acc
				break
			}
		}
		if target == nil {
			return ErrAccountNotFound
		}

		now := time.Now().UnixMilli()
		target.LastStatementImportedAtUnixMs = now
		target.UpdatedAtUnixMs = now
		target.ModifiedBy = rawUserId
		return nil
	})
}

// DeleteTransaction removes a single transaction from a bank account.
func (b *BankingClient) DeleteTransaction(ctx context.Context, accountId int32, txId int32, userId string) error {
	rawUserId := []byte(userId)
	err := b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)

		var target *BankAccountProto
		for _, acc := range doc.Accounts {
			if acc.AccountId == accountId {
				target = acc
				break
			}
		}
		if target == nil {
			return ErrAccountNotFound
		}

		foundIndex := -1
		for i, tx := range target.Transactions {
			if tx.TransactionId == txId {
				foundIndex = i
				break
			}
		}
		if foundIndex == -1 {
			return ErrTransactionNotFound
		}

		target.Transactions = append(target.Transactions[:foundIndex], target.Transactions[foundIndex+1:]...)
		target.UpdatedAtUnixMs = time.Now().UnixMilli()
		target.ModifiedBy = rawUserId
		return nil
	})
	if err != nil {
		return err
	}

	_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
		Module:       audit.ModuleBanking,
		Action:       "BANK_TRANSACTION_DELETE",
		HumanSummary: i18n.T(i18n.MsgAuditBankTransactionDelete, txId, accountId),
		TechnicalDetails: map[string]string{
			"account_id":     strconv.Itoa(int(accountId)),
			"transaction_id": strconv.Itoa(int(txId)),
		},
	})

	return nil
}

// ValidateReconciliation validates if a set of bank transactions can be reconciled with a set of accounting transactions.
// It verifies cardinality (1:1, 1:N, N:1), accounting account validity, non-cancellation status, and strict amount equality.
func ValidateReconciliation(
	accountingAccountNumber int32,
	bankTxs []*BankTransactionProto,
	accountingTxIds []int32,
	accountingDoc *accounting.AccountingClient,
	newTx *accounting.TransactionRowProto,
) error {
	if len(bankTxs) == 0 || len(accountingTxIds) == 0 {
		return errors.New("at least one bank transaction and one accounting transaction must be specified")
	}

	if accountingAccountNumber <= 0 {
		return ErrMissingAccountingAccount
	}

	// Cardinality check: must be 1:1, 1:N, or N:1 (never N:M)
	if len(bankTxs) > 1 && len(accountingTxIds) > 1 {
		return ErrInvalidReconciliationCardinality
	}

	var totalBankAmount int64
	for _, bTx := range bankTxs {
		if bTx == nil {
			return ErrTransactionNotFound
		}
		totalBankAmount += bTx.Amount
	}

	var totalAccountingAmount int64
	for _, aTxId := range accountingTxIds {
		var row *accounting.TransactionRowProto
		if newTx != nil && aTxId == newTx.TransactionId {
			row = newTx
		} else if accountingDoc != nil {
			row = accountingDoc.GetTransactionByID(aTxId)
		}
		if row == nil {
			return accounting.ErrTransactionNotFound
		}
		if row.CancelsTransactionId > 0 {
			return errors.New("cannot link a cancelled accounting transaction")
		}

		// In accounting.proto, debit is positive and credit is negative on columns[accNum]
		totalAccountingAmount += row.Columns[accountingAccountNumber]
	}

	if totalBankAmount != totalAccountingAmount {
		return fmt.Errorf("%w: bank total (%d) != accounting total (%d)", ErrReconciliationAmountMismatch, totalBankAmount, totalAccountingAmount)
	}

	return nil
}

// Reconcile links bank transactions to general ledger accounting transactions.
func (b *BankingClient) Reconcile(
	ctx context.Context,
	req *ReconcileTransactionsRequestProto,
	accountingDoc *accounting.AccountingClient,
	userId string,
) error {
	rawUserId := []byte(userId)
	err := b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)

		var targetAcc *BankAccountProto
		for _, acc := range doc.Accounts {
			if acc.AccountId == req.AccountId {
				targetAcc = acc
				break
			}
		}
		if targetAcc == nil {
			return ErrAccountNotFound
		}

		bankTxMap := make(map[int32]*BankTransactionProto)
		for _, tx := range targetAcc.Transactions {
			bankTxMap[tx.TransactionId] = tx
		}

		var bankTxs []*BankTransactionProto
		for _, bTxId := range req.BankTransactionIds {
			bTx, exists := bankTxMap[bTxId]
			if !exists {
				return ErrTransactionNotFound
			}
			bankTxs = append(bankTxs, bTx)
		}

		if err := ValidateReconciliation(targetAcc.AccountingAccountNumber, bankTxs, req.AccountingTransactionIds, accountingDoc, nil); err != nil {
			return err
		}

		// Update links on bank transactions
		now := time.Now().UnixMilli()
		for _, bTx := range bankTxs {
			bTx.TransactionIds = req.AccountingTransactionIds
			bTx.UpdatedAtUnixMs = now
			bTx.ModifiedBy = rawUserId
		}

		targetAcc.UpdatedAtUnixMs = now
		targetAcc.ModifiedBy = rawUserId
		return nil
	})
	if err != nil {
		return err
	}

	bTxIDs := make([]string, len(req.BankTransactionIds))
	for i, id := range req.BankTransactionIds {
		bTxIDs[i] = strconv.Itoa(int(id))
	}
	accTxIDs := make([]string, len(req.AccountingTransactionIds))
	for i, id := range req.AccountingTransactionIds {
		accTxIDs[i] = strconv.Itoa(int(id))
	}

	_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
		Module:       audit.ModuleBanking,
		Action:       "BANK_RECONCILE",
		HumanSummary: i18n.T(i18n.MsgAuditBankReconcile, len(req.BankTransactionIds), strings.Join(bTxIDs, ", #"), strings.Join(accTxIDs, ", #")),
		TechnicalDetails: map[string]string{
			"account_id":                 strconv.Itoa(int(req.AccountId)),
			"bank_transaction_ids":       strings.Join(bTxIDs, ","),
			"accounting_transaction_ids": strings.Join(accTxIDs, ","),
		},
	})

	return nil
}

// Unreconcile removes accounting transaction links from the specified bank transactions.
func (b *BankingClient) Unreconcile(
	ctx context.Context,
	req *UnlinkBankTransactionsRequestProto,
	userId string,
) error {
	rawUserId := []byte(userId)
	var unlinkedIds []int32
	err := b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)

		var targetAcc *BankAccountProto
		for _, acc := range doc.Accounts {
			if acc.AccountId == req.AccountId {
				targetAcc = acc
				break
			}
		}
		if targetAcc == nil {
			return ErrAccountNotFound
		}

		bankTxMap := make(map[int32]*BankTransactionProto)
		for _, tx := range targetAcc.Transactions {
			bankTxMap[tx.TransactionId] = tx
		}

		now := time.Now().UnixMilli()
		affectedAccountingIds := make(map[int32]bool)
		toUnlink := make(map[int32]*BankTransactionProto)
		for _, bTxId := range req.BankTransactionIds {
			bTx, exists := bankTxMap[bTxId]
			if !exists {
				return ErrTransactionNotFound
			}
			toUnlink[bTx.TransactionId] = bTx
			for _, glId := range bTx.TransactionIds {
				affectedAccountingIds[glId] = true
			}
		}

		// Expand to include all sibling bank transactions in this account sharing any affected
		// accounting transaction ID so unlinking never leaves a broken partial N:1 group.
		if len(affectedAccountingIds) > 0 {
			for _, tx := range targetAcc.Transactions {
				for _, glId := range tx.TransactionIds {
					if affectedAccountingIds[glId] {
						toUnlink[tx.TransactionId] = tx
						break
					}
				}
			}
		}

		unlinkedIds = make([]int32, 0, len(toUnlink))
		for id, bTx := range toUnlink {
			bTx.TransactionIds = nil
			bTx.UpdatedAtUnixMs = now
			bTx.ModifiedBy = rawUserId
			unlinkedIds = append(unlinkedIds, id)
		}
		sort.Slice(unlinkedIds, func(i, j int) bool { return unlinkedIds[i] < unlinkedIds[j] })

		targetAcc.UpdatedAtUnixMs = now
		targetAcc.ModifiedBy = rawUserId
		return nil
	})
	if err != nil {
		return err
	}

	bTxIDs := make([]string, len(unlinkedIds))
	for i, id := range unlinkedIds {
		bTxIDs[i] = strconv.Itoa(int(id))
	}

	_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
		Module:       audit.ModuleBanking,
		Action:       "BANK_UNRECONCILE",
		HumanSummary: i18n.T(i18n.MsgAuditBankUnreconcile, len(unlinkedIds), strings.Join(bTxIDs, ", #"), req.AccountId),
		TechnicalDetails: map[string]string{
			"account_id":           strconv.Itoa(int(req.AccountId)),
			"bank_transaction_ids": strings.Join(bTxIDs, ","),
		},
	})

	return nil
}

// OnAccountingTransactionUpdated re-evaluates bank reconciliations when an accounting transaction is replaced or cancelled.
func (b *BankingClient) OnAccountingTransactionUpdated(
	ctx context.Context,
	oldTxId int32,
	newTx *accounting.TransactionRowProto,
	accountingDoc *accounting.AccountingClient,
	userId string,
) error {
	rawUserId := []byte(userId)
	var migratedBankTxIDs []int32
	var unlinkedBankTxIDs []int32

	err := b.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*BankingProto)
		now := time.Now().UnixMilli()

		for _, acc := range doc.Accounts {
			accModified := false

			// Group bank transactions that contain oldTxId
			var matchedBankTxs []*BankTransactionProto
			for _, bTx := range acc.Transactions {
				for _, linkedId := range bTx.TransactionIds {
					if linkedId == oldTxId {
						matchedBankTxs = append(matchedBankTxs, bTx)
						break
					}
				}
			}

			if len(matchedBankTxs) == 0 {
				continue
			}

			// Gather all linked accounting IDs across these bank transactions, replacing oldTxId with newTx.TransactionId
			proposedMap := make(map[int32]bool)
			for _, bTx := range matchedBankTxs {
				for _, linkedId := range bTx.TransactionIds {
					if linkedId == oldTxId {
						if newTx != nil && newTx.TransactionId > 0 {
							proposedMap[newTx.TransactionId] = true
						}
					} else {
						proposedMap[linkedId] = true
					}
				}
			}

			var proposedIds []int32
			for id := range proposedMap {
				proposedIds = append(proposedIds, id)
			}

			// Validate if the match still balances using the unified validator
			valid := ValidateReconciliation(acc.AccountingAccountNumber, matchedBankTxs, proposedIds, accountingDoc, newTx) == nil

			for _, bTx := range matchedBankTxs {
				if valid {
					bTx.TransactionIds = proposedIds
					migratedBankTxIDs = append(migratedBankTxIDs, bTx.TransactionId)
				} else {
					// Migration failed / deleted: unreconcile
					bTx.TransactionIds = nil
					unlinkedBankTxIDs = append(unlinkedBankTxIDs, bTx.TransactionId)
				}
				bTx.UpdatedAtUnixMs = now
				bTx.ModifiedBy = rawUserId
				accModified = true
			}

			if accModified {
				acc.UpdatedAtUnixMs = now
				acc.ModifiedBy = rawUserId
			}
		}

		return nil
	})
	if err != nil {
		return err
	}

	if len(migratedBankTxIDs) > 0 && newTx != nil {
		ids := make([]string, len(migratedBankTxIDs))
		for i, id := range migratedBankTxIDs {
			ids[i] = strconv.Itoa(int(id))
		}
		_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
			Module:       audit.ModuleBanking,
			Action:       "BANK_RECONCILE_MIGRATE",
			HumanSummary: i18n.T(i18n.MsgAuditBankReconcileMigrate, len(migratedBankTxIDs), strings.Join(ids, ", #"), oldTxId, newTx.TransactionId),
			TechnicalDetails: map[string]string{
				"old_transaction_id":   strconv.Itoa(int(oldTxId)),
				"new_transaction_id":   strconv.Itoa(int(newTx.TransactionId)),
				"bank_transaction_ids": strings.Join(ids, ","),
			},
		})
	}
	if len(unlinkedBankTxIDs) > 0 {
		ids := make([]string, len(unlinkedBankTxIDs))
		for i, id := range unlinkedBankTxIDs {
			ids[i] = strconv.Itoa(int(id))
		}
		_ = audit.Log(ctx, b.companyId, audit.AuditEntry{
			Module:       audit.ModuleBanking,
			Action:       "BANK_RECONCILE_UNLINK",
			HumanSummary: i18n.T(i18n.MsgAuditBankReconcileUnlink, len(unlinkedBankTxIDs), strings.Join(ids, ", #"), oldTxId),
			TechnicalDetails: map[string]string{
				"old_transaction_id":   strconv.Itoa(int(oldTxId)),
				"bank_transaction_ids": strings.Join(ids, ","),
			},
		})
	}

	return nil
}
