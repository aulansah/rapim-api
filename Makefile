.PHONY: tidy run test test-int up down fmt vet

DB_TEST_URL ?= postgres://rapim:rapim@localhost:5432/rapim_test?sslmode=disable
REDIS_TEST_URL ?= redis://localhost:6379/1

tidy:        ## resolve dependencies (creates go.sum)
	go mod tidy

run: tidy    ## run locally (needs `make up` for Postgres/Redis)
	SEED=true go run ./cmd/api

test:        ## unit tests only (integration tests auto-skip)
	go test ./...

test-int:    ## full suite against Docker Postgres + Redis
	docker compose up -d db redis
	docker compose exec -T db sh -c 'until pg_isready -U rapim; do sleep 1; done; psql -U rapim -tc "SELECT 1 FROM pg_database WHERE datname='"'"'rapim_test'"'"'" | grep -q 1 || createdb -U rapim rapim_test'
	TEST_DATABASE_URL='$(DB_TEST_URL)' TEST_REDIS_URL='$(REDIS_TEST_URL)' go test -race -count=1 ./...

up:          ## start the whole stack (db, redis, api)
	docker compose up --build

down:
	docker compose down

fmt:
	gofmt -w .

vet:
	go vet ./...
