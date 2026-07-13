package scaleway

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	secret "github.com/scaleway/scaleway-sdk-go/api/secret/v1beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
)

const EnvScwRegion = "SCW_REGION"

func GetSecret(ctx context.Context, secretName string) (string, error) {
	client, err := scw.NewClient(
		scw.WithEnv(),
	)
	if err != nil {
		return "", fmt.Errorf("failed to create scaleway client: %w", err)
	}

	api := secret.NewAPI(client)

	// Ensure we have a region set, using SCW_REGION
	regionStr := os.Getenv(EnvScwRegion)
	if regionStr == "" {
		if defaultReg, ok := client.GetDefaultRegion(); ok && defaultReg != "" {
			regionStr = string(defaultReg)
		}
	}
	if regionStr == "" {
		return "", fmt.Errorf("SCW_REGION is not configured in the environment; please set it to your Scaleway Region in your .env file")
	}
	region, err := scw.ParseRegion(regionStr)
	if err != nil {
		return "", fmt.Errorf("failed to parse region: %w", err)
	}

	// Ensure we have a project ID configured
	projectID := os.Getenv("SCW_PROJECT_ID")
	if projectID == "" {
		projectID = os.Getenv("SCW_DEFAULT_PROJECT_ID")
	}
	if projectID == "" {
		if defaultProj, ok := client.GetDefaultProjectID(); ok && defaultProj != "" {
			projectID = defaultProj
		}
	}
	if projectID == "" {
		return "", fmt.Errorf("SCW_PROJECT_ID is not configured in the environment; please set it to your Scaleway Project ID (UUID) in your .env file")
	}

	// Default path and name
	secretPath := ""
	secretNameOnly := secretName

	if strings.Contains(secretName, "/") {
		// Clean and split
		cleaned := strings.TrimSuffix(secretName, "/")
		if lastIdx := strings.LastIndex(cleaned, "/"); lastIdx != -1 {
			secretPath = cleaned[:lastIdx]
			if secretPath == "" {
				secretPath = ""
			} else if !strings.HasPrefix(secretPath, "/") {
				secretPath = "/" + secretPath
			}
			secretNameOnly = cleaned[lastIdx+1:]
		} else {
			// e.g. "/OIDC_CLIENT_SECRET"
			secretPath = ""
			secretNameOnly = strings.TrimPrefix(secretName, "/")
		}
	}

	req := &secret.AccessSecretVersionByPathRequest{
		Region:     region,
		ProjectID:  projectID,
		SecretPath: secretPath,
		SecretName: secretNameOnly,
		Revision:   "latest",
	}

	log.Printf("[Scaleway Secrets] Requesting secret Path: %q, Name: %q, Region: %q, ProjectID: %q", secretPath, secretNameOnly, regionStr, projectID)

	res, err := api.AccessSecretVersionByPath(req, scw.WithContext(ctx))
	if err != nil {
		return "", fmt.Errorf("failed to access secret version by path: %w", err)
	}

	return string(res.Data), nil
}
