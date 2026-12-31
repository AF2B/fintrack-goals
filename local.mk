# The service needs PostgreSQL. The Makefile includes this file.

DB_PORT ?= 54332
SERVER  := postgres://postgres:postgres@127.0.0.1:$(DB_PORT)
export DB_PORT

.PHONY: run migrate db-up db-down test-integration

run: migrate ## Start the service on http://127.0.0.1:8082
	DATABASE_URL="$(SERVER)/postgres" cabal run --verbose=1 fintrack-goals -- serve

migrate: db-up ## Bring the tables of the local database up to date
	DATABASE_URL="$(SERVER)/postgres" cabal run --verbose=1 fintrack-goals -- migrate

db-up: ## Start the local PostgreSQL
	docker compose up --detach --wait

db-down: ## Stop the local PostgreSQL and delete its data
	docker compose down --volumes

test-integration: db-up ## Run every test, the ones that need PostgreSQL included
	docker compose exec --no-TTY postgres sh -c 'createdb --username=postgres test 2>/dev/null || true'
	TEST_DATABASE_URL="$(SERVER)/test" cabal test all $(STRICT) --test-show-details=direct

ci: test-integration
