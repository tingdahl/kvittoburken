.PHONY: run-debug bootstrap

run-debug:
	@echo "Starting Delve headless debug server via Docker Compose on port 40000..."
	docker compose -f docker-compose.debug.yml up --build

bootstrap:
	@echo "Running Bootstrap Security Database Initialization..."
	docker compose -f docker-compose.debug.yml build backend-debug
	docker compose -f docker-compose.debug.yml run --rm --entrypoint "/server --bootstrap" backend-debug
