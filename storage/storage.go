package storage

import (
	"context"
	"errors"
	"io"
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

func Init() error {
	Environment = os.Getenv("ENVIRONMENT")
	if Environment == "" {
		Environment = "dev"
	}
	BucketName = Environment + "-kvittoburken"
	return nil
}

func GetBucketName() string {
	return BucketName
}

type GoogleStorageClient struct {
	client *storage.Client
}

func NewGoogleStorageClient() *GoogleStorageClient {
	ctx := context.Background()
	client, _ := storage.NewClient(ctx)
	return &GoogleStorageClient{client: client}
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
	writer := object.If(storage.Conditions{GenerationMatch: generation}).NewWriter(context.Background())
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
