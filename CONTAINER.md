# Container Deployment Guide

This guide covers deploying the prebuilt **Kvittoburken** server container image published by CI/CD to GitHub Container Registry (GHCR), as well as building the same image locally with `make container`.

---

## 1. Container Image Overview

Every push to `main`/`master` runs [`.github/workflows/release.yml`](.github/workflows/release.yml), which builds and publishes a multi-architecture image using [`Dockerfile`](Dockerfile):

| Property | Value |
| :--- | :--- |
| **Image** | `ghcr.io/tingdahl/kvittoburken:latest` (also tagged `:edge`) |
| **Architectures** | `linux/amd64`, `linux/arm64` |
| **Base Image** | `scratch` (no shell, `curl`, `wget`, or package manager) |
| **Working Directory** | `/app` |
| **Entrypoint** | `./server` |
| **User / Group** | `65534:65534` (`nobody:nogroup`, non-root) |
| **Default Port** | `ENV PORT=80` (`EXPOSE 80 8080`) |
| **Compiled Storage Drivers** | `s3`, `gcs` (alias `gcp`), `local` (`sqlite` is **not** included) |
| **Compiled Email Driver** | `smtp` (`noop` is excluded at build time) |
| **Test Endpoints** | **Not** compiled into the published image |

Contents baked into the image:
- `/app/server` — static Go binary (`CGO_ENABLED=0`)
- `/app/client/public` — pre-compressed (`.zst`) frontend SPA assets
- `/etc/ssl/certs/ca-certificates.crt` — root CA certificates for outbound TLS

> **Note:** `oidc-config.json` is gitignored and is **not** bundled into the CI/CD image. You must supply OIDC configuration at runtime via `OIDC_PROVIDERS_CONFIG` or by mounting `/app/oidc-config.json`.

---

## 2. Quick Start

### Option A: Docker Compose (Self-Hosted with Local Volume Storage)

Ensure the host directory or volume mounted at `/data` is writable by UID/GID `65534:65534`:

```bash
mkdir -p ./data
# Create ./oidc-config.json based on oidc-config.template.json (do not mount a directory)
chown -R 65534:65534 ./data
```

```yaml
services:
  kvittoburken:
    image: ghcr.io/tingdahl/kvittoburken:latest
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      PORT: "8080"
      ENVIRONMENT: "prod"
      DEFAULT_TIMEZONE: "Europe/Stockholm"
      APP_URL: "https://books.example.com"
      HEALTHCHECK_API_KEY: "replace-with-strong-random-key"
      CRON_SECRET: "replace-with-strong-random-secret"
      SESSION_JWT_SECRET: "replace-with-openssl-rand-hex-32"
      STORAGE_PROVIDER: "local"
      LOCAL_STORAGE_DIR: "/data"
      # OIDC client secrets matching secret_name entries in oidc-config.json
      GOOGLE_OIDC_CLIENT_SECRET: "your-google-client-secret"
    volumes:
      - ./data:/data
      - ./oidc-config.json:/app/oidc-config.json:ro
    read_only: true
    cap_drop:
      - ALL
```

### Option B: `docker run` (S3-Compatible Cloud Storage)

```bash
docker run -d \
  --name kvittoburken \
  --restart unless-stopped \
  --read-only \
  --cap-drop=ALL \
  -p 8080:8080 \
  -e PORT=8080 \
  -e ENVIRONMENT=prod \
  -e DEFAULT_TIMEZONE=Europe/Stockholm \
  -e APP_URL=https://books.example.com \
  -e HEALTHCHECK_API_KEY="$(openssl rand -hex 24)" \
  -e CRON_SECRET="$(openssl rand -hex 24)" \
  -e SESSION_JWT_SECRET="$(openssl rand -hex 32)" \
  -e STORAGE_PROVIDER=s3 \
  -e S3_BUCKET=my-kvittoburken-bucket \
  -e S3_REGION=nl-ams \
  -e S3_ENDPOINT=https://s3.nl-ams.scw.cloud \
  -e AWS_ACCESS_KEY_ID=your-access-key \
  -e AWS_SECRET_ACCESS_KEY=your-secret-key \
  -e OIDC_PROVIDERS_CONFIG='{"auth_providers":[{"id":"google","name":"Google","icon":"google","issuer":"https://accounts.google.com","auth_url":"https://accounts.google.com/o/oauth2/v2/auth","token_url":"https://oauth2.googleapis.com/token","jwks_url":"https://www.googleapis.com/oauth2/v3/certs","client_id":"your-client-id.apps.googleusercontent.com","secret_name":"GOOGLE_OIDC_CLIENT_SECRET","redirect_path":"/api/v1/auth/callback/google","scopes":["openid","email","profile"]}]}' \
  -e GOOGLE_OIDC_CLIENT_SECRET=your-google-client-secret \
  ghcr.io/tingdahl/kvittoburken:latest
```

