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


