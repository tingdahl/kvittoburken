package scaleway

import (
	"errors"
	"os"

	"bokforing/secrets"
	"bokforing/storage/s3"
)

const ProviderName = "scaleway"

func Init() error {
	accessKey := os.Getenv("SCW_ACCESS_KEY")
	if accessKey == "" {
		return errors.New("SCW_ACCESS_KEY environment variable is required for Scaleway backend")
	}
	secretKey := os.Getenv("SCW_SECRET_KEY")
	if secretKey == "" {
		return errors.New("SCW_SECRET_KEY environment variable is required for Scaleway backend")
	}
	region := os.Getenv("S3_REGION")
	if region == "" {
		return errors.New("S3_REGION environment variable is required for Scaleway backend")
	}

	// Map SCW credentials to AWS environment variables so S3 client can load them standardly
	os.Setenv("AWS_ACCESS_KEY_ID", accessKey)
	os.Setenv("AWS_SECRET_ACCESS_KEY", secretKey)

	endpoint := os.Getenv(s3.EnvS3Endpoint)
	if endpoint == "" {
		endpoint = "https://s3." + region + ".scw.cloud"
	}
	
	secrets.SetHandler(GetSecret)

	// Delegate the storage implementation to the S3 standard backend
	return s3.Init(region, endpoint)
}
