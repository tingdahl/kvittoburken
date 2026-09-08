# kvittoburken.se (Bokföring)

A bookkeeping and receipt management platform built with a Go backend and a TypeScript frontend.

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

Edit `.env` to configure your environment settings (OIDC credentials, cloud storage providers, etc.).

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

### Cloud Bootstrapping (Scaleway / GCP)

To initialize cloud storage buckets and IAM configurations:
- For Scaleway instructions, see [bootstrap.md](bootstrap.md).
- Or run:
  ```bash
  make bootstrap
  ```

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
│   ├── transactions/    # Bookkeeping & transactions logic (proto & Go)
│   ├── publicclouds/    # Cloud-specific storage & secret providers (GCP, Scaleway)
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

