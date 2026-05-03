package storage

import (
	"context"
	"errors"
	"os"
)

type StorageClient interface {
	GetCurrentRevision(ctx context.Context, bucket string, object string) (string, error)
	WriteObject(ctx context.Context, bucket string, object string, data []byte) (string, error)
	WriteObjectIfRevisionMatch(ctx context.Context, bucket string, object string, data []byte, revision string) (string, error)
	ReadObject(ctx context.Context, bucket string, object string) ([]byte, string, error)
	GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error)
	DeleteObject(ctx context.Context, bucket string, object string) error
	ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error)
}

const NoRevision = ""

var (
	RevisionWriteError = errors.New("Failed to write to storage because the data has been updated by someone else.")
	WriteFailedError   = errors.New("Failed to write to storage. Please try again.")
)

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

const EnvEnvironment = "ENVIRONMENT"

func DetermineBucketName() string {
	Environment = os.Getenv(EnvEnvironment)
	if Environment == "" {
		Environment = "dev"
	}
	return Environment + "-kvittoburken"
}

func Init() error {
	BucketName = DetermineBucketName()
	return nil
}