---

## 3. Required Environment Variables

All variables below are strictly validated on startup (`server/app/app.go` and `server/common/common.go`); the container exits immediately if any required value is missing or invalid.

| Variable | Description | Example / Notes |
| :--- | :--- | :--- |
| `PORT` | TCP port the HTTP server listens on. Image defaults to `80` (`EXPOSE 80 8080`). | Set `PORT=8080` on runtimes that prohibit non-root binding to privileged ports (`< 1024`). Must not be empty. |
| `ENVIRONMENT` | Operational stage. Strictly validated at startup. | Must be one of `dev`, `stage`, `prod`, or `test` (use `prod` in production). Falls back to `OTAP` if unset. |
| `DEFAULT_TIMEZONE` | IANA timezone used for accounting dates and financial years. | `Europe/Stockholm` |
| `APP_URL` | Canonical external frontend origin (scheme + host + optional port). | `https://books.example.com` — used for OIDC `return_to` validation, invitation links, Skattekonto callbacks, and CORS. |
| `HEALTHCHECK_API_KEY` | Secret required in the `X-API-Key` header for `GET /api/v1/health`. | Generate with `openssl rand -hex 24`. |
| `CRON_SECRET` | Secret required via `Authorization: Bearer <secret>` or `X-Cron-Key: <secret>` for `GET /api/cron`. | Generate with `openssl rand -hex 24`. |
| `SESSION_JWT_SECRET` | High-entropy secret used to sign session JWTs (12h TTL, rolling renewal within 4h, max 14d lifetime), company invitation tokens, and Skattekonto OAuth2 state. | Generate with `openssl rand -hex 32`. Rotating invalidates all active sessions and pending invitation links. |

In addition to the variables above, you must configure **one storage backend** (Section 4) and **OIDC authentication** (Section 5).

---

## 4. Storage Backend Configuration (Required — Choose One)

Driver selection checks environment variables in the following order:

1. `STORAGE_PROVIDER`
2. `STORAGE_BACKEND`
3. `PUBLIC_CLOUD`

Accepted values in the published image: `s3`, `gcs` (alias `gcp`), or `local`. If none of these variables is set, the server falls back to `s3`.

### 4.1 S3-Compatible Storage (`STORAGE_PROVIDER=s3` or `PUBLIC_CLOUD=s3`)

Works with AWS S3, Scaleway Object Storage, Cloudflare R2, MinIO, etc. **All five variables are required at startup:**

| Variable | Description | Example |
| :--- | :--- | :--- |
| `S3_BUCKET` | Target bucket name. | `my-kvittoburken-bucket` |
| `S3_REGION` | Bucket region identifier. | `nl-ams`, `eu-north-1` |
| `S3_ENDPOINT` | S3 API endpoint URL (**must be set explicitly even for AWS S3**). | `https://s3.nl-ams.scw.cloud` or `https://s3.eu-north-1.amazonaws.com` |
| `AWS_ACCESS_KEY_ID` | Access key ID. | `SCW...` or `AKIA...` |
| `AWS_SECRET_ACCESS_KEY` | Secret access key. | Secret string |

**Bucket requirements:**
- IAM permissions for `GetObject`, `PutObject`, `DeleteObject`, `HeadObject`, and `ListBucket`.
- Bucket CORS rules allowing `GET` and `PUT` from your `APP_URL` origin so browsers can upload and download receipts directly via presigned URLs.

> **CSP Note:** The server's built-in `Content-Security-Policy` `connect-src` allows `'self'`, `API_URL`, `ASSETS_URL`, `https://*.scw.cloud`, `https://*.storage.googleapis.com`, and `https://*.s3.nl-ams.scw.cloud`. If your S3 endpoint uses another domain (for example `*.amazonaws.com`, `*.r2.cloudflarestorage.com`, or a custom MinIO host), either proxy object storage under `APP_URL`/`API_URL` or override the `Content-Security-Policy` header at your reverse proxy.

