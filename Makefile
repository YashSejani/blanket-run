SHELL := /bin/bash
STACK        ?= blanket-run
REGION       ?= ap-south-1
TABLE        ?= BlanketRun
DDB_ENDPOINT ?= http://localhost:8000
DDB_CONTAINER = blanketrun-ddb

stack_output = $(shell aws cloudformation describe-stacks --stack-name $(STACK) --region $(REGION) \
	--query "Stacks[0].Outputs[?OutputKey=='$(1)'].OutputValue" --output text)

.PHONY: dev-db dev-db-stop test run-api seed-local reset-local seed reset deploy-api deploy-web race lint outputs

## ---- local ----
dev-db: ## Start DynamoDB Local (in-memory) and create + seed the table
	@docker ps --format '{{.Names}}' | grep -q '^$(DDB_CONTAINER)$$' || \
		docker run -d --rm --name $(DDB_CONTAINER) -p 8000:8000 amazon/dynamodb-local -jar DynamoDBLocal.jar -inMemory -sharedDb
	@sleep 1
	cd backend && go run ./cmd/seed -endpoint $(DDB_ENDPOINT) -table $(TABLE) -create-table -reset

dev-db-stop:
	-docker stop $(DDB_CONTAINER)

test: ## Integration tests against DynamoDB Local
	cd backend && DDB_ENDPOINT=$(DDB_ENDPOINT) go test ./... -count=1

run-api: ## Run the API locally on :8080 against DynamoDB Local
	cd backend && DDB_ENDPOINT=$(DDB_ENDPOINT) TABLE_NAME=$(TABLE) go run ./cmd/api

reset-local:
	cd backend && go run ./cmd/seed -endpoint $(DDB_ENDPOINT) -table $(TABLE) -reset

## ---- AWS ----
deploy-api: ## Build and deploy the SAM stack
	sam build && sam deploy

seed: ## Load demo data into the deployed table
	cd backend && AWS_REGION=$(REGION) go run ./cmd/seed -table $(TABLE)

reset: ## Wipe and reload demo data in the deployed table
	cd backend && AWS_REGION=$(REGION) go run ./cmd/seed -table $(TABLE) -reset

deploy-web: ## Build the Next.js static export and publish it to Amplify Hosting
	./scripts/deploy-web.sh $(STACK) $(REGION)

race: ## Fire two simultaneous claims on one bundle at the live API
	./scripts/race.sh "$(or $(API),$(call stack_output,ApiUrl))"

outputs:
	@aws cloudformation describe-stacks --stack-name $(STACK) --region $(REGION) --query "Stacks[0].Outputs" --output table

lint:
	cd backend && go vet ./...
	sam validate --lint
