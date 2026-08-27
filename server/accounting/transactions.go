package accounting

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"bokforing/audit"
	"bokforing/i18n"

	"google.golang.org/protobuf/proto"
)

// TransactionMutationListener is invoked when an accounting transaction is cancelled or replaced.
// When an existing transaction (oldTxId) is replaced with a new transaction, newTx contains the new row.
// When a transaction is deleted (cancelled without replacement), newTx is nil.
type TransactionMutationListener func(ctx context.Context, companyId string, oldTxId int32, newTx *TransactionRowProto, accountingDoc *AccountingClient, userId string) error

var (
	mutationListenersMu sync.RWMutex
	mutationListeners   []TransactionMutationListener
)

// RegisterTransactionMutationListener registers a listener hook for transaction cancellation and replacement events.
func RegisterTransactionMutationListener(listener TransactionMutationListener) {
	mutationListenersMu.Lock()
	defer mutationListenersMu.Unlock()
	mutationListeners = append(mutationListeners, listener)
}

func (a *AccountingClient) notifyTransactionMutated(ctx context.Context, oldTxId int32, newTx *TransactionRowProto, userId string) {
	mutationListenersMu.RLock()
	listeners := make([]TransactionMutationListener, len(mutationListeners))
	copy(listeners, mutationListeners)
	mutationListenersMu.RUnlock()

	for _, listener := range listeners {
		if err := listener(ctx, a.companyId, oldTxId, newTx, a, userId); err != nil {
			slog.Error("TransactionMutationListener error", "companyId", a.companyId, "oldTxId", oldTxId, "error", err)
		}
	}
}

type Transaction struct {
	rowProto *TransactionRowProto
}

// GetInitialBalance returns the initial account balance snapshot if set.
func (a *AccountingClient) GetInitialBalance() *TransactionRowProto {
	a.Rwlock.RLock()
	defer a.Rwlock.RUnlock()
	if a.data.InitialBalance == nil {
		return nil
	}
	return proto.Clone(a.data.InitialBalance).(*TransactionRowProto)
}

// SetInitialBalance sets or updates the company's initial account balance snapshot.
func (a *AccountingClient) SetInitialBalance(ctx context.Context, initialBalance *TransactionRowProto, userId string) (*TransactionRowProto, error) {
	if err := ValidateTransaction(initialBalance, true); err != nil {
		return nil, err
	}

	var savedRow *TransactionRowProto
	err := a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		now := time.Now().UnixMilli()

		initialBalance.TransactionId = InitialBalanceTransactionID
		initialBalance.DateId = 0

		if doc.InitialBalance != nil && doc.InitialBalance.CreatedAtUnixMs > 0 {
			initialBalance.CreatedAtUnixMs = doc.InitialBalance.CreatedAtUnixMs
			initialBalance.CreatedBy = doc.InitialBalance.CreatedBy
		} else {
			initialBalance.CreatedAtUnixMs = now
			if userId != "" {
				initialBalance.CreatedBy = []byte(userId)
			}
		}

		initialBalance.UpdatedAtUnixMs = now
		if userId != "" {
			initialBalance.ModifiedBy = []byte(userId)
		}

		doc.InitialBalance = initialBalance
		savedRow = initialBalance
		return nil
	})
	if err != nil {
		return nil, err
	}

	_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
		Module:       audit.ModuleAccounting,
		Action:       "INITIAL_BALANCE_SET",
		HumanSummary: "Updated initial balance snapshot",
		TechnicalDetails: map[string]string{
			"transaction_id": strconv.Itoa(int(InitialBalanceTransactionID)),
		},
	})

	return savedRow, nil
}

// GetAllTransactions returns all dated transactions.
func (a *AccountingClient) GetAllTransactions() []*TransactionRowProto {
	a.Rwlock.RLock()
	defer a.Rwlock.RUnlock()
	rows := make([]*TransactionRowProto, len(a.data.Transactions))
	for i, r := range a.data.Transactions {
		rows[i] = proto.Clone(r).(*TransactionRowProto)
	}
	return rows
}

