.PHONY: all unit test cluster-test coverage lint generate up down review submit

all: ## Run every check, as GitHub does
	@scripts/check.sh

unit: ## Run only the tests that need neither Docker nor a database
	go test -count=1 ./...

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
	@docker compose port server 8081

down: ## Stop the local Denden, keeping its data
	docker compose --profile claude --profile publish down

review: ## Ask Codex to review all changes since main; NOTES=file says what was settled, POST=report publishes a report
	@NOTES="$$NOTES" scripts/review.sh $(if $(filter command,$(origin POST)),--post "$$POST")

submit: ## Send the current commit of an open pull request to main through GitHub's required check
	@scripts/submit.sh
