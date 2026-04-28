package transactions

import (
	"errors"
	"log/slog"
	"sync"

	"bokforing/protodb"
	"bokforing/storage"

	"google.golang.org/protobuf/proto"
)

var GenerationWriteError = errors.New("Failed to write to storage. Please try again.")

var (
	transactions     Transactions
	transactionsOnce sync.Once
)

func GetTransactions(companyId string) *Transactions {
	transactionsOnce.Do(func() {
		client, err := storage.NewStorageClient()
		if err != nil {
			slog.Error("Failed to create storage client for transactions", "error", err)
		}
		transactions.Storage = client
		transactions.BucketName = storage.BucketName
		transactions.ObjectName = "transactions.pb"
		transactions.Handler = &transactions
		transactions.UpdateFromStorage()
	})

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
