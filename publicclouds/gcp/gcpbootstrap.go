package gcp

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"

	"bokforing/storage"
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

	// 4. Grant Secret Manager Secret Accessor to service account on the project
	log.Printf("  Granting secretmanager.secretAccessor to %s on project %s...", serviceAccountEmail, projectID)
	mustRun("gcloud", "projects", "add-iam-policy-binding", projectID,
		"--member=serviceAccount:"+serviceAccountEmail,
		"--role=roles/secretmanager.secretAccessor")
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