// GetTransactionByID retrieves a transaction by ID. If ID is 0, retrieves initial balance.
func (a *AccountingClient) GetTransactionByID(transactionId int32) *TransactionRowProto {
	a.Rwlock.RLock()
	defer a.Rwlock.RUnlock()
	if transactionId == InitialBalanceTransactionID {
		if a.data.InitialBalance == nil {
			return nil
		}
		return proto.Clone(a.data.InitialBalance).(*TransactionRowProto)
	}
	for _, row := range a.data.Transactions {
		if row.TransactionId == transactionId {
			return proto.Clone(row).(*TransactionRowProto)
		}
	}
	return nil
}

// IsDateLocked checks if a date is locked, meaning all transactions up to and including that date are immutable.
func (a *AccountingClient) IsDateLocked(dateId int32) bool {
	if a.data.Settings == nil || a.data.Settings.LockedUntilDateId <= 0 {
		return false
	}
	return a.data.Settings.LockedUntilDateId >= dateId
}

// AddTransactionRows atomically validates and appends multiple dated transactions.
func (a *AccountingClient) AddTransactionRows(ctx context.Context, rows []*TransactionRowProto, userId string) ([]*TransactionRowProto, error) {
	if len(rows) == 0 {
		return nil, ErrNoTransactions
	}

	for _, row := range rows {
		if err := ValidateTransaction(row, false); err != nil {
			return nil, err
		}
	}

	var createdRows []*TransactionRowProto
	err := a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		now := time.Now().UnixMilli()

		for _, row := range rows {
			date, err := DateIntToTime(row.DateId)
			if err != nil {
				return err
			}

			year := int16(date.Year())
			highestNum := getHighestNumForYear(doc.Transactions, year)

			row.TransactionId = getTransactionID(year, highestNum+1)
			row.CreatedAtUnixMs = now
			row.UpdatedAtUnixMs = now
			if userId != "" {
				row.CreatedBy = []byte(userId)
				row.ModifiedBy = []byte(userId)
			}

			doc.Transactions = append(doc.Transactions, row)
			createdRows = append(createdRows, row)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	txIDs := make([]string, len(createdRows))
	for i, row := range createdRows {
		txIDs[i] = strconv.Itoa(int(row.TransactionId))
	}
	_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
		Module:       audit.ModuleAccounting,
		Action:       "TRANSACTION_CREATE",
		HumanSummary: i18n.T(i18n.MsgAuditTransactionCreate, len(createdRows), strings.Join(txIDs, ", #")),
		TechnicalDetails: map[string]string{
			"count":           strconv.Itoa(len(createdRows)),
			"transaction_ids": strings.Join(txIDs, ","),
		},
	})

	return createdRows, nil
}

