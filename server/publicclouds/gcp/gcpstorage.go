package gcp

import (
	"context"
	"fmt"
	"io"
	"time"

	"bokforing/storage"

	gcs "cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/iterator"
)

func (g *GoogleStorageClient) ListPrefixes(ctx context.Context, bucket string, prefix string, delimiter string) ([]string, error) {
	var prefixes []string
	it := g.client.Bucket(bucket).Objects(ctx, &gcs.Query{
		Prefix:    prefix,
		Delimiter: delimiter,
	})
	for {
		attrs, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		if attrs.Prefix != "" {
			prefixes = append(prefixes, attrs.Prefix)
		}
	}
	return prefixes, nil
}

type GoogleStorageClient struct {
	client *gcs.Client
}

func NewGoogleStorageClient() (storage.StorageClient, error) {
	ctx := context.Background()
	client, err := gcs.NewClient(ctx)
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
	var cond gcs.Conditions
	if generation > 0 {
		cond = gcs.Conditions{GenerationMatch: generation}
	} else {
		cond = gcs.Conditions{DoesNotExist: true}
	}

	writer := object.If(cond).NewWriter(context.Background())
	if _, err := writer.Write(data); err != nil {
		return -1, err
	}
	if err := writer.Close(); err != nil {
		if e, ok := err.(*googleapi.Error); ok && e.Code == 412 {
			return -1, storage.GenerationError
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
	opts := &gcs.SignedURLOptions{
		Scheme:  gcs.SigningSchemeV4,
		Method:  "GET",
		Expires: time.Now().Add(time.Duration(duration) * time.Second),
	}

	return bucketHandle.SignedURL(object, opts)
}

func (g *GoogleStorageClient) DeleteObject(ctx context.Context, bucket string, object string) error {
	objectHandle := g.client.Bucket(bucket).Object(object)
	return objectHandle.Delete(ctx)
}
