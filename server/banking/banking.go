package banking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"bokforing/accounting"
	"bokforing/docstore"
	"bokforing/storage"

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

func BankingCatalogObjectName(companyId string) string {
	return fmt.Sprintf("companies/%s/banking.pb.br", companyId)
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

// CreateBankingClient initializes the Banking document for a given company ID.
func CreateBankingClient(ctx context.Context, companyId string) (*BankingClient, error) {
	var bc BankingClient
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for banking", "error", err)
		return nil, err
	}
	bc.Storage = client
	bc.BucketName = storage.BucketName
	bc.ObjectName = BankingCatalogObjectName(companyId)
	bc.Handler = &bc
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

		// Allocate sequential account_id starting from 0
		var maxId int32 = -1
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
	return savedAccount, nil
}

// DeleteAccount removes a bank account and its transactions.
func (b *BankingClient) DeleteAccount(ctx context.Context, accountId int32, userId string) error {
	return b.Update(ctx, func(msg proto.Message) error {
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
		var maxTxId int32 = -1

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
		target.ModifiedBy = rawUserId
		return nil
	})

	if err != nil {
		return nil, err
	}
	return added, nil
}

// DeleteTransaction removes a single transaction from a bank account.
func (b *BankingClient) DeleteTransaction(ctx context.Context, accountId int32, txId int32, userId string) error {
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

	return b.Update(ctx, func(msg proto.Message) error {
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
}

// Unreconcile removes accounting transaction links from the specified bank transactions.
func (b *BankingClient) Unreconcile(
	ctx context.Context,
	req *UnlinkBankTransactionsRequestProto,
	userId string,
) error {
	rawUserId := []byte(userId)
	return b.Update(ctx, func(msg proto.Message) error {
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
		for _, bTxId := range req.BankTransactionIds {
			bTx, exists := bankTxMap[bTxId]
			if !exists {
				return ErrTransactionNotFound
			}
			bTx.TransactionIds = nil
			bTx.UpdatedAtUnixMs = now
			bTx.ModifiedBy = rawUserId
		}

		targetAcc.UpdatedAtUnixMs = now
		targetAcc.ModifiedBy = rawUserId
		return nil
	})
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
	return b.Update(ctx, func(msg proto.Message) error {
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
				} else {
					// Migration failed / deleted: unreconcile
					bTx.TransactionIds = nil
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
}