### 4.2 Google Cloud Storage (`STORAGE_PROVIDER=gcs` or `PUBLIC_CLOUD=gcp`)

| Variable | Required | Description |
| :--- | :--- | :--- |
| `GCS_BUCKET` | Yes | Target GCS bucket name. |
| `GOOGLE_CLOUD_PROJECT` | Conditional | Required unless auto-detected via the GCP metadata server (Cloud Run, GKE, GCE). |
| `GOOGLE_APPLICATION_CREDENTIALS` | Conditional | Optional on GCP with Workload Identity / ADC; required outside GCP, pointing to a mounted service account JSON key file readable by `65534:65534`. |

**Bucket requirements:**
- IAM permissions to read, write, list, and delete objects, plus signing permission to generate V4 signed `GET`/`PUT` URLs.
- Bucket CORS allowing `GET` and `PUT` from your `APP_URL` origin.

### 4.3 Local Directory Storage (`STORAGE_PROVIDER=local`)

| Variable | Description | Example |
| :--- | :--- | :--- |
| `LOCAL_STORAGE_DIR` | Path inside the container where objects, locks, and staging files are stored. | `/data` |

- Mount a persistent volume at `LOCAL_STORAGE_DIR` that is owned by or writable by UID/GID `65534:65534` (`chown -R 65534:65534 /path/to/data`).
- Objects are served directly by the container at `/_storage/...` behind session auth, so no external bucket CORS configuration is required.
- Intended for **single-instance** deployments (concurrency uses local OS file locks).

---

## 5. OIDC Authentication Configuration (Required)

The server requires at least one OIDC identity provider configured via **either**:

1. The `OIDC_PROVIDERS_CONFIG` environment variable containing the JSON payload, **or**
2. A mounted JSON file at `/app/oidc-config.json` (also searched at `./oidc-config.json`, `../oidc-config.json`, and `./server/oidc-config.json`). Ensure the file is readable by UID/GID `65534:65534`.

See [`oidc-config.template.json`](oidc-config.template.json) for a working Google + Microsoft Entra ID template.

### JSON Schema (`auth_providers` array)

| Field | Required | Description |
| :--- | :--- | :--- |
| `id` | Yes | Unique provider identifier used in login/callback URLs (e.g., `google`, `microsoft`). |
| `name` | Yes | Display name shown on the login button. |
| `issuer` | Yes | OIDC issuer URL (e.g., `https://accounts.google.com`). |
| `client_id` | Yes* | OAuth2 client ID (*can be supplied/overridden via `client_id_name`). |
| `client_id_name` | No | Name of an env var supplying/overriding `client_id` (e.g., `MICROSOFT_OIDC_CLIENT_ID`). |
| `secret_name` | Recommended | Name of an env var supplying the client secret (e.g., `GOOGLE_OIDC_CLIENT_SECRET`, `MICROSOFT_OIDC_CLIENT_SECRET`). Preferred over inline `client_secret`. |
| `client_secret` | No | Inline client secret (avoid in favor of `secret_name`). |
| `redirect_path` | Yes | Callback path registered at the IdP (e.g., `/api/v1/auth/callback/google`). |
| `icon` | No | UI icon key (e.g., `google`, `microsoft`). |
| `scopes` | No | Requested scopes (typically `["openid", "email", "profile"]`). |
| `auth_url`, `token_url`, `jwks_url` | No | Optional static endpoints. When **all three** are set, OIDC discovery HTTP calls are bypassed completely. |

### IdP Setup Requirements

- **Redirect URI to register:** `<API_URL><redirect_path>` (or `<APP_URL><redirect_path>` when `API_URL` is unset).
- **Claims required:** The IdP must return a `sub` claim and a verified `email` claim (`email_verified: true`).
- **Secrets:** Set environment variables matching every `secret_name` (and optional `client_id_name`) referenced in the JSON config.

---

## 6. Optional Environment Variables & Features

### 6.1 Networking, Origins & Reverse Proxy

