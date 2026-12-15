package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/stellar/go-stellar-sdk/clients/rpcclient"
	"github.com/stellar/go-stellar-sdk/network"
	rpcproto "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/support/datastore"
)

// localPassphrase is the passphrase of a Quickstart network in --local mode.
// captureLocal refuses to submit to any other network.
const localPassphrase = "Standalone Network ; February 2017"

// captureLocal runs one shape on the local network, captures its ledgers, checks
// the focus ledger holds the pattern, and writes the draft entry.
func captureLocal(ctx context.Context, cfg config, s shape) error {
	if err := ensureNew(cfg.outDir, s.meta.ID); err != nil {
		return err
	}
	c, err := newChain(ctx, cfg.rpcURL, cfg.friendbotURL)
	if err != nil {
		return err
	}
	defer closeQuietly(c.rpc)
	if c.passphrase != localPassphrase {
		return fmt.Errorf("refusing to submit: %s is %q, not the local network", cfg.rpcURL, c.passphrase)
	}

	start := time.Now()
	p, err := s.run(ctx, c)
	if err != nil {
		return fmt.Errorf("%s: %w", s.meta.ID, err)
	}
	ledgers, err := fetchFromRPC(ctx, c.rpc, p.first, p.focus)
	if err != nil {
		return err
	}
	tx, err := findTx(ledgers[len(ledgers)-1], c.passphrase, p.txHash)
	if err != nil {
		return err
	}
	if err := p.verify(tx); err != nil {
		return fmt.Errorf("%s: focus ledger %d: %w", s.meta.ID, p.focus, err)
	}

	src := source{Type: "local", NetworkPassphrase: c.passphrase, Generator: s.command, CoreVersion: coreVersion(ctx, c.rpc)}
	dir, err := writeEntry(cfg.outDir, newEntry(s.meta, src, ledgers, p.focus, p.facts), ledgers)
	if err != nil {
		return err
	}
	report(dir, s.meta.ID, ledgers, p.focus, p.txHash, time.Since(start))
	return nil
}

// Testnet ledger 4437357 holds the P… signer described in wallet-backend PR 729.
// The expected values below were read by a person from Horizon testnet
// (/ledgers/4437357/operations) on 2026-12-15: a source independent of the XDR
// this command captures and decodes (corpus.md §6).
const (
	testnetLedger  uint32 = 4437357
	testnetTxHash         = "d9f78749cd01297cd5f22c7f2c798c9eec93d56f399e1c4cc2f8977ca52b9fed"
	testnetAccount        = "GBCK2RYYLIYOSHBEL2FQLAVRSHRH3GP3ID476SGKBV7BEZHMQ6NSBB7B"
	testnetSigner         = "PBCK2RYYLIYOSHBEL2FQLAVRSHRH3GP3ID476SGKBV7BEZHMQ6NSAAAAAAB55LN6AANMS"
)

var testnetMeta = entryMeta{
	ID:         "addr-signed-payload-signer-testnet",
	Title:      "The testnet SetOptions from wallet-backend PR 729 that adds a signed-payload signer",
	Family:     "address",
	CAPs:       []string{"CAP-0040"},
	SEPs:       []string{"SEP-0023"},
	Introduced: 19,
	Why:        "A signed-payload signer key is 40 to 100 bytes. Here the signer is built on the account's own key, so code that reduces a P signer to its G key collides with the master key.",
	Sightings:  []string{"https://github.com/stellar/wallet-backend/pull/729"},
	Guide:      "guide/addresses.md#signed-payload-signers",
}

