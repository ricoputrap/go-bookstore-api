TEST_DB_PORT ?= 5433
export TEST_DB_PORT
TEST_DATABASE_URL := postgres://bookstore:bookstore@localhost:$(TEST_DB_PORT)/bookstore_test?sslmode=disable

.PHONY: help run up down test test.unit test.integration test.e2e test.all test-db-up test-db-down lint

help: ## List available targets
	@grep -E '^[a-zA-Z_.-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "%-20s %s\n", $$1, $$2}'

up: ## Start the full stack (API + Postgres) with Docker Compose
	docker compose up --build

down: ## Stop the stack and remove containers
	docker compose down

test: test.unit ## Alias for test.unit

test.unit: ## Fast tests, no database needed
	go test ./internal/...

test-db-up: ## Start the throwaway test database
	docker compose --profile test up --wait db-test

test-db-down: ## Stop the test database
	docker compose --profile test down db-test

test.integration: test-db-up ## Repository tests against real Postgres
	TEST_DATABASE_URL=$(TEST_DATABASE_URL) go test -tags integration -count=1 ./internal/...

test.e2e: test-db-up ## Full-stack HTTP tests against real Postgres
	TEST_DATABASE_URL=$(TEST_DATABASE_URL) go test -tags e2e -count=1 ./tests/e2e/

test.all: test.unit test.integration test.e2e ## Everything

lint: ## Vet the codebase
	go vet ./...
