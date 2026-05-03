package gcp

import (
	"context"
	"fmt"
	"io"
	"strconv"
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

func (g *GoogleStorageClient) GetCurrentRevision(ctx context.Context, bucket string, object string) (string, error) {
	objectHandle := g.client.Bucket(bucket).Object(object)
	attrs, err := objectHandle.Attrs(ctx)
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(attrs.Generation, 10), nil
}

func (g *GoogleStorageClient) WriteObject(ctx context.Context, bucket string, file string, data []byte) (string, error) {
	object := g.client.Bucket(bucket).Object(file)
	writer := object.NewWriter(context.Background())
	if _, err := writer.Write(data); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	return strconv.FormatInt(writer.Attrs().Generation, 10), nil
}

func (g *GoogleStorageClient) WriteObjectIfRevisionMatch(ctx context.Context, bucket string, file string, data []byte, revision string) (string, error) {
	object := g.client.Bucket(bucket).Object(file)
	var cond gcs.Conditions
	var gen int64
	var err error
	if revision != "" {
		gen, err = strconv.ParseInt(revision, 10, 64)
		if err != nil {
			return "", fmt.Errorf("invalid revision: %w", err)
		}
	}

	if gen > 0 {
		cond = gcs.Conditions{GenerationMatch: gen}
	} else {
		cond = gcs.Conditions{DoesNotExist: true}
	}

	writer := object.If(cond).NewWriter(context.Background())
	if _, err := writer.Write(data); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		if e, ok := err.(*googleapi.Error); ok && e.Code == 412 {
			return "", storage.RevisionWriteError
		}
		return "", err
	}
	return strconv.FormatInt(writer.Attrs().Generation, 10), nil
}

func (g *GoogleStorageClient) ReadObject(ctx context.Context, bucket string, file string) ([]byte, string, error) {
	object := g.client.Bucket(bucket).Object(file)
	reader, err := object.NewReader(ctx)
	if err != nil {
		return nil, "", err
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, "", err
	}
	return data, strconv.FormatInt(reader.Attrs.Generation, 10), nil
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
