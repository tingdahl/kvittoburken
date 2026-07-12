package scaleway

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	iam "github.com/scaleway/scaleway-sdk-go/api/iam/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"

	"bokforing/storage"
	mystorage "bokforing/storage/s3"
)

const appName = "bokforing-storage"

func RunBootstrap() {
	log.Println("=== Scaleway Bootstrap ===")

	client, err := scw.NewClient(
		scw.WithEnv(),
	)
	if err != nil {
		log.Fatalf("Failed to initialize Scaleway client. Ensure SCW_ACCESS_KEY, SCW_SECRET_KEY, and SCW_DEFAULT_ORGANIZATION_ID are set: %v", err)
	}

	orgID, ok := client.GetDefaultOrganizationID()
	if !ok {
		log.Fatal("No SCW_DEFAULT_ORGANIZATION_ID found in environment. Please set it.")
	}
	log.Printf("✓ Target Organization ID: %s", orgID)

	projectID, ok := client.GetDefaultProjectID()
	if !ok {
		log.Fatal("No SCW_DEFAULT_PROJECT_ID found in environment. Please set it.")
	}
	log.Printf("✓ Target Project ID: %s", projectID)

	iamAPI := iam.NewAPI(client)

	log.Printf("  Finding or creating IAM application %q...", appName)

	listResp, err := iamAPI.ListApplications(&iam.ListApplicationsRequest{
		OrganizationID: orgID,
		Name:           scw.StringPtr(appName),
	})
	if err != nil {
		log.Fatalf("Failed to list IAM applications: %v", err)
	}

	var appID string
	if listResp.TotalCount > 0 {
		appID = listResp.Applications[0].ID
		log.Printf("✓ IAM application found: %s", appID)
	} else {
		appResp, err := iamAPI.CreateApplication(&iam.CreateApplicationRequest{
			OrganizationID: orgID,
			Name:           appName,
		})
		if err != nil {
			log.Fatalf("Failed to create IAM application: %v", err)
		}
		appID = appResp.ID
		log.Printf("✓ IAM application created: %s", appID)
	}

	log.Printf("  Creating new API Key for application %s...", appID)
	apiKeyResp, err := iamAPI.CreateAPIKey(&iam.CreateAPIKeyRequest{
		ApplicationID: scw.StringPtr(appID),
		Description:   "Bokforing Storage API Key",
		ExpiresAt:     scw.TimePtr(time.Now().AddDate(0, 6, 0)),
	})
	if err != nil {
		log.Fatalf("Failed to create API key: %v", err)
	}

	log.Printf("✓ API Key created!")

	log.Printf("  Creating IAM Policy for runtime application...")
	policyResp, err := iamAPI.CreatePolicy(&iam.CreatePolicyRequest{
		Name:           "bokforing-runtime-policy",
		Description:    "Grants read-only access to secrets and full access to Object Storage",
		OrganizationID: orgID,
		ApplicationID:  scw.StringPtr(appID),
		Rules: []*iam.RuleSpecs{
			{
				// Changed "SecretManagerSecretAccessor" to "SecretManagerReadOnly"
				PermissionSetNames: &[]string{"SecretManagerReadOnly", "ObjectStorageFullAccess"},
				ProjectIDs:         &[]string{projectID},
			},
		},
	})
	if err != nil {
		log.Printf("  ⚠️ Failed to create IAM policy: %v (You may need to manually configure it in the console)", err)
	} else {
		log.Printf("✓ IAM Policy created: %s", policyResp.ID)
	}

	// Print API Key instructions
	log.Println("\n===========================================")
	log.Println("           NEW API KEY GENERATED")
	log.Println("===========================================")
	log.Printf("Access Key: %s\n", apiKeyResp.AccessKey)
	log.Printf("Secret Key: %s\n", *apiKeyResp.SecretKey)
	log.Println("===========================================")

	bucketName := storage.DetermineBucketName()
	log.Printf("  Ensuring S3 bucket %q exists...", bucketName)

	region := os.Getenv(mystorage.EnvS3Region)
	if region == "" {
		region = "fr-par"
	}
	endpoint := os.Getenv(mystorage.EnvS3Endpoint)
	if endpoint == "" {
		endpoint = "https://s3.fr-par.scw.cloud"
	}

	// Creating Bucket using AWS SDK
	ctx := context.Background()
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(region),
		config.WithCredentialsProvider(aws.CredentialsProviderFunc(func(ctx context.Context) (aws.Credentials, error) {
			return aws.Credentials{
				AccessKeyID:     apiKeyResp.AccessKey, // we use the newly created key!
				SecretAccessKey: *apiKeyResp.SecretKey,
			}, nil
		})),
		config.WithBaseEndpoint(endpoint),
	)
	if err != nil {
		log.Fatalf("Failed to configure AWS SDK for S3: %v", err)
	}

	s3Client := s3.NewFromConfig(cfg)
	_, err = s3Client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucketName),
	})

	if err != nil {
		log.Printf("✓ Note on bucket creation: %v (it might already exist)", err)
	} else {
		log.Printf("✓ Bucket created: %s", bucketName)
	}

	log.Println("")
	log.Println("=== Bootstrap Complete ===")
	log.Println("Please update your .env file with the newly generated API Key:")
	log.Printf("AWS_ACCESS_KEY_ID=%s", apiKeyResp.AccessKey)
	log.Printf("AWS_SECRET_ACCESS_KEY=%s", *apiKeyResp.SecretKey)
	log.Printf("SCW_ACCESS_KEY=%s", apiKeyResp.AccessKey)
	log.Printf("SCW_SECRET_KEY=%s", *apiKeyResp.SecretKey)
}
