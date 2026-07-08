# Scaleway Bootstrap Guide

The `bokforing` application includes an automated bootstrap script to provision the necessary cloud resources on Scaleway.

When you run the bootstrap sequence, the Go application uses the official Scaleway Go SDK to securely:
1. Create a dedicated IAM Application (`bokforing-storage`).
2. Generate an exclusive IAM API Key for this application.
3. Automatically provision the required S3 Bucket for transaction storage.

## How to Run

To run the bootstrap script, first copy the `.env-template` to a new file called `.env`:

```bash
cp .env-template .env
```

Open `.env` in your editor and provide your **personal administrative credentials** in the Scaleway Configuration section:

- `SCW_ACCESS_KEY`: Your personal Scaleway Access Key.
- `SCW_SECRET_KEY`: Your personal Scaleway Secret Key.
- `SCW_DEFAULT_ORGANIZATION_ID`: The UUID of your Scaleway Organization (required by Scaleway to create IAM applications).

Then, run the following command from the project root:

```bash
go run server/main.go --bootstrap --public_cloud=scaleway
```

## Next Steps

Once the command completes successfully, it will output a **newly generated API Key**. 

Copy this new API Key into your `.env` file for both the Object Storage (S3) and Secret Manager sections:

```env
# S3 
AWS_ACCESS_KEY_ID=SCW...
AWS_SECRET_ACCESS_KEY=...

# Secret Manager
SCW_ACCESS_KEY=SCW...
SCW_SECRET_KEY=...
```
