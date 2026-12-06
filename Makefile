GO ?= go
COMPOSE := docker compose -f deploy/docker-compose.yml

-include .env
export

.PHONY: db-up db-down run build test test-integration lint

db-up: ## Start local Postgres (dev + test) and wait until healthy
	$(COMPOSE) up -d --wait

db-down: ## Stop local Postgres (dev volume is kept, test database is discarded)
	$(COMPOSE) down

run: ## Run the backend against the local database
	cd backend && $(GO) run ./cmd/belka

build: ## Build the backend binary into bin/
	cd backend && $(GO) build -o ../bin/belka ./cmd/belka

test: ## Unit tests
	cd backend && $(GO) test ./...

test-integration: ## Integration tests against BELKA_TEST_DATABASE_URL
	cd backend && $(GO) test -tags integration -count=1 ./...

lint: ## golangci-lint
	cd backend && golangci-lint run ./...
