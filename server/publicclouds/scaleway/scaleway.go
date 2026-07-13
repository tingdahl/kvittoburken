package scaleway

import (
	"os"

	"bokforing/secrets"
	"bokforing/storage/s3"
)

const ProviderName = "scaleway"

func Init() error {
	// Map SCW credentials to AWS environment variables so S3 client can load them standardly
	if accessKey := os.Getenv("SCW_ACCESS_KEY"); accessKey != "" {
		os.Setenv("AWS_ACCESS_KEY_ID", accessKey)
	}
	if secretKey := os.Getenv("SCW_SECRET_KEY"); secretKey != "" {
		os.Setenv("AWS_SECRET_ACCESS_KEY", secretKey)
	}

	region := os.Getenv(s3.EnvS3Region)
	if region == "" {
		region = "fr-par"
	}
	endpoint := os.Getenv(s3.EnvS3Endpoint)
	
	secrets.SetHandler(GetSecret)

	// Delegate the storage implementation to the S3 standard backend
	return s3.Init(region, endpoint)
}
