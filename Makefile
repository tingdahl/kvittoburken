export PATH := $(shell go env GOPATH)/bin:$(PATH)

.PHONY: all run-debug bootstrap build-assets build-proto build-proto-go build-proto-js clean

all: build-proto build-assets

build-proto: build-proto-go build-proto-js

build-proto-go:
	@echo "Compiling Go protobufs..."
	cd server && PATH=$(shell go env GOPATH)/bin:$(PATH) protoc --go_out=. --go_opt=paths=source_relative \
		companies/companies.proto users/users.proto common/common.proto transactions/transactions.proto
build-proto-js:
	@echo "Compiling JS protobufs..."
	cd client && npm run build-proto

build-assets: build-proto
	@echo "Compiling frontend assets..."
	cd client && npm run build
	@echo "Copying translation files..."
	mkdir -p client/public/locales
	cp client/locales/*.json client/public/locales/
	@echo "Injecting SRI hashes into HTML..."
	go run scripts/version_assets.go

clean:
	@echo "Cleaning up generated artifacts..."
	rm -f server/companies/*.pb.go server/users/*.pb.go server/common/*.pb.go
	rm -f client/src/compiled_proto.js client/src/compiled_proto.d.ts
	rm -f client/public/compiled_proto.js client/public/compiled_proto.d.ts
	rm -f client/public/*.html
	rm -f client/public/*.map.js
	# Remove hashed assets (JS and CSS)
	find client/public -type f -name "*-*" -exec rm {} +
	# Remove JS files in public that were generated from src
	rm -f client/public/index.js client/public/companies.js client/public/company.js client/public/i18n.js client/public/protobuf.js client/public/proto_test.js
	rm -rf client/public/locales/

run-debug:
	@echo "Starting Delve headless debug server via Docker Compose on port 40000..."
	docker compose -f docker-compose.debug.yml up --build

bootstrap:
	@echo "Running Bootstrap Security Database Initialization..."
	docker compose -f docker-compose.debug.yml build backend-debug
	docker compose -f docker-compose.debug.yml run --rm --entrypoint "/server --bootstrap" backend-debug
