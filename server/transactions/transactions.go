package transactions

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"bokforing/companies"
	"bokforing/protodb"
	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

func CreateTransactions(ctx context.Context, companyId string) *Transactions {
	var transactions Transactions
	client, err := storage.NewStorageClient()
	if err != nil {
		slog.Error("Failed to create storage client for transactions", "error", err)
	}
	transactions.Storage = client
	transactions.BucketName = storage.BucketName
	transactions.ObjectName = companies.TransactionsObjectName(companyId)
	transactions.Handler = &transactions
	transactions.UpdateFromStorage()

	return &transactions
}

type Transactions struct {
	protodb.DBBase
	transactionsProto TransactionTableProto
}

type Transaction struct {
	rowProto *TransactionRowProto
}

func (t *Transactions) ReadFromProto(data []byte) error {
	return proto.Unmarshal(data, &t.transactionsProto)
}

// Stubs for fetching/adding etc.
func (t *Transactions) GetAll() []*TransactionRowProto {
	t.Rwlock.RLock()
	defer t.Rwlock.RUnlock()
	return t.transactionsProto.Rows
}

func (t *Transactions) AddTransactionRow(ctx context.Context, newTransaction *Transaction) (int32, error) {

	updater := &AddTransactionRowUpdater{
		transactions:      t,
		newTransactionRow: newTransaction,
	}

	err := t.UpdateDatabase(ctx, updater)
	if err != nil {
		return -1, err
	}

	return updater.newTransactionRow.TransactionId, nil
}

func getTransactionYear(transactionId int32) int16 {
	for transactionId > 9999 {
		transactionId /= 10000
	}
	return int16(transactionId)
}

func getTransactionNumber(transactionId int32) int16 {
	multiplier := int32(1)
	temp := transactionId
	for temp > 9999 {
		temp /= 10000
		multiplier *= 10000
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

// Integer (YYYYMMDD) -> Date
func dateIntToTime(dateInt int32) (time.Time, error) {
	dateStr := strconv.Itoa(int(dateInt))
	// Parses into UTC by default, zeroing out the time
	return time.Parse("20060102", dateStr)
}

func timeToDateInt(t time.Time) int {
	dateStr := t.Format("20060102") // Go's reference date format
	dateInt, _ := strconv.Atoi(dateStr)
	return dateInt
}

type AddTransactionRowUpdater struct {
	transactions      *Transactions
	newTransactionRow *TransactionRowProto
}

func (tm *AddTransactionRowUpdater) GetUpdatedProtoBuf() ([]byte, error) {
	//Figure out transactionID
	date, err := dateIntToTime(tm.newTransactionRow.DateId)
	if err != nil {
		return nil, err
	}

	year := date.Year()

	highestNum := int16(0)
	for _, existingTransaction := range tm.transactions.transactionsProto.Rows {
		transactionDate, err := dateIntToTime(existingTransaction.DateId)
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

	tm.newTransactionRow.TransactionId = getTransactionID(int16(year), highestNum+1)
	tm.newTransactionRow.CreatedAtUnixMs = time.Now().UnixMilli()
	tm.newTransactionRow.UpdatedAtUnixMs = tm.newTransactionRow.CreatedAtUnixMs

	//Make copies of all rows in current transaction table, add the new Row
	newRows := make([]*TransactionRowProto, 0, len(tm.transactions.transactionsProto.Rows)+1)
	newRows = append(newRows, tm.transactions.transactionsProto.Rows...)
	newRows = append(newRows, tm.newTransactionRow)

	newTransactionsProto := TransactionTableProto{
		Rows: newRows,
	}

	return proto.Marshal(&newTransactionsProto)
}