| Variable | Default | Description |
| :--- | :--- | :--- |
| `API_URL` | `APP_URL` | Canonical external API origin if hosted on a separate domain from `APP_URL`. Also used for OIDC and Skattekonto callbacks and added to CSP `connect-src`. |
| `CORS_ALLOWED_ORIGINS` | Unset | Comma-separated additional allowed CORS origins (falls back to `ALLOWED_ORIGIN`). `APP_URL`, `API_URL`, and same-host origins are allowed automatically. |
| `APP_DOMAIN` | Unset | Optional bare domain additionally allowed by CORS (`https://<domain>`, and `http://<domain>` on plain HTTP). |
| `ASSETS_URL` | Unset | CDN base URL added to CSP directives at runtime (falls back to `ASSETS_BASE_URL`). Note that HTML `<script>`/`<link>` asset URLs themselves are baked at **build time**. |
| `TRUSTED_PROXIES` | Loopback, RFC 1918/4193 private networks, and Cloudflare edge IPs | Comma-separated list of direct peer IPs, CIDRs, `cloudflare`/`cf`, or `*`. Controls which peers are trusted for `CF-Connecting-IP`, `X-Real-IP`, and `X-Forwarded-For` (used by the per-IP rate limiter) and permitted to access `GET /api/v1/status`. |

### 6.2 Outgoing Email (Company Invitations via SMTP)

Outgoing email is **optional**. If `EMAIL_FROM` is unset, company invitations still generate shareable links in the UI and no SMTP connections are made.

The published image compiles only the `smtp` email driver, so `EMAIL_PROVIDER` defaults to `smtp` automatically. SMTP settings are validated lazily when the first email is sent.

| Variable | Required when sending | Default | Description |
| :--- | :--- | :--- | :--- |
| `EMAIL_FROM` | Yes (enables sending) | Unset | Sender address, e.g. `Kvittoburken <noreply@example.com>`. |
| `SMTP_HOST` | Yes | — | SMTP server hostname. |
| `SMTP_USERNAME` | Yes | — | SMTP auth username. |
| `SMTP_PASSWORD` | Yes | — | SMTP auth password. |
| `SMTP_PORT` | No | `587` (`465` for `tls`) | SMTP port (`1`–`65535`). Setting `465` without `SMTP_TLS_MODE` infers `tls`. |
| `SMTP_TLS_MODE` | No | `starttls` | `starttls` (refuses plaintext downgrade), `tls` (implicit SMTPS), or `none`. |
| `SMTP_AUTH_METHOD` | No | `auto` | `auto` (picks `PLAIN`, `LOGIN`, or `CRAM-MD5`), `plain`, `login`, or `cram-md5`. |
| `SMTP_HELO` | No | — | Optional `EHLO`/`HELO` client identity. |
| `EMAIL_OVERRIDE_TO` | No | — | Redirects **all** outgoing email to a single address (useful for `dev`/`stage`). |

### 6.3 Incoming Emailed Receipts

| Variable | Description |
| :--- | :--- |
| `INCOMING_EMAIL_DOMAIN` | Optional domain (e.g., `email.example.com`). Enables emailed receipt ingestion from `incoming_attachments/<company_id>/` and enables 90-day retention cleanup during `/api/cron`. |

For deploying the companion Cloudflare Email Worker that validates incoming emails and writes attachments to S3-compatible storage, see [`workers/email-ingest/README.md`](workers/email-ingest/README.md).

### 6.4 Skatteverket Skattekonto Integration

Automatically enabled when all four credential variables are non-empty:

| Variable | Default | Description |
| :--- | :--- | :--- |
| `SKATTEVERKET_ENV` | `test` | `test` (Komplett testtjänst), `mockup` (Enkel testtjänst), or `prod` (Driftsatt tjänst). |
| `SKATTEVERKET_CLIENT_ID` | — | OAuth2 client ID. |
| `SKATTEVERKET_CLIENT_SECRET` | — | OAuth2 client secret. |
| `SKATTEVERKET_APIGW_CLIENT_ID` | — | API Gateway client ID header. |
| `SKATTEVERKET_APIGW_CLIENT_SECRET` | — | API Gateway client secret header. |

Register the OAuth2 redirect URI `<API_URL>/api/v1/skattekonto/callback` (falls back to `APP_URL` when `API_URL` is unset).

---

## 7. Operational & Deployment Parameters

