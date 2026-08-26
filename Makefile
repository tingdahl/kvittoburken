export PATH := $(shell go env GOPATH)/bin:$(PATH)

.PHONY: all run-debug bootstrap build-assets build-proto build-proto-go build-proto-js clean lint lint-go lint-client test check

all: build-proto build-assets

build-proto: build-proto-go build-proto-js

build-proto-go:
	@echo "Compiling Go protobufs..."
	cd server && PATH=$(shell go env GOPATH)/bin:$(PATH) protoc --go_out=. --go_opt=paths=source_relative \
		companies/companies.proto users/users.proto common/common.proto accounting/accounting.proto files/files.proto banking/banking.proto

build-proto-js:
	@echo "Compiling JS protobufs..."
	cd client && npm run build-proto

build-assets: build-proto
	@echo "Compiling frontend assets..."
	cd client && npm run build
	@echo "Copying vendor assets..."
	mkdir -p client/public/vendor/pdfjs
	cp client/node_modules/pdfjs-dist/build/pdf.min.mjs client/public/vendor/pdfjs/pdf.min.mjs
	cp client/node_modules/pdfjs-dist/build/pdf.worker.min.mjs client/public/vendor/pdfjs/pdf.worker.min.mjs
	mkdir -p client/public/vendor/oidc
	cp client/node_modules/oidc-client-ts/dist/esm/oidc-client-ts.js client/public/vendor/oidc/oidc-client-ts.js
	cp client/node_modules/oidc-client-ts/dist/esm/oidc-client-ts.js.map client/public/vendor/oidc/oidc-client-ts.js.map
	mkdir -p client/public/vendor/jwt-decode
	cp client/node_modules/jwt-decode/build/esm/index.js client/public/vendor/jwt-decode/index.js
	mkdir -p client/public/vendor/protobufjs
	cp client/node_modules/protobufjs/dist/minimal/protobuf.min.js client/public/vendor/protobufjs/protobuf.min.js
	cp client/node_modules/protobufjs/dist/minimal/protobuf.min.js.map client/public/vendor/protobufjs/protobuf.min.js.map
	@echo "Copying static assets..."
	mkdir -p client/public
	cp -r client/assets/* client/public/
	@echo "Copying translation files..."
	mkdir -p client/public/locales
	cp client/locales/*.json client/public/locales/
	@echo "Injecting SRI hashes into HTML..."
	go run scripts/version_assets.go

lint: lint-go lint-client
	@echo "✓ Static code analysis passed."

lint-go:
	@echo "Running Go static analysis (go vet)..."
	cd server && go vet ./...

lint-client:
	@echo "Running TypeScript static analysis (tsc --noEmit)..."
	cd client && npx tsc --noEmit

test:
	@echo "Running backend tests..."
	cd server && go test -count=1 ./...
	@echo "Running frontend tests..."
	cd client && npm test

check: lint test
	@echo "✓ All lint and test checks passed."

clean:
	@echo "Cleaning up generated artifacts..."
	rm -f server/companies/*.pb.go server/users/*.pb.go server/common/*.pb.go server/accounting/*.pb.go server/files/*.pb.go server/banking/*.pb.go
	rm -f client/src/proto/compiled_proto.js client/src/proto/compiled_proto.d.ts
	rm -rf client/public/*

run-debug:
	@echo "Starting Delve headless debug server via Docker Compose on port 40000..."
	docker compose -f docker-compose.debug.yml up --build

bootstrap:
	@echo "Running Bootstrap Security Database Initialization..."
	docker compose -f docker-compose.debug.yml build backend-debug
	docker compose -f docker-compose.debug.yml run --rm --entrypoint "/server --bootstrap" backend-debug
