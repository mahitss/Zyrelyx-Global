.PHONY: vet test build run

vet:
	go vet ./...

test:
	go test -race ./...

build:
	go build -o bin/suturehook ./cmd/suturehook

run:
	go run ./cmd/suturehook
