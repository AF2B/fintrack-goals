# Targets that only a service needs; the Makefile includes this file.

# `make run` starts the service; any other command: make run ARGS="version"
ARGS ?= serve

DB_PORT          ?= 54332
LOCAL_DB         := postgres://postgres:postgres@127.0.0.1:$(DB_PORT)
DATABASE_URL     ?= $(LOCAL_DB)/postgres?sslmode=disable
IMAGE            ?= $(APP):local
export DB_PORT DATABASE_URL

.PHONY: db-up db-down migrate test-integration image

run: db-up

db-up: ## Start the local PostgreSQL
	docker compose up --detach --wait

db-down: ## Stop the local PostgreSQL and delete its data
	docker compose down --volumes

migrate: db-up ## Apply the migrations to DATABASE_URL
	go run ./cmd/$(APP) migrate

test-integration: db-up ## Run the tests that need PostgreSQL
	docker compose exec -T postgres sh -c "psql -qU postgres -tc \"SELECT 1 FROM pg_database WHERE datname = 'test'\" | grep -q 1 || createdb -U postgres test"
	TEST_DATABASE_URL="$(LOCAL_DB)/test?sslmode=disable" go test -race -count=1 ./internal/...

image: ## Build the container image
	docker build --tag $(IMAGE) .

ci: test-integration
