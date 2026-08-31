# Response to Application Integration Specification

> **From**: Application Core Engineering (`kvittoburken.se`)  
> **To**: Infrastructure & Deployment Operations (`kvittoburken-ops`)  
> **Subject**: OCI Build Parameters, Architecture Alignment, and Runtime Specifications  
> **Date**: 2026-08-29  

---

## 1. Executive Summary & Architecture Alignment

Thank you for preparing [`APP_INTEGRATION_SPEC.md`](./APP_INTEGRATION_SPEC.md). We reviewed your specification against the application architecture and have aligned the build, runtime, and authentication parameters.

### Architecture Summary:
1. **Unified Go + SPA Single-Binary Runtime**:
   `kvittoburken.se` is compiled into a single secure Go binary (`server-bin`) running in a minimal `scratch` container. The Go server provides the entire HTTP/REST/Protobuf API, serves the frontend assets from `client/public`, performs Content Security Policy (CSP) dynamic header injection, handles Brotli pre-compressed asset negotiation, and proxies OIDC token exchanges.
2. **Compile-Time Edge & CDN Ingress**:
   Both the **Static Asset CDN URL** (`ASSETS_URL`) and the **Direct Backend API Ingress URL** (`API_BASE_URL` which bypasses Cloudflare proxy/WAF) are baked directly into the frontend bundle at build time using `esbuild` and `version_assets.go`.
3. **Multi-Provider OIDC Runtime Configuration (JSON)**:
   Terraform configures identity providers and redirect URIs prior to deployment. Ops passes this configuration to the container at runtime as a JSON payload in `OIDC_PROVIDERS_CONFIG`. The frontend dynamically discovers enabled identity providers from `/api/v1/config` under the `auth_providers` property.

---

## 2. Compile-Time Build Arguments (`--build-arg`)

When building the container image (`make deploy ENV=dev`), the build system should pass the following build arguments:

| Build Argument | Description | Default Value | Example (`dev`) |
| :--- | :--- | :--- | :--- |
| `ASSETS_URL` | Base URL for static assets on Cloudflare CDN. Injected into HTML, SRI preloads, and importmaps. | `""` (served from root `/`) | `https://assets-dev.kvittoburken.se` |
| `API_BASE_URL` | Direct backend API URL (bypassing Cloudflare WAF/proxy). Baked into API client routes. | `""` (same-origin relative `/api/v1`) | `https://kvittoburkendevb7f78cde...functions.fnc.nl-ams.scw.cloud` |
| `ASSETS_BASE_URL` | Alias for `ASSETS_URL` (for backwards compatibility). | `""` | `https://assets-dev.kvittoburken.se` |
| `ENVIRONMENT` | Target environment metadata tag. | `dev` | `dev`, `prod` |
| `BACKEND` | Optional Go build tags. | `""` | `""` |

---

## 3. Ops Build & Asset Extraction Workflow

Here are the exact commands your deployment automation should use:

### Step 1: Build the OCI Container Image
```bash
docker build \
  --build-arg ASSETS_URL="https://assets-${ENV}.kvittoburken.se" \
  --build-arg API_BASE_URL="https://${DIRECT_API_HOST}" \
  --build-arg ENVIRONMENT="${ENV}" \
  -t "rg.nl-ams.scw.cloud/kvittoburken/app:${IMAGE_TAG}" \
  -f Dockerfile .
```

### Step 2: Extract Compiled Static Assets for Cloudflare CDN / S3 Sync
The compiled, SRI-hashed, and Brotli-compressed assets are located in `/app/client/public` (aliased as `/app/dist` in the build stage):
```bash
# Create a dummy container to extract static assets
CONTAINER_ID=$(docker create "rg.nl-ams.scw.cloud/kvittoburken/app:${IMAGE_TAG}")

# Extract assets to local staging directory
docker cp "${CONTAINER_ID}:/app/client/public" ./dist-assets
docker rm "${CONTAINER_ID}"

# Sync to Scaleway S3 CDN Bucket
aws s3 sync ./dist-assets "s3://assets-${ENV}.kvittoburken.se/" \
  --endpoint-url "https://s3.nl-ams.scw.cloud" \
  --cache-control "public, max-age=31536000, immutable"
```

---

## 4. Multi-Provider OIDC Configuration (`oidc-config.json` & Runtime JSON)

The application supports configuring multiple OpenID Connect identity providers either via a build-tree file or at runtime.

