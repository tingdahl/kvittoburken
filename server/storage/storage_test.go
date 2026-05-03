package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestStorageLifecycle(t *testing.T) {
	t.Parallel()

	bucketName := os.Getenv("TEST_BUCKET_NAME")
	if bucketName == "" {
		t.Skip("Skipping integration tests: TEST_BUCKET_NAME environment variable is not set")
	}

	ctx := context.Background()
	client, err := NewStorageClient()
	if err != nil {
		t.Fatalf("Failed to create storage client: %v", err)
	}

	objectName := fmt.Sprintf("integration_test_%d.txt", time.Now().UnixNano())
	data1 := []byte("hello integration test")
	data2 := []byte("hello updated test")

	// 1. WriteObject
	revision1, err := client.WriteObject(ctx, bucketName, objectName, data1)
	if err != nil {
		t.Fatalf("WriteObject failed: %v", err)
	}
	if revision1 == "" {
		t.Fatalf("WriteObject returned invalid revision: %v", revision1)
	}

	// 2. ReadObject
	readData, readRevision, err := client.ReadObject(ctx, bucketName, objectName)
	if err != nil {
		t.Fatalf("ReadObject failed: %v", err)
	}
	if readRevision != revision1 {
		t.Fatalf("ReadObject returned mismatched revision. Expected %s, got %s", revision1, readRevision)
	}
	if !bytes.Equal(readData, data1) {
		t.Fatalf("ReadObject content mismatch. Expected %s, got %s", data1, readData)
	}

	// 3. GetCurrentRevision
	currentRev, err := client.GetCurrentRevision(ctx, bucketName, objectName)
	if err != nil {
		t.Fatalf("GetCurrentRevision failed: %v", err)
	}
	if currentRev != revision1 {
		t.Fatalf("GetCurrentRevision mismatch. Expected %s, got %s", revision1, currentRev)
	}

	// 4. WriteObjectIfRevisionMatch (Failure Case)
	badRevision := revision1 + "_bad"
	_, err = client.WriteObjectIfRevisionMatch(ctx, bucketName, objectName, data2, badRevision)
	if err == nil {
		t.Fatal("WriteObjectIfRevisionMatch should have failed with bad revision, but it succeeded")
	}
	if !errors.Is(err, RevisionWriteError) && err != RevisionWriteError {
		t.Fatalf("Expected RevisionWriteError, but got: %v", err)
	}

	// 5. WriteObjectIfRevisionMatch (Success Case)
	revision2, err := client.WriteObjectIfRevisionMatch(ctx, bucketName, objectName, data2, revision1)
	if err != nil {
		t.Fatalf("WriteObjectIfRevisionMatch failed when expected to succeed: %v", err)
	}
	if revision2 == revision1 {
		t.Fatalf("WriteObjectIfRevisionMatch did not increment or alter revision.")
	}

	// 6. GetObjectLink (Signed URL)
	url, err := client.GetObjectLink(ctx, bucketName, objectName, 3600, "")
	if err != nil {
		t.Fatalf("GetObjectLink failed: %v", err)
	}
	if url == "" {
		t.Fatal("GetObjectLink returned empty URL")
	}
	t.Logf("Generated signed test URL successfully: %s", url)

	// Clean up natively (direct call since Delete isn't exposed yet into Interface)
	defer func() {
		_ = client.DeleteObject(ctx, bucketName, objectName)
	}()
}
