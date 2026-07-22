DB_URL ?= postgres://ward:ward@localhost:5432/ward?sslmode=disable
S3_URL ?= http://localhost:8333

.PHONY: up down build test e2e

up:
	docker compose up -d --build --wait

down:
	docker compose down -v

build:
	go build -o bin/ward ./cmd/ward
	go build -o bin/ward-server ./cmd/ward-server

test:
	WARD_TEST_DATABASE_URL="$(DB_URL)" WARD_TEST_S3_ENDPOINT="$(S3_URL)" go test ./...

e2e: up
	go test -tags e2e -count=1 -v ./test/e2e/