// captureTestnet reads testnet ledger 4437357 (Q-7). No key is loaded and
// nothing is sent. It first tries public RPC, then the public data lake.
func captureTestnet(ctx context.Context, cfg config) error {
	if err := ensureNew(cfg.outDir, testnetMeta.ID); err != nil {
		return err
	}
	start := time.Now()
	httpClient := &http.Client{Timeout: 60 * time.Second}

	rpc := rpcclient.NewClient(cfg.testnetRPC, httpClient)
	defer closeQuietly(rpc)
	if health, err := rpc.GetHealth(ctx); err == nil {
		fmt.Printf("testnet RPC %s: ledgers %d..%d (retention %d)\n",
			cfg.testnetRPC, health.OldestLedger, health.LatestLedger, health.LedgerRetentionWindow)
	}
	_, rpcErr := rpc.GetLedgers(ctx, rpcproto.GetLedgersRequest{
		StartLedger: testnetLedger, Pagination: &rpcproto.LedgerPaginationOptions{Limit: 1},
	})
	fmt.Printf("testnet RPC getLedgers(%d): %v\n", testnetLedger, errOrOK(rpcErr))

	schema, err := lakeSchema(ctx, httpClient, cfg.testnetLake)
	if err != nil {
		return err
	}
	l, err := fetchFromLake(ctx, httpClient, cfg.testnetLake, schema, testnetLedger)
	if err != nil {
		return err
	}
	fmt.Printf("data lake %s: ledger %d, %d bytes\n", cfg.testnetLake, l.Seq, len(l.Raw))

	tx, err := findTx(l, network.TestNetworkPassphrase, testnetTxHash)
	if err != nil {
		return err
	}
	if err := wantSignerAdded(tx, testnetAccount, testnetSigner, 1); err != nil {
		return fmt.Errorf("ledger %d no longer holds the PR 729 signer: %w", testnetLedger, err)
	}

	res := included{Hash: testnetTxHash, Ledger: testnetLedger}
	facts := []fact{
		txFact(res, testnetAccount),
		{Kind: "participant", Ledger: testnetLedger, TxHash: testnetTxHash, Address: testnetAccount},
		signerFact(testnetLedger, testnetTxHash, testnetAccount, testnetSigner, 1),
	}
	src := source{Type: "testnet", NetworkPassphrase: network.TestNetworkPassphrase}
	ledgers := []capturedLedger{l}
	dir, err := writeEntry(cfg.outDir, newEntry(testnetMeta, src, ledgers, testnetLedger, facts), ledgers)
	if err != nil {
		return err
	}
	report(dir, testnetMeta.ID, ledgers, testnetLedger, testnetTxHash, time.Since(start))
	return nil
}

// lakeSchema reads the lake's .config.json manifest, written by Galexie.
func lakeSchema(ctx context.Context, client *http.Client, lakeURL string) (datastore.DataStoreSchema, error) {
	body, err := httpGet(ctx, client, lakeURL+"/.config.json")
	if err != nil {
		return datastore.DataStoreSchema{}, err
	}
	var manifest struct {
		NetworkPassphrase   string `json:"networkPassphrase"`
		Compression         string `json:"compression"`
		LedgersPerBatch     uint32 `json:"ledgersPerBatch"`
		BatchesPerPartition uint32 `json:"batchesPerPartition"`
	}
	if err := json.Unmarshal(body, &manifest); err != nil {
		return datastore.DataStoreSchema{}, fmt.Errorf("lake manifest: %w", err)
	}
	if manifest.NetworkPassphrase != network.TestNetworkPassphrase || manifest.Compression != "zstd" {
		return datastore.DataStoreSchema{}, fmt.Errorf("lake manifest: network %q, compression %q", manifest.NetworkPassphrase, manifest.Compression)
	}
	return datastore.DataStoreSchema{LedgersPerFile: manifest.LedgersPerBatch, FilesPerPartition: manifest.BatchesPerPartition}, nil
}

func coreVersion(ctx context.Context, rpc *rpcclient.Client) string {
	info, err := rpc.GetVersionInfo(ctx)
	if err != nil {
		return ""
	}
	return info.CaptiveCoreVersion
}

func report(dir, id string, ledgers []capturedLedger, focus uint32, txHash string, took time.Duration) {
	fmt.Printf("%s  ledgers %d..%d  focus %d  protocol %d  tx %s\n",
		id, ledgers[0].Seq, ledgers[len(ledgers)-1].Seq, focus, ledgers[len(ledgers)-1].Protocol, txHash)
	fmt.Printf("  go round trip OK, pattern found in focus ledger, wrote %s (%s)\n", dir, took.Round(time.Millisecond))
}

func errOrOK(err error) string {
	if err != nil {
		return err.Error()
	}
	return "OK"
}
