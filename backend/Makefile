LINT := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
.PHONY: help init run build clean deps tidy fmt fmt-check lint lint-fix vet test test-race test-cover ci
help:
	@grep '^.PHONY' Makefile | cut -d' ' -f2-
init:
	@test -f .env || (umask 077 && cp .env.example .env)
	go mod download
run:
	go run ./cmd/server
build:
	go build -o bin/server ./cmd/server
	go build -o bin/migrate ./cmd/migrate
clean:
	rm -f bin/server bin/migrate coverage.out
deps:
	go mod download
tidy:
	go mod tidy

.PHONY: docs
docs:
	mkdir -p docs
	go run ./cmd/server -openapi > docs/openapi.json.tmp && mv docs/openapi.json.tmp docs/openapi.json

.PHONY: migrate-create migrate-up migrate-down migrate-status migrate-version
export NAME
migrate-create:
	go run ./cmd/migrate create "$$NAME"
migrate-up migrate-down migrate-status migrate-version:
	go run ./cmd/migrate $(@:migrate-%=%)

fmt:
	go fmt ./...
fmt-check:
	@test -z "$$(gofmt -l cmd internal pkg)" || (gofmt -l cmd internal pkg && exit 1)
lint:
	$(LINT) run
lint-fix:
	$(LINT) run --fix
vet:
	go vet ./...
test:
	go test ./...
test-race:
	go test -race -count=1 ./...
test-cover:
	go test -coverprofile=coverage.out ./...
ci: fmt-check vet test-race build lint

DC := docker compose
.PHONY: down restart logs ps docker-up docker-build docker-check
.PHONY: up
up:
	$(DC) up -d --wait postgres redis minio
down restart logs ps:
	$(DC) --profile app $@
docker-check:
	$(DC) --profile app config --quiet
docker-build:
	$(DC) build api
docker-up: docker-build up
	$(DC) run --rm --no-deps --entrypoint /app/migrate api up
	$(DC) --profile app up -d --wait
.PHONY: db-shell
db-shell:
	$(DC) exec postgres sh -c 'psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB"'


.PHONY: test-e2e
test-e2e:
	SLOY_E2E_TEST=1 go test -race -count=1 -run '^(TestAuthAccountsE2E|TestS3BucketIntegration|TestImagesStorageIntegration)$$' ./internal/app
