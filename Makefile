.PHONY: all build run run-temp run-server test clean clean-ids fmt vet check mocks

NAME ?= guest
SERVER_DIR = $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/litolchess-server

all: check

build:
	go build -o bin/ ./cmd/...

run:
	go run ./cmd/litolchess

run-temp:
	go build -o bin/ ./cmd/litolchess
	XDG_CONFIG_HOME=/tmp/litolchess/$(NAME) bin/litolchess

run-server:
	go run ./cmd/litolchess-server

test:
	go test ./...

clean:
	rm -rf bin

# delete the run-temp identities and the server's certificate and key
clean-ids:
	rm -rf /tmp/litolchess
	rm -f $(SERVER_DIR)/cert.pem $(SERVER_DIR)/key.pem

fmt:
	go fmt ./...

vet:
	go vet ./...

mocks:
	mockery

check: fmt vet test
