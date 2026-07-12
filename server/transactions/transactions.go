package transactions

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"bokforing/companies"
	"bokforing/docstore"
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


// Stubs for fetching/adding etc.
func (t *Transactions) GetAll() []*TransactionRowProto {
	t.Rwlock.RLock()
	defer t.Rwlock.RUnlock()
	return t.transactionsProto.Rows
}

func (t *Transactions) AddTransactionRow(ctx context.Context, newTransaction *Transaction) (int32, error) {
	var transactionId int32
	err := t.Update(ctx, func(msg proto.Message) error {
		txProto := msg.(*TransactionTableProto)

		// Figure out transactionID
		date, err := dateIntToTime(newTransaction.rowProto.DateId)
		if err != nil {
			return err
		}

		year := date.Year()

		highestNum := int16(0)
		for _, existingTransaction := range txProto.Rows {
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

		newTransaction.rowProto.TransactionId = getTransactionID(int16(year), highestNum+1)
		newTransaction.rowProto.CreatedAtUnixMs = time.Now().UnixMilli()
		newTransaction.rowProto.UpdatedAtUnixMs = newTransaction.rowProto.CreatedAtUnixMs
		transactionId = newTransaction.rowProto.TransactionId

		txProto.Rows = append(txProto.Rows, newTransaction.rowProto)
		return nil
	})
	if err != nil {
		return -1, err
	}

	return transactionId, nil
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