// UpdateTransaction updates a transaction. If financial columns or date change, it creates a cancellation row and new row atomically.
func (a *AccountingClient) UpdateTransaction(ctx context.Context, draft *TransactionRowProto, userId string) (*TransactionRowProto, error) {
	if err := ValidateTransaction(draft, false); err != nil {
		return nil, err
	}

	if a.IsDateLocked(draft.DateId) {
		return nil, ErrDateLocked
	}

	var savedRow *TransactionRowProto
	err := a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)
		now := time.Now().UnixMilli()

		var existingRow *TransactionRowProto
		for _, row := range doc.Transactions {
			if row.TransactionId == draft.TransactionId {
				existingRow = row
				break
			}
		}

		if existingRow == nil {
			return ErrTransactionNotFound
		}

		if isTransactionCancelledOrCancelling(doc.Transactions, existingRow) {
			return ErrTransactionCannotBeModified
		}

		if a.IsDateLocked(existingRow.DateId) {
			return ErrDateLocked
		}

		// Metadata-only update
		if existingRow.DateId == draft.DateId && areColumnsEqual(existingRow.Columns, draft.Columns) {
			existingRow.Title = draft.Title
			existingRow.Description = draft.Description
			existingRow.UpdatedAtUnixMs = now
			if userId != "" {
				existingRow.ModifiedBy = []byte(userId)
			}
			savedRow = existingRow
			return nil
		}

		// Financial update:
		// 1. Cancellation verification (reversal)
		cancelYear := getTransactionYear(existingRow.DateId)
		cancelHighest := getHighestNumForYear(doc.Transactions, cancelYear)
		cancelID := getTransactionID(cancelYear, cancelHighest+1)

		cancelColumns := make(map[int32]int64)
		for k, v := range existingRow.Columns {
			if v != 0 {
				cancelColumns[k] = -v
			}
		}

		cancelRow := &TransactionRowProto{
			TransactionId:        cancelID,
			DateId:               existingRow.DateId,
			Title:                existingRow.Title,
			Description:          i18n.T(i18n.MsgCancelTransaction, existingRow.TransactionId),
			CancelsTransactionId: existingRow.TransactionId,
			Columns:              cancelColumns,
			CreatedAtUnixMs:      now,
			UpdatedAtUnixMs:      now,
		}
		if userId != "" {
			cancelRow.CreatedBy = []byte(userId)
			cancelRow.ModifiedBy = []byte(userId)
		}
		doc.Transactions = append(doc.Transactions, cancelRow)

		// 2. New verification with updated data
		newYear := getTransactionYear(draft.DateId)
		newHighest := getHighestNumForYear(doc.Transactions, newYear)
		newID := getTransactionID(newYear, newHighest+1)

		newColumns := make(map[int32]int64)
		for k, v := range draft.Columns {
			if v != 0 {
				newColumns[k] = v
			}
		}

		newRow := &TransactionRowProto{
			TransactionId:   newID,
			DateId:          draft.DateId,
			Title:           draft.Title,
			Description:     draft.Description,
			Columns:         newColumns,
			CreatedAtUnixMs: now,
			UpdatedAtUnixMs: now,
		}
		if userId != "" {
			newRow.CreatedBy = []byte(userId)
			newRow.ModifiedBy = []byte(userId)
		}
		doc.Transactions = append(doc.Transactions, newRow)

		savedRow = newRow
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.notifyTransactionMutated(ctx, draft.TransactionId, savedRow, userId)

	if savedRow.TransactionId == draft.TransactionId {
		_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
			Module:       audit.ModuleAccounting,
			Action:       "TRANSACTION_UPDATE",
			HumanSummary: i18n.T(i18n.MsgAuditTransactionUpdateDetails, draft.TransactionId),
			TechnicalDetails: map[string]string{
				"transaction_id": strconv.Itoa(int(draft.TransactionId)),
			},
		})
	} else {
		_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
			Module:       audit.ModuleAccounting,
			Action:       "TRANSACTION_UPDATE",
			HumanSummary: i18n.T(i18n.MsgAuditTransactionUpdateReversal, draft.TransactionId, savedRow.TransactionId),
			TechnicalDetails: map[string]string{
				"old_tx_id": strconv.Itoa(int(draft.TransactionId)),
				"new_tx_id": strconv.Itoa(int(savedRow.TransactionId)),
			},
		})
	}

	return savedRow, nil
}

