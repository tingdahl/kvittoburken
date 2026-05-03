package gcp

import (
	"context"
	"fmt"
	"log/slog"

	"bokforing/secrets"
	"bokforing/storage"

	gcs "cloud.google.com/go/storage"
)

const ProviderName = "gcp"

func Init() error {
	if err := determineGCPProjectID(); err != nil {
		return fmt.Errorf("failed to determine GCP project ID: %w", err)
	}

	storage.SetStorageConstructor(NewGoogleStorageClient)
	secrets.SetHandler(GetSecret)

	return verifyStorage()
}

func verifyStorage() error {
	// Verify bucket exists and we have RW permissions
	ctx := context.Background()
	client, err := gcs.NewClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create storage client: %w", err)
	}
	defer client.Close()

	bucket := client.Bucket(storage.BucketName)

	// Probe write permission
	probeObject := bucket.Object(".health-check")
	writer := probeObject.NewWriter(ctx)
	if _, err := writer.Write([]byte("ok")); err != nil {
		return fmt.Errorf("bucket %q write check failed: %w", storage.BucketName, err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("bucket %q write check failed: %w", storage.BucketName, err)
	}

	// Probe read permission
	reader, err := probeObject.NewReader(ctx)
	if err != nil {
		return fmt.Errorf("bucket %q read check failed: %w", storage.BucketName, err)
	}
	reader.Close()

	slog.Info("Storage initialized", "bucket", storage.BucketName, "verified", true)
	return nil
}
