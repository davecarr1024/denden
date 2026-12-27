.PHONY: all unit test cluster-test coverage lint generate up down review submit

all: ## Run every check, as GitHub does
	@scripts/check.sh

unit: ## Run only the tests that need neither Docker nor a database
	go test ./...

test: ## Run the unit, database, and browser tests
	@scripts/test.sh

cluster-test: ## Run the tests that kill and restart containers
	@scripts/cluster-test.sh

coverage: ## Combine coverage from the last test and cluster-test, and require 100%
	@scripts/coverage.sh

lint: ## Check style and generated code
	@scripts/lint.sh

generate: ## Regenerate code from the API definitions
	buf generate

up: ## Start Denden locally and show its address
	docker compose up --build --detach --wait
	@docker compose port server 8080

down: ## Stop the local Denden, keeping its data
	docker compose --profile claude down

review: ## Ask Codex, using Astra, to review the staged changes; NOTES=file tells it what was settled
	@NOTES="$$NOTES" scripts/review.sh

submit: ## Send the current commit to main through GitHub's required check
	@scripts/submit.sh
