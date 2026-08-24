#!/bin/bash
set -e

# Load environment variables from .env
if [ -f .env ]; then
    echo "Loading environment variables from .env..."
    # Export variables declared in .env
    set -a
    source .env
    set +a
else
    echo "Error: .env file not found in the current directory." >&2
    exit 1
fi

# Validate required variables
if [ -z "$S3_BUCKET" ] || [ -z "$S3_ENDPOINT" ] || [ -z "$SCW_DEFAULT_REGION" ] || [ -z "$SCW_ACCESS_KEY" ] || [ -z "$SCW_SECRET_KEY" ]; then
    echo "Error: Missing required Scaleway/S3 environment variables in .env" >&2
    exit 1
fi

# Map Scaleway variables to standard AWS CLI environment variables
export AWS_ACCESS_KEY_ID="$SCW_ACCESS_KEY"
export AWS_SECRET_ACCESS_KEY="$SCW_SECRET_KEY"
export AWS_DEFAULT_REGION="$SCW_DEFAULT_REGION"

echo "Setting CORS configuration on Scaleway bucket '$S3_BUCKET'..."

aws s3api put-bucket-cors \
  --bucket "$S3_BUCKET" \
  --endpoint-url "$S3_ENDPOINT" \
  --cors-configuration '{
    "CORSRules": [
      {
        "AllowedHeaders": ["*"],
        "AllowedMethods": ["GET", "HEAD", "POST", "PUT", "DELETE"],
        "AllowedOrigins": [
          "http://localhost:8080",
          "http://127.0.0.1:8080",
          "http://localhost:8081",
          "http://127.0.0.1:8081",
          "https://kvittoburken.se",
          "http://kvittoburken.se",
          "https://*.kvittoburken.se",
          "http://*.kvittoburken.se"
        ],
        "ExposeHeaders": ["ETag"],
        "MaxAgeSeconds": 3600
      }
    ]
  }'

echo "CORS configuration updated successfully!"
