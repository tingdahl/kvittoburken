export PATH := $(shell go env GOPATH)/bin:$(PATH)
ASSETS_BASE_URL ?=
ASSETS_URL ?= $(ASSETS_BASE_URL)
API_BASE_URL ?=

.PHONY: all run-debug bootstrap build-assets build-proto build-proto-go build-proto-js generate-bas clean lint lint-go lint-client test test-e2e check

all: build-proto build-assets

build-proto: build-proto-go build-proto-js

build-proto-go:
	@echo "Compiling Go protobufs..."
	cd server && PATH=$(shell go env GOPATH)/bin:$(PATH) protoc --go_out=. --go_opt=paths=source_relative \
		companies/companies.v1.proto users/users.v1.proto common/common.v1.proto accounting/accounting.v1.proto files/files.v1.proto banking/banking.v1.proto siteadmin/siteadmin.v1.proto

build-proto-js:
	@echo "Compiling JS protobufs..."
	cd client && npm run build-proto

generate-bas:
	@echo "Generating BAS kontoplan TypeScript definitions..."
	go run scripts/export_bas_kontoplan.go

build-assets: build-proto generate-bas
	@echo "Compiling and bundling frontend assets..."
	cd client && ASSETS_URL="$(ASSETS_URL)" API_BASE_URL="$(API_BASE_URL)" npm run build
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
	ASSETS_URL="$(ASSETS_URL)" go run scripts/version_assets.go

lint: lint-go lint-client
	@echo "✓ Static code analysis passed."

lint-go:
	@echo "Running Go static analysis (go vet)..."
	cd server && go vet ./...

lint-client: generate-bas
	@echo "Running TypeScript static analysis (tsc --noEmit)..."
	cd client && npx tsc --noEmit

test: generate-bas
	@echo "Running backend tests..."
	cd server && go test -count=1 ./...
	@echo "Running frontend tests..."
	cd client && npm test

test-e2e: build-assets
	@echo "Running Playwright cross-browser integration tests (Desktop & Mobile: Chrome, Firefox, Safari)..."
	cd client && npm run test:e2e

check: lint test test-e2e
	@echo "✓ All lint and test checks passed."

clean:
	@echo "Cleaning up generated artifacts..."
	rm -f server/companies/*.pb.go server/users/*.pb.go server/common/*.pb.go server/accounting/*.pb.go server/files/*.pb.go server/banking/*.pb.go server/siteadmin/*.pb.go
	rm -f server/companies/*.v1.pb.go server/users/*.v1.pb.go server/common/*.v1.pb.go server/accounting/*.v1.pb.go server/files/*.v1.pb.go server/banking/*.v1.pb.go server/siteadmin/*.v1.pb.go

	rm -f client/src/proto/compiled_proto.js client/src/proto/compiled_proto.d.ts
	rm -f client/src/features/accounting/bas_kontoplan.ts
	rm -rf client/public/*

run-debug:
	@echo "Starting Delve headless debug server via Docker Compose on port 40000..."
	docker compose -f docker-compose.debug.yml up --build

bootstrap:
	@echo "Running Bootstrap Security Database Initialization..."
	docker compose -f docker-compose.debug.yml build backend-debug
	docker compose -f docker-compose.debug.yml run --rm --entrypoint "/server --bootstrap" backend-debug
