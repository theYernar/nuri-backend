.PHONY: run build test sqlc migrate-up docker-up docker-down

run:
	CGO_ENABLED=0 go run ./cmd/api

build:
	CGO_ENABLED=0 go build -o bin/nuri-api ./cmd/api

test:
	CGO_ENABLED=0 go test ./...

sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@latest generate

migrate-up:
	CGO_ENABLED=0 go run ./cmd/api -migrate-only

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down
