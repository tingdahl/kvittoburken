# Kvittoburken: Infrastructure & Application Integration Specification

> **Audience**: AI Agent / Developer building and maintaining the `kvittoburken.se` software repository.  
> **Repository**: `kvittoburken.se` (Application Source & Dockerfile)  
> **Ops Repository**: `kvittoburken-ops` (Terraform, Scaleway, Cloudflare, Multi-Cloud OIDC)

---

## 1. Overview & Cloud Architecture

Kvittoburken uses a cloud-native, multi-environment architecture provisioned across **Scaleway (`nl-ams`)**, **Cloudflare**, **Microsoft Entra ID**, and **Google Cloud**:

- **Runtime**: Scaleway Serverless Container Service (Linux OCI Container, auto-scaling, scale-to-zero in dev).
- **Public Application Ingress**: `https://dev.kvittoburken.se` (Cloudflare Edge Proxy $\rightarrow$ Scaleway Container).
- **Static Assets CDN**: `https://assets-dev.kvittoburken.se` (Cloudflare Edge CDN $\rightarrow$ Scaleway S3 bucket `assets-dev.kvittoburken.se`).
- **Direct API Ingress (Bypasses Cloudflare)**: `https://kvittoburkendevb7f78cde-kvittoburken-dev-app.functions.fnc.nl-ams.scw.cloud`.
- **Private App Storage**: S3 bucket `kvittoburken-dev-appdata-nl-ams` for private receipts and backend documents.
- **Port Requirement**: The container application **must listen on port `80`** (HTTPS redirection is enforced at the platform level).

---

## 2. Compile-Time Build Arguments (`--build-arg`)

When `kvittoburken-ops` builds the container image (`make deploy ENV=dev`), the following build arguments are passed to `docker build`:

| Build Argument (`ARG`) | Description | Example Value (`dev`) | Typical Frontend Mapping (e.g. Vite) |
| :--- | :--- | :--- | :--- |
| `ENVIRONMENT` | Target environment name | `dev` (`test`, `staging`, `prod`) | `VITE_ENVIRONMENT` / `process.env.NODE_ENV` |
| `ASSETS_URL` | Base URL for static assets | `https://assets-dev.kvittoburken.se` | `VITE_ASSETS_URL` / `__PUBLIC_PATH__` |
| `API_BASE_URL` | Direct backend API URL (bypasses Cloudflare) | `https://kvittoburkendevb7f78cde...functions.fnc.nl-ams.scw.cloud` | `VITE_API_BASE_URL` |
| `OIDC_MICROSOFT_CLIENT_ID` | Microsoft Entra ID Client ID | `a9a8ce66-c547-4b13-acdb-9752b6023ddc` | `VITE_OIDC_MICROSOFT_CLIENT_ID` |
| `OIDC_GOOGLE_CLIENT_ID` | Google OAuth 2.0 Client ID | `""` (or generated Google Client ID) | `VITE_OIDC_GOOGLE_CLIENT_ID` |

### Recommended `Dockerfile` Pattern:

```dockerfile
# ==============================================================================
# Multi-Stage Build: Frontend & Static Asset Compilation
# ==============================================================================
FROM node:22-alpine AS builder
WORKDIR /app

# Declare Build Arguments provided by Ops automation
ARG ENVIRONMENT=dev
ARG ASSETS_URL=""
ARG API_BASE_URL=""
ARG OIDC_MICROSOFT_CLIENT_ID=""
ARG OIDC_GOOGLE_CLIENT_ID=""

# Map to framework environment variables (e.g. Vite / Next.js)
ENV VITE_ENVIRONMENT=$ENVIRONMENT
ENV VITE_ASSETS_URL=$ASSETS_URL
ENV VITE_API_BASE_URL=$API_BASE_URL
ENV VITE_OIDC_MICROSOFT_CLIENT_ID=$OIDC_MICROSOFT_CLIENT_ID
ENV VITE_OIDC_GOOGLE_CLIENT_ID=$OIDC_GOOGLE_CLIENT_ID

COPY package*.json ./
RUN npm ci

COPY . .
RUN npm run build
# Output directory MUST be /app/dist

# ==============================================================================
# Production Runtime Stage (e.g., Caddy, Nginx, Node, Go, or Rust)
# ==============================================================================
FROM caddy:alpine
WORKDIR /srv

# Copy compiled frontend into runtime image
COPY --from=builder /app/dist /srv

# Expose port 80 (Required by Scaleway Container runtime)
EXPOSE 80

CMD ["caddy", "file-server", "--listen", ":80"]
```

---

## 3. Runtime Environment Variables (Injected by Scaleway)

The backend/container application receives the following environment variables at runtime:

### Plaintext Environment Variables
| Variable Name | Description | Example Value (`dev`) |
| :--- | :--- | :--- |
| `ENVIRONMENT` | Current runtime environment | `dev` |
| `APP_DOMAIN` | Primary application domain | `dev.kvittoburken.se` |
| `S3_REGION` | Scaleway S3 region | `nl-ams` |
| `S3_APPDATA_NAME` | Private S3 bucket for receipts/data | `kvittoburken-dev-appdata-nl-ams` |
| `S3_STATIC_NAME` | Static assets S3 bucket | `assets-dev.kvittoburken.se` |

### Secret Environment Variables (Encrypted)
| Secret Variable Name | Description | Purpose |
| :--- | :--- | :--- |
| `SCW_ACCESS_KEY` | Workload IAM API Access Key | Read/write access to S3 `appdata` & Secret Manager |
| `SCW_SECRET_KEY` | Workload IAM API Secret Key | Read/write access to S3 `appdata` & Secret Manager |
| `MICROSOFT_OIDC_CLIENT_ID` | Microsoft Entra ID Application Client ID | Server-side token exchange / validation |
| `MICROSOFT_OIDC_CLIENT_SECRET`| Microsoft Entra ID Client Secret | Server-side OAuth token exchange |
| `GOOGLE_OIDC_CLIENT_ID` | Google OAuth 2.0 Client ID | Server-side Google token verification |
| `GOOGLE_OIDC_CLIENT_SECRET` | Google OAuth 2.0 Client Secret | Server-side Google OAuth exchange |

---

## 4. Static Assets & S3 CDN Deployment

When the ops deployment script executes:
1. It builds the Docker image.
2. It extracts `/app/dist` (or `./dist`) from the build.
3. It automatically syncs all files to `s3://assets-<env>.kvittoburken.se/` with cache-control headers:
   ```text
   Cache-Control: public, max-age=31536000, immutable
   ```
4. Static assets are immediately served globally via Cloudflare CDN at `https://assets-dev.kvittoburken.se/<path>`.

---

## 5. OIDC Redirect & Callback Endpoints

The OIDC identity providers are pre-configured with the following authorized redirect URIs:

### Microsoft Entra ID (Azure AD)
- `https://dev.kvittoburken.se/auth/callback/microsoft`
- `http://localhost:8080/auth/callback/microsoft`

### Google Cloud OAuth
- `https://dev.kvittoburken.se/auth/callback/google`
- `http://localhost:8080/auth/callback/google`

---

## 6. How Ops Deploys the Software

From `kvittoburken-ops`, deployments are triggered via:

```bash
# Build, push to registry, sync static assets, and rolling redeploy:
make deploy ENV=dev REPO=../kvittoburken.se

# Live smoke test:
make status ENV=dev
```
