.PHONY: run-debug bootstrap build-assets

build-assets:
	@echo "Compiling frontend assets..."
	cd client && npm run build
	@echo "Copying translation files..."
	mkdir -p client/public/locales
	cp client/locales/*.json client/public/locales/
	@echo "Injecting SRI hashes into HTML..."
	go run scripts/version_assets.go


run-debug:
	@echo "Starting Delve headless debug server via Docker Compose on port 40000..."
	docker compose -f docker-compose.debug.yml up --build

bootstrap:
	@echo "Running Bootstrap Security Database Initialization..."
	docker compose -f docker-compose.debug.yml build backend-debug
	docker compose -f docker-compose.debug.yml run --rm --entrypoint "/server --bootstrap" backend-debug
