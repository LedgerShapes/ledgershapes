# Contributing

## Before you start

1. Install Go (version in `go.mod`), Rust through rustup (version in `rust-toolchain.toml`,
   installed automatically), make, and Docker with Compose v2.
2. `make build test lint validate` must pass before you open a pull request. CI runs the
   same targets. `make lint` installs the pinned golangci-lint into `bin/` on first use.
3. `make help` lists every target.

## Branches, commits, pull requests

| Item | Rule | Example |
|---|---|---|
| Branch | `<type>/<short-topic>`, type in `feat`, `fix`, `chore`, `docs`, `test`, `corpus` | `feat/manifest-schema`, `corpus/addr-muxed-source` |
| Commit / PR title | Conventional Commits, lower case, imperative | `feat(manifest): add entry v0 schema` |
| Scope names | `manifest`, `gen`, `lake`, `replay`, `verdict`, `adapter`, `corpus`, `conform`, `lint`, `guide`, `ci` | |
| PR size | One issue per PR. Under about 400 changed lines of code, not counting XDR files | |
| PR description | What, why, how it was tested, the command a reviewer can run | |
| Review | 1 approval. The author merges | |

`main` is protected: a pull request, one approval and green CI are required, force pushes
are blocked. Pull requests are squash merged and the PR title becomes the commit message.

## Code conventions

### Go

- `gofmt`, `golangci-lint` clean. Errors wrapped with `fmt.Errorf("doing x: %w", err)`.
- `context.Context` is the first parameter of anything that does I/O or can block.
- No global state. Dependencies are passed in. `internal/verdict` and `internal/manifest` do no I/O.
- Table-driven tests. Test files next to the code. Golden files under `testdata/`.
- Logging with `log/slog` to stderr. Stdout is for results only (so `--json` can be piped).
- No `panic` outside `main`. No `init()` with side effects.

### Rust

- `clippy` clean with `-D warnings`. `anyhow` for the binary's errors. No `unwrap()` outside tests.

### Corpus

- `corpus/` is data only. No code, no scripts.
- XDR files are raw binary, not base64, not compressed. One `LedgerCloseMeta` per file.
- File name is the ledger sequence, zero-padded to 8 digits: `00000012.xdr`.
- `corpus/index.json` is generated. Never edit it by hand.

## Layout rules

1. `cmd/` contains no logic that needs a test. If it needs a test, it belongs in `internal/`.
2. Only `pkg/adapter` is importable by other projects. Changes to it need maintainer approval.
3. One pattern = one file in `internal/gen/patterns/` = one directory in `corpus/entries/`,
   with the same id (`addr-muxed-source-payment` ↔ `addr_muxed_source_payment.go`).
4. `conformance/go` and `conformance/js` keep their own dependency files, so the SDK version
   under test is independent from the one the CLI is built with.

## Safety

- Never commit a secret key, a `.env` file, or a binary other than `.xdr` corpus files.
- Transactions are submitted only to a local Quickstart network. Never send a transaction to
  testnet or mainnet. Data from those networks is read only.
- We do not patch upstream projects. Findings are filed upstream with the corpus entry that
  reproduces them.
