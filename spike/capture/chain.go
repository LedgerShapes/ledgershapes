package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/stellar/go-stellar-sdk/clients/rpcclient"
	"github.com/stellar/go-stellar-sdk/keypair"
	rpcproto "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// txTimeout bounds how long one transaction may take from submit to a final status.
const txTimeout = 60 * time.Second

// chain talks to the local network: funding, submitting and simulating.
type chain struct {
	rpc        *rpcclient.Client
	http       *http.Client
	friendbot  string
	passphrase string
}

// included is a transaction that reached a ledger successfully.
type included struct {
	Hash   string
	Ledger uint32
}

func newChain(ctx context.Context, rpcURL, friendbotURL string) (*chain, error) {
	httpClient := &http.Client{Timeout: 30 * time.Second}
	rpc := rpcclient.NewClient(rpcURL, httpClient)
	network, err := rpc.GetNetwork(ctx)
	if err != nil {
		return nil, fmt.Errorf("getNetwork at %s (is spike/quickstart.sh running?): %w", rpcURL, err)
	}
	return &chain{rpc: rpc, http: httpClient, friendbot: friendbotURL, passphrase: network.Passphrase}, nil
}

// fund creates addr with friendbot and returns the ledger that created it.
func (c *chain) fund(ctx context.Context, addr string) (included, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.friendbot+"?addr="+url.QueryEscape(addr), http.NoBody)
	if err != nil {
		return included{}, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return included{}, fmt.Errorf("friendbot: %w", err)
	}
	defer closeQuietly(resp.Body)

	var body struct {
		Hash   string `json:"hash"`
		Detail string `json:"detail"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return included{}, fmt.Errorf("friendbot: HTTP %d: decoding body: %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || body.Hash == "" {
		return included{}, fmt.Errorf("friendbot: HTTP %d: %s", resp.StatusCode, body.Detail)
	}
	return c.wait(ctx, body.Hash)
}

// submit builds a transaction with source as its source account, signs it and
// sends it. A transaction with a Soroban operation is simulated first so that it
// carries its footprint and resource fee.
func (c *chain) submit(ctx context.Context, source *keypair.Full, ops ...txnbuild.Operation) (included, error) {
	tx, err := c.build(ctx, source.Address(), ops)
	if err != nil {
		return included{}, err
	}
	if isSoroban(ops) {
		if tx, err = c.assemble(ctx, source.Address(), ops, tx); err != nil {
			return included{}, err
		}
	}
	if tx, err = tx.Sign(c.passphrase, source); err != nil {
		return included{}, fmt.Errorf("signing: %w", err)
	}
	envelope, err := tx.Base64()
	if err != nil {
		return included{}, fmt.Errorf("encoding envelope: %w", err)
	}

	sent, err := c.rpc.SendTransaction(ctx, rpcproto.SendTransactionRequest{Transaction: envelope})
	if err != nil {
		return included{}, fmt.Errorf("sendTransaction: %w", err)
	}
	if sent.Status != "PENDING" && sent.Status != "DUPLICATE" {
		// Exact rejection text, as the spike rules ask: the result XDR says why.
		return included{}, fmt.Errorf("sendTransaction status %s, errorResultXdr %s", sent.Status, sent.ErrorResultXDR)
	}
	return c.wait(ctx, sent.Hash)
}

// wait polls until the transaction is final and fails unless it succeeded.
func (c *chain) wait(ctx context.Context, hash string) (included, error) {
	ctx, cancel := context.WithTimeout(ctx, txTimeout)
	defer cancel()
	res, err := c.rpc.PollTransaction(ctx, hash)
	if err != nil {
		return included{}, fmt.Errorf("waiting for tx %s: %w", hash, err)
	}
	if res.Status != rpcproto.TransactionStatusSuccess {
		return included{}, fmt.Errorf("tx %s %s in ledger %d, resultXdr %s", hash, res.Status, res.Ledger, res.ResultXDR)
	}
	return included{Hash: hash, Ledger: res.Ledger}, nil
}

// build loads the current sequence of source and builds an unsigned transaction.
func (c *chain) build(ctx context.Context, source string, ops []txnbuild.Operation) (*txnbuild.Transaction, error) {
	account, err := c.rpc.LoadAccount(ctx, source)
	if err != nil {
		return nil, fmt.Errorf("loading account %s: %w", source, err)
	}
	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount:        account,
		IncrementSequenceNum: true,
		Operations:           ops,
		BaseFee:              txnbuild.MinBaseFee,
		Preconditions:        txnbuild.Preconditions{TimeBounds: txnbuild.NewTimeout(300)},
	})
	if err != nil {
		return nil, fmt.Errorf("building transaction: %w", err)
	}
	return tx, nil
}

// assemble simulates tx and rebuilds it with the Soroban data (footprint,
// resources, resource fee) and authorization the simulation returned.
func (c *chain) assemble(ctx context.Context, source string, ops []txnbuild.Operation, tx *txnbuild.Transaction) (*txnbuild.Transaction, error) {
	envelope, err := tx.Base64()
	if err != nil {
		return nil, fmt.Errorf("encoding envelope for simulation: %w", err)
	}
	sim, err := c.rpc.SimulateTransaction(ctx, rpcproto.SimulateTransactionRequest{Transaction: envelope})
	if err != nil {
		return nil, fmt.Errorf("simulateTransaction: %w", err)
	}
	if sim.Error != "" {
		return nil, fmt.Errorf("simulateTransaction: %s", sim.Error)
	}
	var data xdr.SorobanTransactionData
	if err := xdr.SafeUnmarshalBase64(sim.TransactionDataXDR, &data); err != nil {
		return nil, fmt.Errorf("decoding simulated transaction data: %w", err)
	}
	ext := xdr.TransactionExt{V: 1, SorobanData: &data}

	// A Soroban transaction has exactly one operation.
	switch op := ops[0].(type) {
	case *txnbuild.InvokeHostFunction:
		op.Ext = ext
		if len(sim.Results) == 1 && sim.Results[0].AuthXDR != nil {
			op.Auth, err = decodeAuth(*sim.Results[0].AuthXDR)
			if err != nil {
				return nil, err
			}
		}
	case *txnbuild.ExtendFootprintTtl:
		op.Ext = ext
	case *txnbuild.RestoreFootprint:
		op.Ext = ext
	default:
		return nil, fmt.Errorf("assemble: unsupported operation %T", op)
	}
	return c.build(ctx, source, ops)
}

func decodeAuth(encoded []string) ([]xdr.SorobanAuthorizationEntry, error) {
	auth := make([]xdr.SorobanAuthorizationEntry, len(encoded))
	for i, e := range encoded {
		if err := xdr.SafeUnmarshalBase64(e, &auth[i]); err != nil {
			return nil, fmt.Errorf("decoding auth entry %d: %w", i, err)
		}
	}
	return auth, nil
}

// ledgerEntryExists reports whether the network holds an entry for key.
func (c *chain) ledgerEntryExists(ctx context.Context, key xdr.LedgerKey) (bool, error) {
	encoded, err := xdr.MarshalBase64(key)
	if err != nil {
		return false, err
	}
	resp, err := c.rpc.GetLedgerEntries(ctx, rpcproto.GetLedgerEntriesRequest{Keys: []string{encoded}})
	if err != nil {
		return false, fmt.Errorf("getLedgerEntries: %w", err)
	}
	return len(resp.Entries) > 0, nil
}

func isSoroban(ops []txnbuild.Operation) bool {
	for _, op := range ops {
		switch op.(type) {
		case *txnbuild.InvokeHostFunction, *txnbuild.ExtendFootprintTtl, *txnbuild.RestoreFootprint:
			return true
		}
	}
	return false
}