// DeleteTransaction cancels a transaction by adding a reversal cancellation transaction.
func (a *AccountingClient) DeleteTransaction(ctx context.Context, transactionId int32, userId string) error {
	err := a.Update(ctx, func(msg proto.Message) error {
		doc := msg.(*AccountingProto)

		var existingRow *TransactionRowProto
		for _, row := range doc.Transactions {
			if row.TransactionId == transactionId {
				existingRow = row
				break
			}
		}

		if existingRow == nil {
			return ErrTransactionNotFound
		}

		if isTransactionCancelledOrCancelling(doc.Transactions, existingRow) {
			return ErrTransactionCannotBeModified
		}

		if a.IsDateLocked(existingRow.DateId) {
			return ErrDateLocked
		}

		now := time.Now().UnixMilli()
		cancelYear := getTransactionYear(existingRow.TransactionId)
		cancelHighest := getHighestNumForYear(doc.Transactions, cancelYear)
		cancelID := getTransactionID(cancelYear, cancelHighest+1)

		cancelColumns := make(map[int32]int64)
		for k, v := range existingRow.Columns {
			if v != 0 {
				cancelColumns[k] = -v
			}
		}

		cancelRow := &TransactionRowProto{
			TransactionId:        cancelID,
			DateId:               existingRow.DateId,
			Title:                existingRow.Title,
			Description:          i18n.T(i18n.MsgCancelTransaction, existingRow.TransactionId),
			CancelsTransactionId: existingRow.TransactionId,
			Columns:              cancelColumns,
			CreatedAtUnixMs:      now,
			UpdatedAtUnixMs:      now,
		}
		if userId != "" {
			cancelRow.CreatedBy = []byte(userId)
			cancelRow.ModifiedBy = []byte(userId)
		}
		doc.Transactions = append(doc.Transactions, cancelRow)

		return nil
	})
	if err != nil {
		return err
	}
	a.notifyTransactionMutated(ctx, transactionId, nil, userId)

	_ = audit.Log(ctx, a.companyId, audit.AuditEntry{
		Module:       audit.ModuleAccounting,
		Action:       "TRANSACTION_DELETE",
		HumanSummary: i18n.T(i18n.MsgAuditTransactionDelete, transactionId),
		TechnicalDetails: map[string]string{
			"deleted_tx_id": strconv.Itoa(int(transactionId)),
		},
	})

	return nil
}

// areColumnsEqual compares two column maps ignoring zero-value entries.
func areColumnsEqual(a, b map[int32]int64) bool {
	keys := make(map[int32]bool)
	for k, v := range a {
		if v != 0 {
			keys[k] = true
		}
	}
	for k, v := range b {
		if v != 0 {
			keys[k] = true
		}
	}
	for k := range keys {
		if a[k] != b[k] {
			return false
		}
	}
	return true
}

// isTransactionCancelledOrCancelling checks if a transaction cancels another or is cancelled.
func isTransactionCancelledOrCancelling(rows []*TransactionRowProto, tx *TransactionRowProto) bool {
	if tx.CancelsTransactionId > 0 {
		return true
	}
	for _, r := range rows {
		if r.CancelsTransactionId == tx.TransactionId {
			return true
		}
	}
	return false
}

func getHighestNumForYear(rows []*TransactionRowProto, year int16) int16 {
	highest := int16(0)
	for _, r := range rows {
		rDate, err := DateIntToTime(r.DateId)
		if err != nil {
			continue
		}
		if int16(rDate.Year()) == year {
			num := getTransactionNumber(r.TransactionId)
			if num > highest {
				highest = num
			}
		}
	}
	return highest
}

func getTransactionYear(transactionId int32) int16 {
	for transactionId > 9999 {
		transactionId /= 10
	}
	return int16(transactionId)
}

func getTransactionNumber(transactionId int32) int16 {
	multiplier := int32(1)
	temp := transactionId
	for temp > 9999 {
		temp /= 10
		multiplier *= 10
	}
	return int16(transactionId % multiplier)
}

func getTransactionID(year int16, number int16) int32 {
	multiplier := int32(10000)
	num := int32(number)
	for num >= multiplier {
		multiplier *= 10
	}
	return int32(year)*multiplier + num
}

func DateIntToTime(dateInt int32) (time.Time, error) {
	dateStr := strconv.Itoa(int(dateInt))
	return time.Parse("20060102", dateStr)
}

func TimeToDateInt(t time.Time) int {
	dateStr := t.Format("20060102")
	dateInt, _ := strconv.Atoi(dateStr)
	return dateInt
}
