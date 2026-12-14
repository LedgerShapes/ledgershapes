# scripts

Small Bash helpers for development. No business logic: anything that needs a test belongs in
`internal/`. Every CI step calls a `make` target, not a script directly.
