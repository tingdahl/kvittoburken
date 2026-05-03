package gcp

import (
	"context"
	"fmt"
	"os"

	"cloud.google.com/go/compute/metadata"
	"golang.org/x/oauth2/google"
)

var gcpProjectID string

const (
	EnvGoogleCloudProject = "GOOGLE_CLOUD_PROJECT"
	EnvGcloudProject      = "GCLOUD_PROJECT"
)

func determineGCPProjectID() error {
	// determineGCPProjectID attempts to find the GCP project ID automatically.
	ctx := context.Background()
	var projectID string
	var err error
	if metadata.OnGCE() {
		projectID, err = metadata.ProjectIDWithContext(ctx)
		if err == nil && projectID != "" {
			gcpProjectID = projectID
			return nil
		}
	}

	// 2. Check Application Default Credentials (Works locally if configured)
	creds, err := google.FindDefaultCredentials(ctx)
	if err == nil && creds.ProjectID != "" {
		gcpProjectID = creds.ProjectID
		return nil
	}

	// 3. Fallback to common Environment Variables (If all else fails)
	if projectID := os.Getenv(EnvGoogleCloudProject); projectID != "" {
		gcpProjectID = projectID
		return nil
	}
	if projectID := os.Getenv(EnvGcloudProject); projectID != "" {
		gcpProjectID = projectID
		return nil
	}

	return fmt.Errorf("unable to determine GCP project ID from metadata, ADC, or environment variables")
}
