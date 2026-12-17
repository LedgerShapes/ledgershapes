# Every CI step calls a target here, so local runs and CI behave the same.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

GO    ?= go
CARGO ?= cargo
BIN   := bin

.PHONY: build build-go build-rust test lint clean

build: build-go build-rust

build-go:
	$(GO) build -ldflags "$(LDFLAGS)" -o $(BIN)/ledgershapes ./cmd/ledgershapes

build-rust:
	cd rust && $(CARGO) build --release -p ls-roundtrip

test:
	$(GO) test ./...
	cd rust && $(CARGO) test

lint:
	golangci-lint run
	cd rust && $(CARGO) clippy -- -D warnings
	cd rust && $(CARGO) fmt --check

clean:
	rm -rf $(BIN)
	cd rust && $(CARGO) clean
