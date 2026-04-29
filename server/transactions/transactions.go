package transactions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"bokforing/companies"
	"bokforing/protodb"
	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

var GenerationWriteError = errors.New("Failed to write to storage. Please try again.")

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
	transactions TransactionTable
}

type Transaction struct {
	data *TransactionRow
}

func (t *Transactions) ReadFromProto(data []byte) error {
	return proto.Unmarshal(data, &t.transactions)
}

// Stubs for fetching/adding etc.
func (t *Transactions) GetAll() []*TransactionRow {
	t.Rwlock.RLock()
	defer t.Rwlock.RUnlock()
	return t.transactions.Rows
}

func (t *Transactions) AddTransaction(ctx context.Context, newTransaction *TransactionRow) (int32, error) {
	//Figure out transactionID
	date, err := dateIntToTime(newTransaction.DateId)
	if err != nil {
		return -1, err
	}

	year := date.Year()

	t.Rwlock.Lock()
	defer t.Rwlock.Unlock()

	for i := 0; i < 100; i++ {
		if err := t.UpdateFromStorage(); err != nil {
			return -1, fmt.Errorf("company transactions not found: %w", err)
		}

		highestNum := int16(0)
		for _, existingTransaction := range t.transactions.Rows {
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

			newTransaction.TransactionId = getTransactionID(int16(year), highestNum+1)
			newTransaction.CreatedAtUnixMs = time.Now().UnixMilli()
			newTransaction.UpdatedAtUnixMs = newTransaction.CreatedAtUnixMs

			newRows := make([]*TransactionRow, 0, len(t.transactions.Rows)+1)
			newRows = append(newRows, t.transactions.Rows...)
			newRows = append(newRows, newTransaction)

			newTransactions := TransactionTable{
				Rows: newRows,
			}

			marshaled, err := proto.Marshal(&newTransactions)
			if err != nil {
				return -1, fmt.Errorf("failed to marshal transactions: %w", err)
			}

			_, err = t.Storage.WriteObjectIfGenerationMatch(ctx, t.BucketName, t.ObjectName, marshaled, t.Generation)
			if err != nil {
				if err == storage.GenerationError {
					continue
				}

				return -1, fmt.Errorf("failed to write transactions: %w", err)
			}

			return newTransaction.TransactionId, nil
		}
	}

	return -1, GenerationWriteError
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