### Configuration Methods (in order of priority):
1. **Runtime Environment Variable**: Set `OIDC_PROVIDERS_CONFIG` to the JSON payload string.
2. **Build-Tree / Image File**: Place `oidc-config.json` in the root of the project before running `docker build` (copied to `/app/oidc-config.json` in the container). A template is provided in the repository as `oidc-config.template.json`.

### JSON Schema:
```json
{
  "auth_providers": [
    {
      "id": "microsoft",
      "name": "Microsoft Entra ID",
      "icon": "microsoft",
      "issuer": "https://login.microsoftonline.com/common/v2.0",
      "client_id": "a9a8ce66-c547-4b13-acdb-9752b6023ddc",
      "secret_name": "MICROSOFT_OIDC_CLIENT_SECRET",
      "redirect_path": "/auth/callback/microsoft",
      "scopes": ["openid", "email", "profile"]
    },
    {
      "id": "google",
      "name": "Google",
      "icon": "google",
      "issuer": "https://accounts.google.com",
      "client_id": "888870136297-0jkl37lu67vooghsdldd5gmsjptbijiv.apps.googleusercontent.com",
      "secret_name": "GOOGLE_OIDC_CLIENT_SECRET",
      "redirect_path": "/auth/callback/google",
      "scopes": ["openid", "email", "profile"]
    }
  ]
}
```

### Provider Schema Attributes:
* **`id`** *(string, required)*: Internal unique identifier for the provider (e.g. `"microsoft"`, `"google"`).
* **`name`** *(string, required)*: Display label rendered on the login button.
* **`icon`** *(string, optional)*: Icon identifier (`"microsoft"`, `"google"`, etc.).
* **`issuer`** *(string, required)*: OpenID Connect discovery issuer URL.
* **`client_id`** *(string, required)*: OAuth2 / OIDC Client ID.
* **`redirect_path`** *(string, optional)*: Dedicated callback path (e.g. `"/auth/callback/microsoft"`, `"/auth/callback/google"`). Recommended for clean routing separation. If omitted, defaults to `/auth/callback/<id>` (or `/`).
  > **Note for Ops on Redirect URI Whitelisting**: Register `https://<env>.kvittoburken.se/auth/callback/<provider_id>` (e.g. `https://dev.kvittoburken.se/auth/callback/microsoft`) as the Authorized Redirect URI in Google Cloud Console / Azure Entra ID. The application's SPA router seamlessly serves the app and processes callbacks on all `/auth/callback/*` routes.

---

## 5. Runtime Environment Variables Summary

When running the container in Scaleway Serverless Containers, provide the following environment variables:

### A. General & Ingress
| Variable | Description | Value / Example |
| :--- | :--- | :--- |
| `PORT` | Container listening port | `80` (or `8080`) |
| `ENVIRONMENT` | Environment stage | `dev`, `test`, `prod` |
| `PUBLIC_CLOUD` | Cloud provider backend | `scaleway` |
| `APP_DOMAIN` | Primary application domain | `dev.kvittoburken.se` |
| `API_BASE_URL` | Direct backend API URL (for runtime CSP whitelist) | `https://kvittoburkendevb7f78cde...functions.fnc.nl-ams.scw.cloud` |
| `ASSETS_URL` | CDN assets base URL (for runtime CSP whitelist) | `https://assets-dev.kvittoburken.se` |

### B. Scaleway S3 Storage & Secrets Manager
| Variable | Description | Value / Example |
| :--- | :--- | :--- |
| `S3_REGION` | Scaleway S3 region | `nl-ams` |
| `S3_APPDATA_NAME` | Private S3 bucket for receipts/data | `kvittoburken-dev-appdata-nl-ams` |
| `SCW_ACCESS_KEY` | Scaleway Workload IAM Access Key | `SCW...` |
| `SCW_SECRET_KEY` | Scaleway Workload IAM Secret Key | Encrypted secret |
| `SCW_PROJECT_ID` | Scaleway Project UUID | Project ID |
| `SCW_REGION` | Scaleway API region (defaults to `S3_REGION`) | `nl-ams` |

### C. Authentication (OIDC)
| Variable | Description | Purpose |
| :--- | :--- | :--- |
| `OIDC_PROVIDERS_CONFIG` | Full JSON string of configured providers | Configures all identity providers (`auth_providers`) |
