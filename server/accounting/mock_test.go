package accounting

import (
	"github.com/tingdahl/goutils/storage"
)

type mockStorageClient = storage.MockStorageClient

func newMockStorageClient() *mockStorageClient {
	return storage.NewMockStorageClient()
}

func setupAPIEnv(mockStore *mockStorageClient) {
	storage.SetStorageConstructor(func(opts map[string]string) (storage.StorageClient, error) {
		return mockStore, nil
	})
}

