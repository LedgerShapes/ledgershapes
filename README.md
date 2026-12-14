# LedgerShapes

A shared test kit for apps that read the Stellar ledger. Indexers, wallet backends and SDKs
are usually tested on common transactions and break on rare but valid ones. LedgerShapes is a
corpus of those rare ledgers (`corpus/`), a harness that replays them into an indexer offline
(`ledgershapes replay`), and a report that says which entry was mishandled, dropped, or halted
the pipeline. Status: early development, commands are stubs.

**Build** (needs Go 1.25+, Rust via rustup, and make):

    make build test            # builds bin/ledgershapes and the Rust round-trip checker
    ./bin/ledgershapes --version

Contributing: see [CONTRIBUTING.md](CONTRIBUTING.md). License: [Apache-2.0](LICENSE).