### Reverse Proxy, TLS & Limits
- Terminate TLS at your reverse proxy or load balancer and forward `X-Forwarded-Proto: https` (required for `Strict-Transport-Security` and HTTPS origin matching) plus client IP headers (`X-Forwarded-For`, `X-Real-IP`, or `CF-Connecting-IP`).
- **HTTP server timeouts:** `ReadHeaderTimeout: 10s`, `ReadTimeout: 30s`, `WriteTimeout: 60s`, `IdleTimeout: 120s`.
- **Rate limiting:** In-memory per-IP limiter allowing **30 requests/sec** with a burst of **60** (returns `429 Too Many Requests` with `Retry-After: 1`). Ensure `TRUSTED_PROXIES` accurately reflects your proxy hops so all users aren't collapsed onto one IP.

### Health Checks & Probes
Because the image is `FROM scratch` (no `sh`, `curl`, or `wget`), configure **orchestrator-level HTTP probes** (e.g., Kubernetes `httpGet`, Cloud Run probes, or load balancer health checks) rather than in-container `CMD` healthchecks.

| Endpoint | Auth | Response | Intended Use |
| :--- | :--- | :--- | :--- |
| `GET /api/v1/status` | None; direct peer must match `TRUSTED_PROXIES` (or loopback/private/Cloudflare defaults), otherwise `403`. | `200 OK` with `{"status": "ok"}` | Liveness / internal LB probe |
| `GET /api/v1/health` | Header `X-API-Key: <HEALTHCHECK_API_KEY>` | `200 OK` with `{"status": "ok", "version": "<commit>"}` or `503` if storage is unavailable | Readiness / external uptime monitoring |

### Scheduled Maintenance (`GET /api/cron`)
Configure an external scheduler (e.g., systemd timer, Kubernetes `CronJob`, Cloudflare Cron, or Cloud Scheduler) to send an authenticated `GET /api/cron` request periodically (e.g., daily):

```bash
curl -fsS -H "Authorization: Bearer ${CRON_SECRET}" https://books.example.com/api/cron
# Or with X-Cron-Key header:
curl -fsS -H "X-Cron-Key: ${CRON_SECRET}" https://books.example.com/api/cron
```

Tasks executed sequentially:
- `01 users` — removes stale company roles for deleted/non-existent companies.
- `02 companies` — runs per-company accounting and orphaned file cleanup.
- `03 incoming_attachments` — deletes uncollected objects older than 90 days (no-op unless `INCOMING_EMAIL_DOMAIN` is set).

If a previous cron run is still active, the endpoint returns `409 Conflict`.

### Logging
- **Application logs:** structured text written to `stderr`.
- **Audit logs:** structured JSON written to `stdout`.

### Security Hardening
- Container runs as non-root `65534:65534` (`nobody:nogroup`).
- Compatible with a read-only root filesystem (`--read-only` / `readOnlyRootFilesystem: true`); only `LOCAL_STORAGE_DIR` needs write access when using `local` storage.
- Drop all Linux capabilities (`--cap-drop=ALL`) and set `PORT=8080` so `NET_BIND_SERVICE` is not required.

---

## 8. Building a Custom Container (`make container`)

To build the image locally from source:

```bash
make container
```

Override build parameters via Make variables (mapped to Docker `--build-arg` values in [`Makefile`](Makefile) and [`Dockerfile`](Dockerfile)):

| Variable | Default | Description |
| :--- | :--- | :--- |
| `IMAGE_NAME` | `kvittoburken` | Image repository/name. |
| `IMAGE_TAG` | `latest` | Image tag. |
| `CONTAINER_IMAGE` | `$(IMAGE_NAME):$(IMAGE_TAG)` | Full image reference. |
| `ENVIRONMENT` | `dev` | Set to `test` to compile in `testendpoints` (mock IdP); **never** use `test` in production. |
| `EMAIL_PROVIDER` | `smtp` | Email driver compiled in: `smtp` (excludes `noop`) or `noop` (excludes `smtp`). |
| `ASSETS_URL` | *(empty)* | Build-time CDN base URL baked into HTML asset references (`ASSETS_BASE_URL` fallback). |
| `API_URL` | *(empty)* | Build-time API base URL passed to frontend bundling. |

`Dockerfile` also accepts `--build-arg BACKEND=<tag>` (for example `exclude_s3`, `exclude_gcs`, `exclude_local`, or `exclude_static`) when invoking `docker build` directly.

Example production-like build with a separate CDN origin:

```bash
make container \
  CONTAINER_IMAGE=ghcr.io/my-org/kvittoburken:custom \
  ENVIRONMENT=prod \
  EMAIL_PROVIDER=smtp \
  ASSETS_URL=https://cdn.example.com \
  API_URL=https://api.example.com
```
