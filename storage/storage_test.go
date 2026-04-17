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
	generation1, err := client.WriteObject(ctx, bucketName, objectName, data1)
	if err != nil {
		t.Fatalf("WriteObject failed: %v", err)
	}
	if generation1 <= 0 {
		t.Fatalf("WriteObject returned invalid generation: %v", generation1)
	}

	// 2. ReadObject
	readData, readGeneration, err := client.ReadObject(ctx, bucketName, objectName)
	if err != nil {
		t.Fatalf("ReadObject failed: %v", err)
	}
	if readGeneration != generation1 {
		t.Fatalf("ReadObject returned mismatched generation. Expected %d, got %d", generation1, readGeneration)
	}
	if !bytes.Equal(readData, data1) {
		t.Fatalf("ReadObject content mismatch. Expected %s, got %s", data1, readData)
	}

	// 3. GetCurrentGeneration
	currentGen, err := client.GetCurrentGeneration(ctx, bucketName, objectName)
	if err != nil {
		t.Fatalf("GetCurrentGeneration failed: %v", err)
	}
	if currentGen != generation1 {
		t.Fatalf("GetCurrentGeneration mismatch. Expected %d, got %d", generation1, currentGen)
	}

	// 4. WriteObjectIfGenerationMatch (Failure Case)
	badGeneration := generation1 - 1
	_, err = client.WriteObjectIfGenerationMatch(ctx, bucketName, objectName, data2, badGeneration)
	if err == nil {
		t.Fatal("WriteObjectIfGenerationMatch should have failed with bad generation, but it succeeded")
	}
	if !errors.Is(err, GenerationError) && err != GenerationError {
		t.Fatalf("Expected GenerationError, but got: %v", err)
	}

	// 5. WriteObjectIfGenerationMatch (Success Case)
	generation2, err := client.WriteObjectIfGenerationMatch(ctx, bucketName, objectName, data2, generation1)
	if err != nil {
		t.Fatalf("WriteObjectIfGenerationMatch failed when expected to succeed: %v", err)
	}
	if generation2 == generation1 {
		t.Fatalf("WriteObjectIfGenerationMatch did not increment or alter generation.")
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
