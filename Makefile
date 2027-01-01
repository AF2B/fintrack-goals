# The single entry point of the project: a laptop and CI run the same targets.

SHELL := /bin/bash
.DEFAULT_GOAL := help

OSV_SCANNER := ghcr.io/google/osv-scanner:v2.8.1
GITLEAKS    := ghcr.io/gitleaks/gitleaks:v8.30.1

# Targets that only this repository needs.
-include local.mk

.PHONY: help install test lint format format-check conventions reflection outdated audit secrets check ci clean

help: ## List the available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

install: ## Download the dependencies and the tools
	for alias in test lint fmt; do clojure -P -M:$$alias || exit 1; done
	bb -e nil

test: ## Run the tests that need nothing else
	clojure -M:test --focus :unit

lint: ## Lint, failing on any warning
	clojure -M:lint

format: ## Format the sources
	clojure -M:fmt fix

format-check: ## Fail when a file is not formatted
	clojure -M:fmt check

conventions: ## Check the documentation of the public names and the layout
	bb -x borba.tooling.conventions/check

reflection: ## Fail when a call needs reflection
	bb -x borba.tooling.reflection/check

outdated: ## List the dependencies that have a newer version
	clojure -M:outdated

audit: ## Look for known vulnerabilities in the dependencies
	bb -x borba.tooling.sbom/generate
	docker run --rm --volume "$(CURDIR):/project:ro" $(OSV_SCANNER) \
		scan source --config /project/osv-scanner.toml --lockfile /project/target/sbom.cdx.json

secrets: ## Look for secrets in the whole history
	docker run --rm --volume "$(CURDIR):/repository:ro" $(GITLEAKS) git --redact --no-banner /repository

check: format-check lint conventions reflection test ## What a change must pass before a push

ci: check audit secrets ## Everything the pipelines enforce

clean: ## Remove the build output
	rm -rf target .cpcache
