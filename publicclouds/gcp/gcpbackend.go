package gcp

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"bokforing/storage"

	gcs "cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
)

const (
	serviceAccountName = "bokforing-storage"
	keyFilePath        = "sa-key.json"
)

func RunBootstrap() {
	log.Println("=== Bokföring Bootstrap ===")

	projectID := mustRun("gcloud", "config", "get-value", "project")
	if projectID == "" {
		log.Fatal("No active gcloud project. Run: gcloud config set project YOUR_PROJECT_ID")
	}
	log.Printf("✓ GCP Project: %s", projectID)

	bucketName := storage.DetermineBucketName()
	log.Printf("  Bucket: %s", bucketName)

	serviceAccountEmail := fmt.Sprintf("%s@%s.iam.gserviceaccount.com", serviceAccountName, projectID)

	// 2. Create service account (idempotent)
	if !serviceAccountExists(projectID) {
		log.Printf("  Creating service account %q...", serviceAccountName)
		mustRun("gcloud", "iam", "service-accounts", "create", serviceAccountName,
			"--display-name=Bokforing Storage Access",
			"--project="+projectID)
		log.Printf("✓ Service account created: %s", serviceAccountEmail)
	} else {
		log.Printf("✓ Service account already exists: %s", serviceAccountEmail)
	}

	// 3. Create GCS bucket (idempotent)
	if !bucketExists(bucketName) {
		log.Printf("  Creating bucket gs://%s...", bucketName)
		mustRun("gcloud", "storage", "buckets", "create", "gs://"+bucketName,
			"--project="+projectID,
			"--location=eu",
			"--uniform-bucket-level-access")
		log.Printf("✓ Bucket created: gs://%s", bucketName)
	} else {
		log.Printf("✓ Bucket already exists: gs://%s", bucketName)
	}

	// 4. Grant Storage Object Admin to service account on the bucket
	log.Printf("  Granting storage.objectAdmin to %s on gs://%s...", serviceAccountEmail, bucketName)
	mustRun("gcloud", "storage", "buckets", "add-iam-policy-binding", "gs://"+bucketName,
		"--member=serviceAccount:"+serviceAccountEmail,
		"--role=roles/storage.objectAdmin")
	log.Printf("✓ IAM binding set")

	// 5. Download service account key (if not already present)
	if _, err := os.Stat(keyFilePath); os.IsNotExist(err) {
		log.Printf("  Generating key file %s...", keyFilePath)
		mustRun("gcloud", "iam", "service-accounts", "keys", "create", keyFilePath,
			"--iam-account="+serviceAccountEmail,
			"--project="+projectID)
		log.Printf("✓ Key file created: %s", keyFilePath)
	} else {
		log.Printf("✓ Key file already exists: %s", keyFilePath)
	}

	// Summary
	log.Println("")
	log.Println("=== Bootstrap Complete ===")
	log.Println("Add the following to your .env file:")
	log.Println("")
	log.Printf("  export GOOGLE_APPLICATION_CREDENTIALS=%s", keyFilePath)
	log.Println("")
	log.Printf("Make sure %s is in your .gitignore!", keyFilePath)
}

// mustRun executes a command and returns trimmed stdout. Fatals on error.
func mustRun(name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		log.Fatalf("Command failed: %s %s\n  Error: %v", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out))
}

// serviceAccountExists checks if the service account already exists in the project.
func serviceAccountExists(projectID string) bool {
	cmd := exec.Command("gcloud", "iam", "service-accounts", "describe",
		fmt.Sprintf("%s@%s.iam.gserviceaccount.com", serviceAccountName, projectID),
		"--project="+projectID)
	return cmd.Run() == nil
}

// bucketExists checks if a GCS bucket already exists.
func bucketExists(bucketName string) bool {
	cmd := exec.Command("gcloud", "storage", "buckets", "describe", "gs://"+bucketName)
	return cmd.Run() == nil
}

func Init() error {
	storage.SetStorageConstructor(NewGoogleStorageClient)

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

	log.Printf("Storage initialized: bucket %q verified (exists, read/write OK)", storage.BucketName)
	return nil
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
