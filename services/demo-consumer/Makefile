.PHONY: vet test build run

vet:
	go vet ./...

test:
	go test -race ./...

build:
	go build -o bin/demo-consumer ./cmd/demo-consumer

run:
	go run ./cmd/demo-consumer
