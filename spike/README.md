# spike

Throwaway Sprint 0 code. This directory is deleted before `v0.1.0`. Ideas that work move to
`internal/` in Sprint 1.

## Part A: capture

Produce rare ledger shapes, capture their `LedgerCloseMeta`, check them, and write a draft
corpus entry for each under `spike/out/<entry-id>/`.

```bash
spike/quickstart.sh start                      # local network, prints image digest and protocol
go run ./spike/capture signed-payload          # P… signer with a 32-byte payload (PR 729)
go run ./spike/capture muxed-ttl               # M… op source on ExtendFootprintTtl (PR 753)
go run ./spike/capture muxed-payment           # fallback for muxed-ttl: M… op source on a payment
go run ./spike/capture testnet                 # testnet ledger 4437357, read only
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
   from the shape's own inputs, not from decoding the ledger.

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
| `out/` | The sample entries at protocol 30 (committed: they are RFP evidence) |
| `out-p29/` | The same local shapes captured at protocol 29, for readers on Go SDK v0.7.3 |
| `lake/main.go` | Write one entry to an S3 bucket in the data lake layout, with the SDK datastore package |
| `replay.sh` | Replay one entry into one wallet-backend ref, offline, and print a verdict |
| `replay-out/` | Logs and query output of each replay run (not committed) |

## Part B: replay

Replay an entry into a wallet-backend commit and see whether ingestion passes the focus ledger.

```bash
# Once per ref: build the image from a checkout of github.com/stellar/wallet-backend.
git -C <wallet-backend> worktree add ../wb-<ref> <ref>
docker build -t ls-wallet-backend:<ref> --build-arg GIT_COMMIT=$(git -C <wallet-backend> rev-parse <ref>) ../wb-<ref>

spike/replay.sh 2a0a84e spike/out/addr-signed-payload-signer-testnet   # halted
spike/replay.sh 2c87335 spike/out/addr-signed-payload-signer-testnet   # reached
spike/replay.sh f8e5786d spike/out-p29/addr-muxed-source-extend-ttl    # halted
spike/replay.sh bb0b162b spike/out-p29/addr-muxed-source-extend-ttl    # reached
```

What `replay.sh` does:

1. Starts SeaweedFS (S3) and TimescaleDB, pinned by digest. wallet-backend and the database
   sit on an internal Docker network with no route out. The object store also sits on the
   default bridge so the host can write to it.
2. Writes the entry with `spike/lake`: one ledger per file, `.config.json` from the SDK's
   `PublishConfig`, object keys from the SDK schema. Nothing about the layout is hand-written.
3. Runs the ref's own `migrate up`, then seeds the `ingest_store` cursor at `first - 1`. On an
   empty database live ingestion ignores `START_LEDGER` and starts from the history archive's
   latest checkpoint, which is neither offline nor the entry's range.
4. Runs `wallet-backend ingest` with the datastore backend and a restart policy, and polls the
   `latest_ingest_ledger` cursor.
5. Prints a verdict, the first error line, and what the focus ledger left in `transactions`,
   `state_changes` (signer rows) and `transactions_accounts`.

| Verdict | Meaning |
|---|---|
| `reached` | the cursor reached the entry's last ledger |
| `halted` | ingestion started, the cursor stopped before the last ledger, and the process kept restarting |
| `no-start` | the process kept restarting before it began ingesting: a configuration problem |
| `stuck` | none of the above by the deadline |

wallet-backend pins Go SDK v0.7.3, which cannot decode protocol 30 ledger headers
(`'3' is not a valid StellarValueType enum value`). Replay the testnet entry or the
`out-p29/` entries into it. To capture at protocol 29:

```bash
PROTOCOL=29 spike/quickstart.sh start
go run ./spike/capture -out spike/out-p29 muxed-ttl
```
