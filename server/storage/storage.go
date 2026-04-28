package storage

import (
	"context"
	"errors"
	"os"
)

type StorageClient interface {
	GetCurrentGeneration(ctx context.Context, bucket string, object string) (int64, error)
	WriteObject(ctx context.Context, bucket string, object string, data []byte) (int64, error)
	WriteObjectIfGenerationMatch(ctx context.Context, bucket string, object string, data []byte, generation int64) (int64, error)
	ReadObject(ctx context.Context, bucket string, object string) ([]byte, int64, error)
	GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error)
	DeleteObject(ctx context.Context, bucket string, object string) error
	ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error)
}

var GenerationError = errors.New("generation mismatch")

var (
	Environment string
	BucketName  string
	constructor func() (StorageClient, error)
)

func NewStorageClient() (StorageClient, error) {
	return constructor()
}

func SetStorageConstructor(c func() (StorageClient, error)) {
	constructor = c
}

func DetermineBucketName() string {
	Environment = os.Getenv("ENVIRONMENT")
	if Environment == "" {
		Environment = "dev"
	}
	return Environment + "-kvittoburken"
}

func Init() error {
	BucketName = DetermineBucketName()
	return nil
}
