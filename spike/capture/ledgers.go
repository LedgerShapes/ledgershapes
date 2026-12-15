package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/stellar/go-stellar-sdk/clients/rpcclient"
	"github.com/stellar/go-stellar-sdk/ingest"
	rpcproto "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/support/compressxdr"
	"github.com/stellar/go-stellar-sdk/support/datastore"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// fetchFromRPC returns ledgers [first, last] from Stellar RPC getLedgers, as the
// raw XDR bytes the server sent. Each ledger is checked with checkLedger.
func fetchFromRPC(ctx context.Context, rpc *rpcclient.Client, first, last uint32) ([]capturedLedger, error) {
	want := int(last - first + 1)
	out := make([]capturedLedger, 0, want)
	req := rpcproto.GetLedgersRequest{StartLedger: first, Pagination: &rpcproto.LedgerPaginationOptions{Limit: uint(want)}}
	for len(out) < want {
		resp, err := rpc.GetLedgers(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("getLedgers from %d: %w", first, err)
		}
		if len(resp.Ledgers) == 0 {
			return nil, fmt.Errorf("getLedgers: no ledgers after %d (latest %d)", first+uint32(len(out))-1, resp.LatestLedger)
		}
		for _, l := range resp.Ledgers {
			if len(out) == want {
				break
			}
			raw, err := base64.StdEncoding.DecodeString(l.LedgerMetadata)
			if err != nil {
				return nil, fmt.Errorf("ledger %d: base64: %w", l.Sequence, err)
			}
			c, err := checkLedger(raw, first+uint32(len(out)))
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		req = rpcproto.GetLedgersRequest{Pagination: &rpcproto.LedgerPaginationOptions{Cursor: resp.Cursor, Limit: uint(want - len(out))}}
	}
	return out, nil
}

// fetchFromLake reads one ledger from a public data lake in Galexie layout over
// plain HTTPS, with object keys computed by the Go SDK datastore schema. The
// lake must hold one ledger per file (ledgersPerBatch 1).
func fetchFromLake(ctx context.Context, client *http.Client, lakeURL string, schema datastore.DataStoreSchema, seq uint32) (capturedLedger, error) {
	if schema.LedgersPerFile != 1 {
		return capturedLedger{}, fmt.Errorf("lake has %d ledgers per file, want 1", schema.LedgersPerFile)
	}
	objectURL := lakeURL + "/" + schema.GetObjectKeyFromSequenceNumber(seq)
	compressed, err := httpGet(ctx, client, objectURL)
	if err != nil {
		return capturedLedger{}, err
	}
	zr, err := compressxdr.DefaultCompressor.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return capturedLedger{}, fmt.Errorf("%s: %w", objectURL, err)
	}
	defer closeQuietly(zr)
	batch, err := io.ReadAll(zr)
	if err != nil {
		return capturedLedger{}, fmt.Errorf("%s: decompressing: %w", objectURL, err)
	}
	raw, err := singleLedgerOfBatch(batch, seq)
	if err != nil {
		return capturedLedger{}, fmt.Errorf("%s: %w", objectURL, err)
	}
	return checkLedger(raw, seq)
}

// singleLedgerOfBatch returns the LedgerCloseMeta bytes of a LedgerCloseMetaBatch
// that holds exactly one ledger. It slices the batch instead of re-encoding, so
// the result is the bytes Galexie wrote: startSequence, endSequence and the array
// length are three 4-byte big-endian words, followed by the one LedgerCloseMeta.
func singleLedgerOfBatch(batch []byte, seq uint32) ([]byte, error) {
	const header = 12
	if len(batch) < header {
		return nil, errors.New("batch shorter than its header")
	}
	start, end, n := binary.BigEndian.Uint32(batch[0:4]), binary.BigEndian.Uint32(batch[4:8]), binary.BigEndian.Uint32(batch[8:12])
	if start != seq || end != seq || n != 1 {
		return nil, fmt.Errorf("batch holds ledgers %d-%d (%d metas), want only %d", start, end, n, seq)
	}
	return batch[header:], nil
}

// checkLedger decodes raw as one LedgerCloseMeta with no trailing bytes, checks
// its sequence, and checks that the Go SDK re-encodes it to the same bytes.
func checkLedger(raw []byte, wantSeq uint32) (capturedLedger, error) {
	var lcm xdr.LedgerCloseMeta
	if err := xdr.SafeUnmarshal(raw, &lcm); err != nil {
		return capturedLedger{}, fmt.Errorf("ledger %d: decode LedgerCloseMeta: %w", wantSeq, err)
	}
	if got := lcm.LedgerSequence(); got != wantSeq {
		return capturedLedger{}, fmt.Errorf("ledger %d: header says sequence %d", wantSeq, got)
	}
	again, err := lcm.MarshalBinary()
	if err != nil {
		return capturedLedger{}, fmt.Errorf("ledger %d: re-encode: %w", wantSeq, err)
	}
	if i := firstDiff(raw, again); i >= 0 {
		return capturedLedger{}, fmt.Errorf("ledger %d: ROUNDTRIP-GO first diff at byte %d (%d vs %d bytes)", wantSeq, i, len(raw), len(again))
	}
	return capturedLedger{Seq: wantSeq, Protocol: lcm.ProtocolVersion(), Raw: raw}, nil
}

// findTx returns the transaction with the given hex hash from one ledger.
func findTx(l capturedLedger, passphrase, hash string) (ingest.LedgerTransaction, error) {
	var lcm xdr.LedgerCloseMeta
	if err := xdr.SafeUnmarshal(l.Raw, &lcm); err != nil {
		return ingest.LedgerTransaction{}, err
	}
	reader, err := ingest.NewLedgerTransactionReaderFromLedgerCloseMeta(passphrase, lcm)
	if err != nil {
		return ingest.LedgerTransaction{}, fmt.Errorf("ledger %d: %w", l.Seq, err)
	}
	defer closeQuietly(reader)
	for {
		tx, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return ingest.LedgerTransaction{}, fmt.Errorf("tx %s not in ledger %d", hash, l.Seq)
		}
		if err != nil {
			return ingest.LedgerTransaction{}, fmt.Errorf("ledger %d: reading transactions: %w", l.Seq, err)
		}
		if tx.Hash.HexString() == hash {
			return tx, nil
		}
	}
}

// firstDiff returns the index of the first byte where a and b differ, or -1.
func firstDiff(a, b []byte) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	if len(a) != len(b) {
		return min(len(a), len(b))
	}
	return -1
}

func httpGet(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer closeQuietly(resp.Body)
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d: %.200s", url, resp.StatusCode, body)
	}
	return body, nil
}

// closeQuietly closes c and drops the error. Use it only on read paths, where
// the data has been read already and a close error changes nothing.
func closeQuietly(c io.Closer) { _ = c.Close() }
