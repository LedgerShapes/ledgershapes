# Every CI step calls a target here, so local runs and CI behave the same.
# Run `make help` for the list of targets.

# ---- Pinned tool versions ----------------------------------------------------
# Newest golangci-lint that still builds with the Go line pinned in go.mod
# (v2.13.0 and later need Go 1.26). Bump both together.
GOLANGCI_LINT_VERSION := v2.12.2

# ---- Settings ---------------------------------------------------------------
GO     ?= go
CARGO  ?= cargo
BIN    := bin
CORPUS := corpus

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

LEDGERSHAPES  := $(BIN)/ledgershapes
GOLANGCI_LINT := $(BIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)

# Prints a notice for a target whose feature does not exist yet, and succeeds.
not_implemented = @echo "make $@: not implemented yet ($(1))"

.DEFAULT_GOAL := help
.PHONY: help build build-go build-rust test test-go test-rust lint lint-go lint-rust \
        validate gen replay repro clean

help: ## List targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-10s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# ---- Build and test (no Docker) ---------------------------------------------
build: build-go build-rust ## Build bin/ledgershapes and the Rust round-trip binary

build-go:
	$(GO) build -ldflags "$(LDFLAGS)" -o $(LEDGERSHAPES) ./cmd/ledgershapes

build-rust:
	cd rust && $(CARGO) build --locked --release -p ls-roundtrip

test: test-go test-rust ## Run unit tests (Go and Rust)

test-go:
	$(GO) test ./...

test-rust:
	cd rust && $(CARGO) test --locked

lint: lint-go lint-rust ## Run golangci-lint, clippy and rustfmt

lint-go: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run

lint-rust:
	cd rust && $(CARGO) clippy --locked --all-targets -- -D warnings
	cd rust && $(CARGO) fmt --check

# Installed into bin/ under a versioned name, so bumping the version reinstalls it.
$(GOLANGCI_LINT):
	GOBIN="$(CURDIR)/$(BIN)" $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	mv $(BIN)/golangci-lint $@

# ---- Corpus -----------------------------------------------------------------
validate: build-go ## Validate every corpus entry
	$(LEDGERSHAPES) validate $(CORPUS)

# ---- Need Docker, not implemented yet ---------------------------------------
gen: ## Regenerate one entry on a local network: make gen ENTRY=<id>
	$(call not_implemented,needs the entry generator)

replay: ## Replay the corpus into an indexer: make replay ADAPTER=<name> REF=<commit>
	$(call not_implemented,needs the replay harness)

repro: ## Run every reproduction file with --expect
	$(call not_implemented,needs the replay harness)

# ---- Housekeeping -----------------------------------------------------------
clean: ## Remove build output
	rm -rf $(BIN)
	cd rust && $(CARGO) clean
