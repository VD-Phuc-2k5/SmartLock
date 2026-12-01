.PHONY: dev build test generate

dev:
	go run ./cmd/api

build:
	go build -o /tmp/smartlock-api ./cmd/api

test:
	go test -race ./...

generate:
	go tool github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen --config api/oapi-codegen.yaml api/openapi.yaml
