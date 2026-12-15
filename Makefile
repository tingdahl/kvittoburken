export PATH := $(shell go env GOPATH)/bin:$(PATH)
ASSETS_BASE_URL ?=
ASSETS_URL ?= $(ASSETS_BASE_URL)
API_BASE_URL ?=
IMAGE_NAME ?= kvittoburken
IMAGE_TAG ?= latest
CONTAINER_IMAGE ?= $(IMAGE_NAME):$(IMAGE_TAG)

.PHONY: all run-debug sync-metadata check-metadata build-assets build-proto build-proto-go build-proto-js generate-bas clean clean-all lint lint-go lint-client test test-e2e check deps deps-client deps-go container docker-build

all: sync-metadata build-proto build-assets

GOPATH ?= $(shell go env GOPATH)
PROTOC_GEN_GO := $(shell which protoc-gen-go 2>/dev/null || echo $(GOPATH)/bin/protoc-gen-go)
GOUTILS_DIR ?= $(shell dir=$$(go -C server list -m -f '{{.Dir}}' github.com/tingdahl/goutils 2>/dev/null); if [ -n "$$dir" ]; then echo "$$dir"; else echo "../../goutils"; fi)

$(PROTOC_GEN_GO):
	@echo "Installing protoc-gen-go..."
	go install google.golang.org/protobuf/cmd/protoc-gen-go@latest

CLIENT_NODE_MODULES := client/node_modules/.install-stamp

$(CLIENT_NODE_MODULES): client/package.json $(wildcard client/package-lock.json)
	@echo "Installing frontend dependencies..."
	cd client && if [ -f package-lock.json ]; then npm ci; else npm install; fi
	@touch $(CLIENT_NODE_MODULES)

deps: deps-go deps-client

deps-go:
	@echo "Downloading Go dependencies..."
	cd server && go mod download

deps-client: $(CLIENT_NODE_MODULES)

build-proto: build-proto-go build-proto-js

build-proto-go: $(PROTOC_GEN_GO)
	@command -v protoc >/dev/null 2>&1 || { echo "Error: 'protoc' is not installed. Please install protobuf compiler (e.g. 'sudo apt-get install protobuf-compiler' or 'brew install protobuf')." >&2; exit 1; }
	@echo "Compiling Go protobufs..."
	cd server && PATH=$(GOPATH)/bin:$(PATH) protoc --go_out=. --go_opt=paths=source_relative \
		companies/companies.v1.proto common/common.v1.proto accounting/accounting.v1.proto files/files.v1.proto banking/banking.v1.proto siteadmin/siteadmin.v1.proto

build-proto-js: $(CLIENT_NODE_MODULES)
	@echo "Compiling JS protobufs..."
	cd client && GOUTILS_USERS_PROTO="$(GOUTILS_DIR)/users/users.v1.proto" npm run build-proto

sync-metadata:
	@echo "Syncing project metadata from metadata.json..."
	go run scripts/sync_metadata.go

check-metadata:
	@echo "Checking project metadata sync..."
	go run scripts/sync_metadata.go -check

generate-bas:
	@echo "Generating BAS kontoplan TypeScript definitions..."
	go -C scripts run export_bas_kontoplan.go

build-assets: sync-metadata build-proto generate-bas $(CLIENT_NODE_MODULES)
	@echo "Compiling and bundling frontend assets..."
	cd client && ASSETS_URL="$(ASSETS_URL)" API_BASE_URL="$(API_BASE_URL)" EXTENSION_ENTRY="$(EXTENSION_ENTRY)" npm run build
	@echo "Copying worker assets..."
	mkdir -p client/public/vendor/pdfjs
	cp client/node_modules/pdfjs-dist/build/pdf.worker.min.mjs client/public/vendor/pdfjs/pdf.worker.min.mjs
	@echo "Copying static assets..."
	mkdir -p client/public
	cp -r client/assets/* client/public/
	@echo "Copying translation files..."
	mkdir -p client/public/locales
	cp client/locales/*.json client/public/locales/
	@echo "Injecting SRI hashes and assets base URL into HTML..."
	ASSETS_URL="$(ASSETS_URL)" go -C scripts run version_assets.go

lint: lint-go lint-client
	@echo "✓ Static code analysis passed."

lint-go:
	@echo "Running Go static analysis (go vet)..."
	cd server && go vet ./...

lint-client: generate-bas $(CLIENT_NODE_MODULES)
	@echo "Running TypeScript static analysis (tsc --noEmit)..."
	cd client && npx tsc --noEmit

test: generate-bas $(CLIENT_NODE_MODULES)
	@echo "Running backend tests..."
	cd server && go test -count=1 ./...
	@echo "Running frontend tests..."
	cd client && npm test

test-e2e: build-assets $(CLIENT_NODE_MODULES)
	@echo "Running Playwright cross-browser integration tests (Desktop & Mobile: Chrome, Firefox, Safari)..."
	cd client && npm run test:e2e

check: lint test test-e2e
	@echo "✓ All lint and test checks passed."

clean:
	@echo "Cleaning up generated artifacts..."
	rm -f server/companies/*.pb.go server/common/*.pb.go server/accounting/*.pb.go server/files/*.pb.go server/banking/*.pb.go server/siteadmin/*.pb.go
	rm -f server/companies/*.v1.pb.go server/common/*.v1.pb.go server/accounting/*.v1.pb.go server/files/*.v1.pb.go server/banking/*.v1.pb.go server/siteadmin/*.v1.pb.go

	rm -f client/src/proto/compiled_proto.js client/src/proto/compiled_proto.d.ts
	rm -f client/src/features/accounting/bas_kontoplan.ts
	rm -rf client/public/*

clean-all: clean
	@echo "Cleaning up node_modules and vendor dependencies..."
	rm -rf client/node_modules

run-debug:
	@echo "Starting Delve headless debug server via Docker Compose on port 40000..."
	docker compose -f docker-compose.debug.yml up --build

container:
	@echo "Building container image $(CONTAINER_IMAGE)..."
	docker build -t $(CONTAINER_IMAGE) \
		--build-arg ASSETS_URL="$(ASSETS_URL)" \
		--build-arg API_BASE_URL="$(API_BASE_URL)" .

docker-build: container
