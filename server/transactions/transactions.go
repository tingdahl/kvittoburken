package transactions

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"bokforing/companies"
	"bokforing/docstore"
	"bokforing/i18n"
	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

func CreateTransactionsClient(ctx context.Context, companyId string) *Transactions {
	var transactions Transactions
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for transactions", "error", err)
	}
	transactions.Storage = client
	transactions.BucketName = storage.BucketName
	transactions.ObjectName = companies.TransactionsObjectName(companyId)
	transactions.Handler = &transactions
	transactions.ProtoMsg = &transactions.transactionsProto
	transactions.UpdateFromStorage()

	return &transactions
}

type Transactions struct {
	docstore.Document
	transactionsProto TransactionTableProto
}

type Transaction struct {
	rowProto *TransactionRowProto
}

func (t *Transactions) ReadFromProto(data []byte) error {
	return proto.Unmarshal(data, &t.transactionsProto)
}

const InitialBalanceTransactionID int32 = 0

// GetInitialBalance returns the company's initial account balance snapshot if set.
func (t *Transactions) GetInitialBalance() *TransactionRowProto {
	t.Rwlock.RLock()
	defer t.Rwlock.RUnlock()
	if t.transactionsProto.InitialBalance == nil {
		return nil
	}
	return proto.Clone(t.transactionsProto.InitialBalance).(*TransactionRowProto)
}

// GetTransactionByID retrieves a transaction by ID. If ID is 0, it retrieves the initial balance.
func (t *Transactions) GetTransactionByID(transactionID int32) *TransactionRowProto {
	t.Rwlock.RLock()
	defer t.Rwlock.RUnlock()
	if transactionID == InitialBalanceTransactionID {
		if t.transactionsProto.InitialBalance == nil {
			return nil
		}
		return proto.Clone(t.transactionsProto.InitialBalance).(*TransactionRowProto)
	}
	for _, row := range t.transactionsProto.Rows {
		if row.TransactionId == transactionID {
			return proto.Clone(row).(*TransactionRowProto)
		}
	}
	return nil
}

