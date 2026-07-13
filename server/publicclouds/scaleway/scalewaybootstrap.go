package scaleway

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	iam "github.com/scaleway/scaleway-sdk-go/api/iam/v1alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"

	"bokforing/storage"
	mystorage "bokforing/storage/s3"
)

func RunBootstrap() {
	log.Println("=== Scaleway Bootstrap ===")

	env := os.Getenv("ENVIRONMENT")
	if env == "" {
		env = "dev"
	}

	appName := "bokforing-storage-" + env
	policyName := "bokforing-runtime-policy-" + env
	apiKeyDescription := "Bokforing Storage API Key - " + env

	log.Printf("✓ Suffixing resources for Environment: %q", env)

	// Retrieve credential values dynamically, prompting if not found in environment
	accessKey := os.Getenv("SCW_ACCESS_KEY")
	secretKey := os.Getenv("SCW_SECRET_KEY")
	orgID := os.Getenv("SCW_DEFAULT_ORGANIZATION_ID")
	projectID := os.Getenv("SCW_PROJECT_ID")
	if projectID == "" {
		projectID = os.Getenv("SCW_DEFAULT_PROJECT_ID")
	}

	reader := bufio.NewReader(os.Stdin)

	if accessKey == "" {
		fmt.Print("Enter highly privileged Scaleway Access Key ID: ")
		val, _ := reader.ReadString('\n')
		accessKey = strings.TrimSpace(val)
	}
	if secretKey == "" {
		fmt.Print("Enter highly privileged Scaleway Secret Key: ")
		val, _ := reader.ReadString('\n')
		secretKey = strings.TrimSpace(val)
	}
	if orgID == "" {
		fmt.Print("Enter Scaleway Default Organization ID: ")
		val, _ := reader.ReadString('\n')
		orgID = strings.TrimSpace(val)
	}
	if projectID == "" {
		fmt.Print("Enter Scaleway Project ID: ")
		val, _ := reader.ReadString('\n')
		projectID = strings.TrimSpace(val)
	}

	if accessKey == "" || secretKey == "" || orgID == "" || projectID == "" {
		log.Fatal("All configuration parameters (Access Key, Secret Key, Organization ID, Project ID) are required to run bootstrap.")
	}

	client, err := scw.NewClient(
		scw.WithAuth(accessKey, secretKey),
		scw.WithDefaultOrganizationID(orgID),
		scw.WithDefaultProjectID(projectID),
	)
	if err != nil {
		log.Fatalf("Failed to initialize Scaleway client: %v", err)
	}

	log.Printf("✓ Target Organization ID: %s", orgID)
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
		Description:   apiKeyDescription,
		ExpiresAt:     scw.TimePtr(time.Now().AddDate(0, 6, 0)),
	})
	if err != nil {
		log.Fatalf("Failed to create API key: %v", err)
	}

	log.Printf("✓ API Key created!")

	// Check if policy already exists and delete it to prevent 409 Conflicts
	log.Printf("  Checking for existing IAM policy %q...", policyName)
	existingPolicies, err := iamAPI.ListPolicies(&iam.ListPoliciesRequest{
		OrganizationID: orgID,
		PolicyName:     scw.StringPtr(policyName),
	}, scw.WithAllPages())
	if err == nil {
		for _, p := range existingPolicies.Policies {
			if p.Name == policyName {
				log.Printf("  Removing existing IAM policy %s...", p.ID)
				_ = iamAPI.DeletePolicy(&iam.DeletePolicyRequest{PolicyID: p.ID})
			}
		}
	}

	log.Printf("  Creating IAM Policy for runtime application...")
	policyResp, err := iamAPI.CreatePolicy(&iam.CreatePolicyRequest{
		Name:           policyName,
		Description:    "Grants read-only and secret values access to secrets and full access to Object Storage",
		OrganizationID: orgID,
		ApplicationID:  scw.StringPtr(appID),
		Rules: []*iam.RuleSpecs{
			{
				PermissionSetNames: &[]string{"SecretManagerReadOnly", "SecretManagerSecretAccess", "ObjectStorageFullAccess"},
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
		region = "nl-ams"
	}
	endpoint := os.Getenv(mystorage.EnvS3Endpoint)
	if endpoint == "" {
		endpoint = "https://s3.nl-ams.scw.cloud"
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
	log.Println("Please update your .env file with the newly generated, less-privileged API Key:")
	log.Printf("SCW_ACCESS_KEY=%s\n", apiKeyResp.AccessKey)
	log.Printf("SCW_SECRET_KEY=%s\n", *apiKeyResp.SecretKey)
	log.Printf("SCW_PROJECT_ID=%s\n", projectID)
	log.Printf("SCW_REGION=%s\n", region)
	log.Println("")
	log.Println("Required Secrets (Manually create these in Scaleway Secret Manager):")
	log.Printf("  - Secret Name: %s\n", "OIDC_CLIENT_SECRET")
	log.Println("    Description: Your Google OAuth 2.0 / OIDC Client Secret")
	log.Println("    Path: /")
}
