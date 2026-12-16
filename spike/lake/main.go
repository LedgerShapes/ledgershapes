// Command lake writes the ledgers of one spike entry to an S3-compatible bucket in the data
// lake layout the Go SDK BufferedStorageBackend reads (Galexie layout).
//
// The layout is never built by hand: object keys come from datastore.DataStoreSchema, the
// manifest (.config.json) from datastore.PublishConfig, and each file is a zstd-compressed
// LedgerCloseMetaBatch written by compressxdr, the same calls Galexie makes.
//
//	AWS_ACCESS_KEY_ID=... AWS_SECRET_ACCESS_KEY=... \
//	go run ./spike/lake -endpoint http://localhost:9000 -bucket-path ledgershapes/run1 spike/out/<entry-id>
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/stellar/go-stellar-sdk/support/compressxdr"
	"github.com/stellar/go-stellar-sdk/support/datastore"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// One ledger per file. The partition size matches the public data lakes, so an entry's few
// ledgers always land in one partition directory.
const (
	ledgersPerFile    = 1
	filesPerPartition = 64000
	// Region is required by the SDK S3 client. MinIO ignores it.
	region = "us-east-1"
)

// entry holds the fields of a draft entry.json (manifest-spec §2) this command reads.
type entry struct {
	ID     string `json:"id"`
	Source struct {
		NetworkPassphrase string `json:"network_passphrase"`
		CoreVersion       string `json:"core_version"`
	} `json:"source"`
	Ledgers struct {
		Files []struct {
			Seq    uint32 `json:"seq"`
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
	} `json:"ledgers"`
}

func main() {
	endpoint := flag.String("endpoint", "http://localhost:9000", "S3 endpoint URL (local MinIO)")
	bucketPath := flag.String("bucket-path", "", "bucket and prefix to write to, e.g. ledgershapes/<run-id>/<entry-id>")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: lake -bucket-path <bucket/prefix> [-endpoint <url>] <entry-dir>")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *bucketPath == "" || flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	err := run(ctx, *endpoint, *bucketPath, flag.Arg(0))
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "lake:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, endpoint, bucketPath, entryDir string) error {
	e, err := readEntry(entryDir)
	if err != nil {
		return err
	}
	cfg := datastore.DataStoreConfig{
		Type:              "S3",
		Params:            map[string]string{"destination_bucket_path": bucketPath, "endpoint_url": endpoint, "region": region},
		Schema:            datastore.DataStoreSchema{LedgersPerFile: ledgersPerFile, FilesPerPartition: filesPerPartition},
		NetworkPassphrase: e.Source.NetworkPassphrase,
		Compression:       compressxdr.DefaultCompressor.Name(),
	}
	store, err := datastore.NewDataStore(ctx, cfg)
	if err != nil {
		return fmt.Errorf("open datastore: %w", err)
	}
	defer store.Close() //nolint:errcheck // nothing to flush: every PutFile has returned

	if _, _, err := datastore.PublishConfig(ctx, store, cfg); err != nil {
		return fmt.Errorf("publish manifest: %w", err)
	}
	fmt.Printf("%s  bucket %s  passphrase %q\n", e.ID, bucketPath, e.Source.NetworkPassphrase)

	for _, f := range e.Ledgers.Files {
		lcm, err := readLedger(filepath.Join(entryDir, f.Path), f.Seq, f.SHA256)
		if err != nil {
			return err
		}
		key, err := putLedger(ctx, store, cfg, lcm, e.Source.CoreVersion)
		if err != nil {
			return err
		}
		fmt.Printf("  %d  ->  %s\n", f.Seq, key)
	}
	return nil
}

func readEntry(dir string) (*entry, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "entry.json"))
	if err != nil {
		return nil, err
	}
	var e entry
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, fmt.Errorf("parse %s/entry.json: %w", dir, err)
	}
	if e.Source.NetworkPassphrase == "" || len(e.Ledgers.Files) == 0 {
		return nil, fmt.Errorf("%s/entry.json: no network passphrase or no ledger files", dir)
	}
	return &e, nil
}

// readLedger reads one raw LedgerCloseMeta file and checks it against entry.json before it
// goes anywhere near the lake.
func readLedger(path string, seq uint32, wantSHA string) (xdr.LedgerCloseMeta, error) {
	var lcm xdr.LedgerCloseMeta
	raw, err := os.ReadFile(path)
	if err != nil {
		return lcm, err
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != wantSHA {
		return lcm, fmt.Errorf("%s: sha256 %s, entry.json says %s", path, got, wantSHA)
	}
	if err := xdr.SafeUnmarshal(raw, &lcm); err != nil {
		return lcm, fmt.Errorf("%s: decode: %w", path, err)
	}
	if lcm.LedgerSequence() != seq {
		return lcm, fmt.Errorf("%s: holds ledger %d, entry.json says %d", path, lcm.LedgerSequence(), seq)
	}
	return lcm, nil
}

// putLedger wraps one ledger in a LedgerCloseMetaBatch and writes it under the schema's key,
// with the object metadata Galexie attaches. An existing object is an error: a run prefix
// is written once.
func putLedger(ctx context.Context, store datastore.DataStore, cfg datastore.DataStoreConfig, lcm xdr.LedgerCloseMeta, coreVersion string) (string, error) {
	seq := lcm.LedgerSequence()
	batch := xdr.LedgerCloseMetaBatch{
		StartSequence:    xdr.Uint32(seq),
		EndSequence:      xdr.Uint32(seq),
		LedgerCloseMetas: []xdr.LedgerCloseMeta{lcm},
	}
	closeTime := lcm.LedgerCloseTime()
	meta := datastore.MetaData{
		StartLedger:          seq,
		EndLedger:            seq,
		StartLedgerCloseTime: closeTime,
		EndLedgerCloseTime:   closeTime,
		ProtocolVersion:      lcm.ProtocolVersion(),
		CoreVersion:          coreVersion,
		NetworkPassPhrase:    cfg.NetworkPassphrase,
		CompressionType:      cfg.Compression,
		Version:              datastore.Version,
	}
	key := cfg.Schema.GetObjectKeyFromSequenceNumber(seq)
	written, err := store.PutFileIfNotExists(ctx, key, compressxdr.NewXDREncoder(compressxdr.DefaultCompressor, &batch), meta.ToMap())
	if err != nil {
		return "", fmt.Errorf("put %s: %w", key, err)
	}
	if !written {
		return "", errors.New(key + " already exists: use a new bucket path per run")
	}
	return key, nil
}