// Stub to more advanced functionality
func (t *Transactions) IsDateLocked(date time.Time) bool {
	return false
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

// isTransactionCancelledOrCancelling checks if the transaction either cancels another transaction
// (CancelsTransactionId > 0) or is cancelled by another transaction in the table.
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

func (t *Transactions) UpdateTransaction(ctx context.Context, draft *TransactionRowProto, userId string) (*TransactionRowProto, error) {
	if err := ValidateTransaction(draft, false); err != nil {
		return nil, err
	}

	draftDate, err := DateIntToTime(draft.DateId)
	if err != nil {
		return nil, ErrInvalidDate
	}
	if t.IsDateLocked(draftDate) {
		return nil, ErrDateLocked
	}

	var savedRow *TransactionRowProto
	err = t.Update(ctx, func(msg proto.Message) error {
		txProto := msg.(*TransactionTableProto)
		now := time.Now().UnixMilli()

		var existingRow *TransactionRowProto
		for _, row := range txProto.Rows {
			if row.TransactionId == draft.TransactionId {
				existingRow = row
				break
			}
		}

		if existingRow == nil {
			return ErrTransactionNotFound
		}

		if isTransactionCancelledOrCancelling(txProto.Rows, existingRow) {
			return ErrTransactionCannotBeModified
		}

		existingDate, err := DateIntToTime(existingRow.DateId)
		if err != nil {
			return ErrInvalidDate
		}
		if t.IsDateLocked(existingDate) {
			return ErrDateLocked
		}

		// Check if this is a metadata-only update (Title/Description) or financial update
		if existingRow.DateId == draft.DateId && areColumnsEqual(existingRow.Columns, draft.Columns) {
			// Rule 1 & 2: Metadata change in place
			existingRow.Title = draft.Title
			existingRow.Description = draft.Description
			existingRow.UpdatedAtUnixMs = now
			if userId != "" {
				existingRow.ModifiedBy = []byte(userId)
			}
			savedRow = existingRow
			return nil
		}

		// Rule 4: Financial change -> atomically cancel old verification and create new verification

		// 1. Cancellation verification (reversal)
		cancelYear := int16(existingDate.Year())
		cancelHighest := getHighestNumForYear(txProto.Rows, cancelYear)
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
		txProto.Rows = append(txProto.Rows, cancelRow)

		// 2. New verification with updated data
		newYear := int16(draftDate.Year())
		newHighest := getHighestNumForYear(txProto.Rows, newYear)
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
		txProto.Rows = append(txProto.Rows, newRow)

		savedRow = newRow
		return nil
	})
	if err != nil {
		return nil, err
	}

	return savedRow, nil
}

func (t *Transactions) DeleteTransaction(ctx context.Context, transactionID int32, userId string) error {

	err := t.Update(ctx, func(msg proto.Message) error {
		txProto := msg.(*TransactionTableProto)

		var existingRow *TransactionRowProto
		for _, row := range txProto.Rows {
			if row.TransactionId == transactionID {
				existingRow = row
				break
			}
		}

		if existingRow == nil {
			return ErrTransactionNotFound
		}

		if isTransactionCancelledOrCancelling(txProto.Rows, existingRow) {
			return ErrTransactionCannotBeModified
		}

		existingDate, err := DateIntToTime(existingRow.DateId)
		if err != nil {
			return ErrInvalidDate
		}
		if t.IsDateLocked(existingDate) {
			return ErrDateLocked
		}

		// We don't delete the transaction - we mark it as cancelled.
		// The new transaction will have a 'ReplacesTransactionId' field.
		// We use a dedicated cancellation transaction with reversed columns.

		// 1. Create cancellation transaction
		now := time.Now().UnixMilli()
		cancelYear := getTransactionYear(existingRow.TransactionId)
		cancelHighest := getHighestNumForYear(txProto.Rows, cancelYear)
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
		txProto.Rows = append(txProto.Rows, cancelRow)

		return nil
	})

	return err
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

// SetInitialBalance sets or updates the company's initial account balance (ID = 0, Date = 0).
func (t *Transactions) SetInitialBalance(ctx context.Context, initialBalance *TransactionRowProto, userId string) (*TransactionRowProto, error) {
	if err := ValidateTransaction(initialBalance, true); err != nil {
		return nil, err
	}

	var savedRow *TransactionRowProto
	err := t.Update(ctx, func(msg proto.Message) error {
		txProto := msg.(*TransactionTableProto)

		now := time.Now().UnixMilli()
		initialBalance.TransactionId = InitialBalanceTransactionID
		initialBalance.DateId = 0

		if txProto.InitialBalance != nil && txProto.InitialBalance.CreatedAtUnixMs > 0 {
			initialBalance.CreatedAtUnixMs = txProto.InitialBalance.CreatedAtUnixMs
			initialBalance.CreatedBy = txProto.InitialBalance.CreatedBy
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

		txProto.InitialBalance = initialBalance
		savedRow = initialBalance
		return nil
	})
	if err != nil {
		return nil, err
	}

	return savedRow, nil
}

// GetAll returns all dated transactions (excluding the initial balance snapshot).
func (t *Transactions) GetAll() []*TransactionRowProto {
	t.Rwlock.RLock()
	defer t.Rwlock.RUnlock()
	return t.transactionsProto.Rows
}

// AddTransactionRows atomically validates and appends multiple dated transactions in a single storage commit.
func (t *Transactions) AddTransactionRows(ctx context.Context, rowsProto []*TransactionRowProto, userId string) ([]*TransactionRowProto, error) {
	if len(rowsProto) == 0 {
		return nil, ErrNoTransactions
	}

	// 1. Validate ALL rows upfront before applying any changes
	for _, row := range rowsProto {
		if err := ValidateTransaction(row, false); err != nil {
			return nil, err
		}
	}

	var createdRows []*TransactionRowProto
	err := t.Update(ctx, func(msg proto.Message) error {
		txProto := msg.(*TransactionTableProto)
		now := time.Now().UnixMilli()

		for _, rowProto := range rowsProto {
			date, err := DateIntToTime(rowProto.DateId)
			if err != nil {
				return err
			}

			year := date.Year()

			highestNum := int16(0)
			for _, existingTransaction := range txProto.Rows {
				transactionDate, err := DateIntToTime(existingTransaction.DateId)
				if err != nil {
					continue
				}

				if transactionDate.Year() != year {
					continue
				}
				transactionNumber := getTransactionNumber(existingTransaction.TransactionId)
				if transactionNumber > highestNum {
					highestNum = transactionNumber
				}
			}

			rowProto.TransactionId = getTransactionID(int16(year), highestNum+1)
			rowProto.CreatedAtUnixMs = now
			rowProto.UpdatedAtUnixMs = now
			if userId != "" {
				rowProto.CreatedBy = []byte(userId)
				rowProto.ModifiedBy = []byte(userId)
			}

			txProto.Rows = append(txProto.Rows, rowProto)
			createdRows = append(createdRows, rowProto)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return createdRows, nil
}

// A Transaction ID is structured as: [Year][Number]
// E.g., for year 2026 and number 1234, the ID is 20261234.
// For year 2026 and number 12345, the ID is 202612345.
// The year is always a 4-digit prefix, and the number is the sequence suffix.

// getTransactionYear extracts the 4-digit year prefix from the transaction ID.
// It iteratively divides the ID by 10 to strip digits from the right until exactly
// a 4-digit number (<= 9999) remains.
func getTransactionYear(transactionId int32) int16 {
	for transactionId > 9999 {
		transactionId /= 10
	}
	return int16(transactionId)
}

// getTransactionNumber extracts the sequence number suffix from the transaction ID.
// It calculates the multiplier corresponding to the number of digits beyond the
// 4-digit year prefix, and returns the modulo.
func getTransactionNumber(transactionId int32) int16 {
	multiplier := int32(1)
	temp := transactionId
	for temp > 9999 {
		temp /= 10
		multiplier *= 10
	}
	return int16(transactionId % multiplier)
}

// getTransactionID constructs a Transaction ID from a 4-digit year and sequence number.
// It dynamically shifts the year left by the appropriate multiplier to append the
// sequence number suffix without colliding or leaving gaps.
func getTransactionID(year int16, number int16) int32 {
	multiplier := int32(10000)
	num := int32(number)
	for num >= multiplier {
		multiplier *= 10
	}
	return int32(year)*multiplier + num
}

// DateIntToTime parses an integer date (YYYYMMDD) into time.Time
func DateIntToTime(dateInt int32) (time.Time, error) {
	dateStr := strconv.Itoa(int(dateInt))
	// Parses into UTC by default, zeroing out the time
	return time.Parse("20060102", dateStr)
}

func TimeToDateInt(t time.Time) int {
	dateStr := t.Format("20060102") // Go's reference date format
	dateInt, _ := strconv.Atoi(dateStr)
	return dateInt
}
