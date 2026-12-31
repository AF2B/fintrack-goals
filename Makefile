# The single entry point of the project: a laptop and CI run the same targets.

SHELL := /bin/bash
.DEFAULT_GOAL := help

SOURCES      = $(shell git ls-files --cached --others --exclude-standard '*.hs')
STRICT      := --ghc-options=-Werror
OSV_SCANNER := ghcr.io/google/osv-scanner:v2.8.1
GITLEAKS    := ghcr.io/gitleaks/gitleaks:v8.30.1

# Targets that only this repository needs.
-include local.mk

.PHONY: help install build test bench lint format format-check docs audit secrets check ci clean

help: ## List the available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

install: ## Download and build the dependencies
	cabal update
	cabal build all --only-dependencies --enable-tests

build: ## Build everything, failing on any warning
	cabal build all $(STRICT)

test: ## Run the tests; the ones of the database only run with TEST_DATABASE_URL
	cabal test all $(STRICT) --test-show-details=direct

bench: ## Run the benchmarks
	cabal bench all --benchmark-options='+RTS -T'

lint: ## Lint, failing on any suggestion
	hlint $(SOURCES)

format: ## Format the sources
	fourmolu --mode inplace $(SOURCES)

format-check: ## Fail when a file is not formatted
	fourmolu --mode check $(SOURCES)

docs: ## Build the reference, failing when a public name has no documentation
	cabal haddock all --disable-documentation --haddock-options=--optghc=-Werror 2>&1 | tee /tmp/$(notdir $(CURDIR))-docs.log
	@! grep --extended-regexp 'Missing documentation|^ +[0-9]{1,2}% .* in ' /tmp/$(notdir $(CURDIR))-docs.log

audit: ## Look for known vulnerabilities in the dependencies
	cabal freeze
	docker run --rm --volume "$(CURDIR):/project:ro" $(OSV_SCANNER) \
		scan source --config /project/osv-scanner.toml --lockfile /project/cabal.project.freeze; result=$$?; rm cabal.project.freeze; exit $$result

secrets: ## Look for secrets in the whole history
	docker run --rm --volume "$(CURDIR):/repository:ro" $(GITLEAKS) git --redact --no-banner /repository

check: format-check lint build test ## What a change must pass before a push

ci: check docs audit secrets ## Everything the pipelines enforce

clean: ## Remove the build output
	cabal clean
