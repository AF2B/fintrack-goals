# The single entry point of the project: a laptop and CI run the same targets.

SHELL := /bin/bash
.DEFAULT_GOAL := help

APP            := fintrack-goals
BUILD_DIR      := bin
FUZZ_TIME      ?= 30s
GOVULNCHECK    := golang.org/x/vuln/cmd/govulncheck@v1.11.0

# Extra targets of a service; a command-line tool has none.
-include service.mk

.PHONY: help install run build test fuzz bench lint format format-check vuln check ci clean

help: ## List the available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

install: ## Download the dependencies
	go mod download

run: ## Run the application
	go run ./cmd/$(APP) $(ARGS)

build: ## Build the binary into bin/
	go build -trimpath -o $(BUILD_DIR)/$(APP) ./cmd/$(APP)

test: ## Run the tests with the race detector and coverage
	go test -race -count=1 -cover ./...

fuzz: ## Fuzz every target for FUZZ_TIME each
	@set -euo pipefail; \
	for package in $$(go list ./...); do \
		for target in $$(go test -list '^Fuzz' "$$package" | grep '^Fuzz' || true); do \
			go test -run='^$$' -fuzz="^$$target$$" -fuzztime=$(FUZZ_TIME) "$$package"; \
		done; \
	done

bench: ## Run the benchmarks
	go test -run='^$$' -bench=. -benchmem ./...

lint: ## Lint, failing on any warning
	go vet ./...
	golangci-lint run ./...

format: ## Format the sources
	golangci-lint fmt ./...

format-check: ## Fail when a file is not formatted
	golangci-lint fmt --diff ./...

vuln: ## Look for known vulnerabilities in the code that is reached
	go run $(GOVULNCHECK) ./...

check: format-check lint test ## What a change must pass before a push

ci: check vuln build ## Everything the pipeline enforces

clean: ## Remove the build output
	rm -rf $(BUILD_DIR)
