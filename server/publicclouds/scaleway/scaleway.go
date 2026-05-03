package scaleway

import (
	"os"

	"bokforing/secrets"
	"bokforing/storage/s3"
)

const ProviderName = "scaleway"

func Init() error {
	region := os.Getenv(s3.EnvS3Region)
	if region == "" {
		region = "fr-par"
	}
	endpoint := os.Getenv(s3.EnvS3Endpoint)
	
	secrets.SetHandler(GetSecret)

	// Delegate the storage implementation to the S3 standard backend
	return s3.Init(region, endpoint)
}
