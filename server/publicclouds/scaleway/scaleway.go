package scaleway

import (
	"errors"
	"os"

	"bokforing/common"
	"bokforing/storage/s3"
)

const ProviderName = "scaleway"

func Init() error {
	cfg := common.Config()
	accessKey := cfg.GetSCWAccessKey()
	if accessKey == "" {
		return errors.New("SCW_ACCESS_KEY environment variable is required for Scaleway backend")
	}
	secretKey := cfg.GetSCWSecretKey()
	if secretKey == "" {
		return errors.New("SCW_SECRET_KEY environment variable is required for Scaleway backend")
	}
	region := cfg.GetS3Region()
	if region == "" {
		return errors.New("S3_REGION (or SCW_REGION / SCW_DEFAULT_ZONE) environment variable is required for Scaleway backend")
	}

	// Map SCW credentials to AWS environment variables so S3 client can load them standardly
	os.Setenv("AWS_ACCESS_KEY_ID", accessKey)
	os.Setenv("AWS_SECRET_ACCESS_KEY", secretKey)

	endpoint := cfg.GetS3Endpoint()
	if endpoint == "" {
		endpoint = "https://s3." + region + ".scw.cloud"
	}

	// Delegate the storage implementation to the S3 standard backend
	return s3.Init(region, endpoint)
}
