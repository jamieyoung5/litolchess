.PHONY: all build run run-server test clean fmt vet check

all: check

build:
	go build -o bin/littolchess ./cmd

run:
	go run ./cmd/litolchess

run-server:
	go run ./cmd/litolchess-server

test:
	go test ./...

clean:
	rm -rf bin

fmt:
	go fmt ./...

vet:
	go vet ./...

check: fmt vet test
