export PATH := /Applications/Docker.app/Contents/Resources/bin:$(PATH)
DOCKER := /Applications/Docker.app/Contents/Resources/bin/docker
COMPOSE := $(DOCKER) compose -f docker/compose.dev.yml --env-file docker/.env
PROFILE_FLAGS := $(foreach p,$(PROFILES),--profile $(p))

.PHONY: run build test lint deps up down ps logs migrate-up migrate-down migrate-status docker-build docker-test docker-run share unshare share-url

deps:
	go mod tidy && go mod download

run:
	go run ./cmd/api

build:
	go build -o bin/mrta-api ./cmd/api
	go build -o bin/mrta-migrate ./cmd/migrate

test:
	go test -v -race ./...

lint:
	golangci-lint run ./...

migrate-up:
	go run ./cmd/migrate up

migrate-down:
	go run ./cmd/migrate down

migrate-status:
	go run ./cmd/migrate status

# Docker workflows (no local Go installation required!)
docker-build:
	$(DOCKER) build -t mrta-api-service:dev .

docker-test:
	$(DOCKER) run --rm -v "$(CURDIR):/src" -v mrta-gomodcache:/go/pkg/mod -w /src golang:1.25-alpine sh -c "go mod tidy && go test -v ./..."

docker-run: docker-build
	$(DOCKER) run --rm -p 8080:8080 --name mrta-api mrta-api-service:dev

up:
	$(COMPOSE) $(PROFILE_FLAGS) up -d --build

down:
	$(COMPOSE) $(PROFILE_FLAGS) down

ps:
	$(COMPOSE) ps

logs:
	$(COMPOSE) logs -f api

share:
	$(COMPOSE) --profile share up -d web tunnel

unshare:
	$(COMPOSE) --profile share stop tunnel && $(COMPOSE) --profile share rm -f tunnel

share-url:
	$(COMPOSE) --profile share logs tunnel | grep -oE 'https://[a-zA-Z0-9-]+\.trycloudflare\.com' | tail -n 1
