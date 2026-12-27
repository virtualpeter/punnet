.PHONY: build test install clean help

BINARY_NAME=punnet
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null)
LDFLAGS := $(if $(VERSION),-X main.version=$(VERSION),)

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY_NAME) .

test:
	go test ./...

install: build
	go install -ldflags "$(LDFLAGS)" .

clean:
	rm -f $(BINARY_NAME) punnet-linux-amd64 punnet-darwin-amd64 punnet-darwin-arm64

help:
	@echo "build    Build ./punnet"
	@echo "test     Run go test ./..."
	@echo "install  Install punnet with go install"
	@echo "clean    Remove built binaries"
