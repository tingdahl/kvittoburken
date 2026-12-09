<!-- BEGIN:METADATA -->
# Kvittoburken

Open-source Swedish bookkeeping software tailored for companies with relatively few transactions.

Run it the way that fits you best:
- **Local Desktop App (Free)** — standalone single-file storage (.kvittoburken) for Linux (Snap), Windows (.exe), and macOS (.dmg), with no server or cloud setup required.
- **Self-Hosted Server Container (Free)** — run the multi-user container image with OIDC authentication and S3, GCS, or local directory storage.
- **Managed SaaS** — hosted service with subscriptions available at [kvittoburken.se](https://kvittoburken.se).

Features include Swedish BAS-kontoplan support, SIE4 import and export, bank statement import/reconciliation, and receipt/attachment management.
<!-- END:METADATA -->

---

## 🚀 First-Time Developer Setup Guide

This guide walks you through setting up a fresh development environment on Ubuntu/Debian-based systems.

### 1. Install System Prerequisites

Open a terminal and install the required system packages:

```bash
# Build tool
sudo apt-get update
sudo apt-get install -y make

# Protocol Buffers compiler
sudo apt-get install -y protobuf-compiler

# Node.js and npm (for frontend dependencies and tooling)
sudo apt-get install -y nodejs npm

# Go (version 1.22+ recommended)
sudo snap install go --classic
```

### 2. Install Go Protobuf Plugin & Configure PATH

Install the Go code generator for `protoc`:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
```

Make sure `$(go env GOPATH)/bin` is in your `PATH`. Add the following to your `~/.bashrc` (or `~/.profile`) if it is not already present:

```bash
export PATH=$PATH:$(go env GOPATH)/bin
```

Then reload your shell:

```bash
source ~/.bashrc
```

### 3. Install Frontend Dependencies

Frontend dependencies are automatically installed by `make` when needed. You can also install them explicitly or if working solely in the `client/` directory:

```bash
make deps-client
# or:
cd client && npm install
```

> **Note:** All frontend packages (such as `typescript`, `oidc-client-ts`, and `protobufjs`) are managed locally inside `client/package.json`. You do not need to install them in the repository root.

### 4. Environment Configuration

Copy the template environment file to `.env`:

```bash
cp .env-template .env
```

Edit `.env` to configure your environment settings (OIDC credentials, cloud storage providers, etc.). See the [Environment Variables](#-environment-variables) section below for full documentation.

---

## 🛠️ Building the Project

Use the `Makefile` in the root directory to build protobufs and static assets. Dependencies will be installed automatically if not already present:

| Command | Description |
| :--- | :--- |
| `make` or `make all` | Automatically ensures dependencies are installed, builds all Go and JS protobufs, compiles TypeScript, and prepares versioned frontend assets. |
| `make deps` | Downloads Go dependencies and installs frontend npm packages. |
| `make build-proto` | Compiles only the `.proto` definitions for both Go and JS. |
| `make build-proto-go` | Compiles Go protobufs in `server/` (automatically installing `protoc-gen-go` if needed). |
| `make build-proto-js` | Compiles JS/TS protobufs in `client/`. |
| `make build-assets` | Builds JS protobufs, compiles TypeScript (`tsc`), copies static files & translations, and generates SRI hashes. |
| `make clean` | Cleans up all generated protobufs and built frontend artifacts. |
| `make clean-all` | Cleans generated artifacts and removes `client/node_modules`. |
| `make container` | Builds the production container image (`kvittoburken:latest`). |

---

## 🏃 Running the Application

### Running Locally

1. Build the assets and protobufs:
   ```bash
   make all
   ```

2. Start the Go backend server:
   ```bash
   go run server/main.go
   ```

3. Open your browser and navigate to `http://localhost:8080` (or the configured `PORT`).

### Debugging with Docker & Delve

To run the backend with the headless Delve debugger listening on port `40000`:

```bash
make run-debug
```

---

## ⚙️ Environment Variables

All cloud infrastructure, storage buckets, IAM permissions, and service accounts are provisioned and managed externally by `tingdahl-it-ops`. The application requires the following environment variables configured at runtime (or via `.env`):

### Core Server Settings

| Variable | Description | Default / Example |
| :--- | :--- | :--- |
| `PORT` | HTTP port for the backend server | `8080` |
| `ENVIRONMENT` | Operational stage (`dev`, `stage`, `prod`) | `dev` |
| `DEFAULT_TIMEZONE` | Timezone for accounting dates and financial years | `Europe/Stockholm` |
| `APP_URL` | Primary application URL / origin | `http://localhost:8080` |
| `API_URL` | Canonical API URL (same as APP_URL for single-origin) | `http://localhost:8080` |
| `CORS_ALLOWED_ORIGINS` | Comma-separated list of allowed CORS origins | `http://localhost:5173,http://localhost:8080` |
| `ASSETS_URL` / `ASSETS_BASE_URL` | Optional CDN base URL for serving static frontend assets | Empty |
| `TRUSTED_PROXIES` | Optional comma-separated reverse proxy IPs/CIDRs for client IP resolution | Empty |

### Security & Internal API Secrets

| Variable | Description | Header / Usage |
| :--- | :--- | :--- |
| `HEALTHCHECK_API_KEY` | Secret key required by `/api/v1/health` | `X-API-Key: <key>` |
| `CRON_SECRET` | Secret key required by `/api/cron` maintenance tasks | `Authorization: Bearer <secret>` or `X-Cron-Key: <secret>` |

### Cloud Storage (`PUBLIC_CLOUD`)

The backend supports both **S3** (native AWS S3, Scaleway Object Storage, MinIO, Cloudflare R2) and **GCP** (Google Cloud Storage) backends:

```bash
PUBLIC_CLOUD=s3   # or 'gcp'
```

> **Note:** Only the environment variables for the selected storage backend are required at runtime. If a provider is not selected (or excluded at build time), its configuration variables are not checked.

#### S3 Storage (`PUBLIC_CLOUD=s3`)
| Variable | Description | Example |
| :--- | :--- | :--- |
| `S3_BUCKET` | Target bucket name | `kvittoburken-dev-appdata-nl-ams` |
| `S3_REGION` | S3 region identifier | `nl-ams`, `eu-north-1` |
| `S3_ENDPOINT` | Custom endpoint URL (for Scaleway, MinIO, R2) | `https://s3.nl-ams.scw.cloud` |
| `AWS_ACCESS_KEY_ID` | Storage access key ID | `SCW...` or `AKIA...` |
| `AWS_SECRET_ACCESS_KEY` | Storage secret access key | Secret string |

#### Google Cloud Storage (`PUBLIC_CLOUD=gcp`)
| Variable | Description | Example |
| :--- | :--- | :--- |
| `GCS_BUCKET` | Target Google Cloud Storage bucket name | `my-gcs-bucket` |
| `GOOGLE_CLOUD_PROJECT` | GCP project ID | `my-project-id` |
| `GOOGLE_APPLICATION_CREDENTIALS` | Path to service account JSON key file (for local dev) | `/path/to/sa-key.json` |

### Compile-Time Build Tags

Binary dependencies and features can be excluded at compile time:
- **Static Assets Serving**: `go build -tags exclude_static` (or `no_static`) omits the static file serving and SPA routes for API-only deployments where frontend assets are served from a separate container or CDN.
- **S3 Storage Driver**: `go build -tags exclude_s3` omits AWS/S3 dependencies.
- **GCP Storage Driver**: `go build -tags exclude_gcs` omits GCS dependencies.


### Multi-Provider OIDC Authentication

| Variable | Description |
| :--- | :--- |
| `OIDC_PROVIDERS_CONFIG` | JSON array containing configured identity providers (e.g. Google, Microsoft Entra ID). Alternatively loaded from `oidc-config.json`. |
| `<PROVIDER>_OIDC_CLIENT_SECRET` | Secret matching `secret_name` defined in the OIDC provider configuration (e.g. `GOOGLE_OIDC_CLIENT_SECRET`, `MICROSOFT_OIDC_CLIENT_SECRET`). |

---

## 📁 Repository Structure

```
├── client/              # Frontend TypeScript application
│   ├── assets/          # Static assets (images, styles, HTML)
│   ├── locales/         # i18n translation files (JSON)
│   ├── src/             # TypeScript source files
│   ├── package.json     # Frontend dependencies & scripts
│   └── tsconfig.json    # TypeScript compiler configuration
├── server/              # Go backend
│   ├── companies/       # Company & organization services (proto & Go)
│   ├── users/           # User management services (proto & Go)
│   ├── accounting/      # Bookkeeping & transactions logic (proto & Go)
│   ├── publicclouds/    # Cloud-specific storage providers (GCP, S3)
│   └── main.go          # Application entry point
├── scripts/             # Build and asset versioning scripts
├── Makefile             # Main build automation tasks
└── AI_GUIDELINES.md     # Code guidelines for AI and human contributors
```

---

## 🤝 Contributing & Code Guidelines

Please adhere to [AI_GUIDELINES.md](AI_GUIDELINES.md) when contributing:
- Avoid hardcoded magic strings; declare exported constants.
- Extract user-visible text into `client/locales/` (`I18n.t('KEY')`).
- Keep cloud-specific implementations isolated behind Go interfaces.

# kvittoburken.se
