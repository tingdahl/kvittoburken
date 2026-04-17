package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
)

type StorageClient interface {
	GetCurrentGeneration(ctx context.Context, bucket string, object string) (int64, error)
	WriteObject(ctx context.Context, bucket string, object string, data []byte) (int64, error)
	WriteObjectIfGenerationMatch(ctx context.Context, bucket string, object string, data []byte, generation int64) (int64, error)
	ReadObject(ctx context.Context, bucket string, object string) ([]byte, int64, error)
	GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error)
}

var GenerationError = errors.New("generation mismatch")

var (
	Environment string
	BucketName  string
)

func DetermineBucketName() string {
	Environment = os.Getenv("ENVIRONMENT")
	if Environment == "" {
		Environment = "dev"
	}
	return Environment + "-kvittoburken"
}

func Init() error {
	BucketName = DetermineBucketName()

	// Validate credentials are available
	credsFile := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")
	if credsFile == "" {
		return fmt.Errorf("GOOGLE_APPLICATION_CREDENTIALS not set — point it to a service account JSON key file")
	}
	log.Printf("Using GCS credentials from: %s", credsFile)

	// Verify bucket exists and we have RW permissions
	ctx := context.Background()
	client, err := storage.NewClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create storage client: %w", err)
	}
	defer client.Close()

	bucket := client.Bucket(BucketName)

	// Probe write permission
	probeObject := bucket.Object(".health-check")
	writer := probeObject.NewWriter(ctx)
	if _, err := writer.Write([]byte("ok")); err != nil {
		return fmt.Errorf("bucket %q write check failed: %w", BucketName, err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("bucket %q write check failed: %w", BucketName, err)
	}

	// Probe read permission
	reader, err := probeObject.NewReader(ctx)
	if err != nil {
		return fmt.Errorf("bucket %q read check failed: %w", BucketName, err)
	}
	reader.Close()

	log.Printf("Storage initialized: bucket %q verified (exists, read/write OK)", BucketName)
	return nil
}

func GetBucketName() string {
	return BucketName
}

type GoogleStorageClient struct {
	client *storage.Client
}

func NewGoogleStorageClient() (*GoogleStorageClient, error) {
	ctx := context.Background()
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create storage client: %w", err)
	}
	return &GoogleStorageClient{client: client}, nil
}

func (g *GoogleStorageClient) GetCurrentGeneration(ctx context.Context, bucket string, object string) (int64, error) {
	objectHandle := g.client.Bucket(bucket).Object(object)
	attrs, err := objectHandle.Attrs(ctx)
	if err != nil {
		return -1, err
	}
	return attrs.Generation, nil
}

func (g *GoogleStorageClient) WriteObject(ctx context.Context, bucket string, file string, data []byte) (int64, error) {
	object := g.client.Bucket(bucket).Object(file)
	writer := object.NewWriter(context.Background())
	if _, err := writer.Write(data); err != nil {
		return -1, err
	}
	if err := writer.Close(); err != nil {
		return -1, err
	}
	return writer.Attrs().Generation, nil
}

func (g *GoogleStorageClient) WriteObjectIfGenerationMatch(ctx context.Context, bucket string, file string, data []byte, generation int64) (int64, error) {
	object := g.client.Bucket(bucket).Object(file)
	var cond storage.Conditions
	if generation > 0 {
		cond = storage.Conditions{GenerationMatch: generation}
	} else {
		cond = storage.Conditions{DoesNotExist: true}
	}

	writer := object.If(cond).NewWriter(context.Background())
	if _, err := writer.Write(data); err != nil {
		return -1, err
	}
	if err := writer.Close(); err != nil {
		if e, ok := err.(*googleapi.Error); ok && e.Code == 412 {
			return -1, GenerationError
		}
		return -1, err
	}
	return writer.Attrs().Generation, nil
}

func (g *GoogleStorageClient) ReadObject(ctx context.Context, bucket string, file string) ([]byte, int64, error) {
	object := g.client.Bucket(bucket).Object(file)
	reader, err := object.NewReader(ctx)
	if err != nil {
		return nil, -1, err
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, -1, err
	}
	return data, reader.Attrs.Generation, nil
}

func (g *GoogleStorageClient) GetObjectLink(ctx context.Context, bucket string, object string, duration int, IPAddress string) (string, error) {
	bucketHandle := g.client.Bucket(bucket)
	opts := &storage.SignedURLOptions{
		Scheme:  storage.SigningSchemeV4,
		Method:  "GET",
		Expires: time.Now().Add(time.Duration(duration) * time.Second),
	}

	return bucketHandle.SignedURL(object, opts)
}
