# spike

Throwaway Sprint 0 code. This directory is deleted before `v0.1.0`. Ideas that work move to
`internal/` in Sprint 1.

## Part A: capture (F2)

Produce rare ledger shapes, capture their `LedgerCloseMeta`, check them, and write a draft
corpus entry for each under `spike/out/<entry-id>/`.

```bash
spike/quickstart.sh start                      # local network, prints image digest and protocol
go run ./spike/capture signed-payload          # P… signer with a 32-byte payload (PR 729)
go run ./spike/capture muxed-ttl               # M… op source on ExtendFootprintTtl (PR 753)
go run ./spike/capture muxed-payment           # fallback for muxed-ttl: M… op source on a payment
go run ./spike/capture testnet                 # testnet ledger 4437357, read only (Q-7)
make build-rust && rust/target/release/ls-roundtrip spike/out/*/ledgers/*.xdr
spike/quickstart.sh stop
```

Each capture command:

1. Runs the shape: funds random accounts with friendbot and submits the transactions. Local
   network only: the command refuses any other passphrase.
2. Fetches every ledger from the first setup ledger to the focus ledger with `getLedgers`.
3. Decodes each ledger with the Go SDK, checks its sequence, and checks that re-encoding gives
   the same bytes.
4. Finds the transaction in the focus ledger and checks the pattern is really there, in the
   envelope and in the meta.
5. Writes the raw XDR files and a draft `entry.json` (manifest-spec §2). Expected facts come
   from the shape's own inputs, not from decoding the ledger (D-12).

`testnet` loads no key and sends nothing. Public RPC keeps only about 7 days of ledgers, so it
reads the ledger from the public testnet data lake (Galexie layout, AWS open data) and takes
its expected facts from values read by a person on Horizon.

A command refuses to overwrite an existing entry. Delete the directory to capture again. Keys
are random per run and never written to disk, so a recapture produces new hashes.

| Path | Role |
|---|---|
| `quickstart.sh` | Start or stop Quickstart, pinned by digest |
| `capture/main.go` | Flags and commands |
| `capture/shapes.go` | The rare shapes: what to submit, the facts to expect, the checks on the ledger |
| `capture/chain.go` | Local network access: friendbot, submit, simulate and assemble |
| `capture/ledgers.go` | Fetch from RPC or a data lake, decode, Go round trip |
| `capture/capture.go` | The local and testnet flows |
| `capture/entry.go` | Draft `entry.json` types and writer |
| `out/` | The sample entries (committed: they are RFP evidence) |
