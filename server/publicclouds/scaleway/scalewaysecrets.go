package scaleway

import (
	"context"
	"fmt"
	"os"

	secret "github.com/scaleway/scaleway-sdk-go/api/secret/v1beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
)

const EnvScwDefaultRegion = "SCW_DEFAULT_REGION"

func GetSecret(ctx context.Context, secretName string) (string, error) {
	client, err := scw.NewClient(
		scw.WithEnv(),
	)
	if err != nil {
		return "", fmt.Errorf("failed to create scaleway client: %w", err)
	}

	api := secret.NewAPI(client)
	
	// Ensure we have a region set, defaults to fr-par if not configured
	regionStr := os.Getenv(EnvScwDefaultRegion)
	if regionStr == "" {
		regionStr = "fr-par"
	}
	region, err := scw.ParseRegion(regionStr)
	if err != nil {
		return "", fmt.Errorf("failed to parse region: %w", err)
	}

	req := &secret.AccessSecretVersionRequest{
		Region:   region,
		SecretID: secretName,
		Revision: "latest",
	}

	res, err := api.AccessSecretVersion(req, scw.WithContext(ctx))
	if err != nil {
		return "", fmt.Errorf("failed to access secret version: %w", err)
	}

	return string(res.Data), nil
}
