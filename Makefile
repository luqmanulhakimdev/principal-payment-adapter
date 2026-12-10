.PHONY: up down build run migrate-up migrate-down seed test test-race test-integration lint

DATABASE_URL ?= postgres://postgres:postgres@localhost:5432/payment_db?sslmode=disable

up:
	docker compose up --build -d

down:
	docker compose down -v

build:
	mkdir -p bin
	go build -o bin/api ./cmd/api
	go build -o bin/mock-principal ./cmd/mock-principal
	go build -o bin/migrate ./cmd/migrate

run:
	@echo "Starting Mock Principal and Payment Adapter..."
	@(trap 'kill 0' SIGINT SIGTERM; \
	  go run ./cmd/mock-principal & \
	  go run ./cmd/api & \
	  wait)

migrate-up:
	DATABASE_URL=$(DATABASE_URL) go run ./cmd/migrate -direction=up

migrate-down:
	DATABASE_URL=$(DATABASE_URL) go run ./cmd/migrate -direction=down

seed:
	psql "$(DATABASE_URL)" -f scripts/seed.sql

test:
	go test -v ./...

test-race:
	go test -race -count=1 ./...

test-integration:
	go test -race -count=1 ./tests/...

lint:
	@test -z "$$(gofmt -l .)" || (echo "gofmt found unformatted files:" && gofmt -l . && exit 1)
	go vet ./...
