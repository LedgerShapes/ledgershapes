package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/stellar/go-stellar-sdk/ingest"
	"github.com/stellar/go-stellar-sdk/keypair"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Fixed inputs. Keys are random per run and never written anywhere. Payloads
// and IDs are constants so every run produces the same shape (corpus.md §5).
var (
	// signedPayload32 is the 32-byte payload of the P… signer.
	signedPayload32 = []byte("ledgershapes-signed-payload-p32!")
)

const (
	// muxedID is the 64-bit ID of every M… address the spike builds.
	muxedID uint64 = 4242
	// extendTo is the TTL, in ledgers from now, that ExtendFootprintTtl asks for.
	// It must exceed min_persistent_ttl (120960 on the local network), the TTL a
	// new persistent entry starts with, or the operation changes nothing.
	extendTo uint32 = 500_000
	// sacAssetCode is the classic asset whose Stellar Asset Contract the muxed-ttl
	// shape deploys, so the shape has a fresh persistent entry to extend.
	sacAssetCode = "LSHP"
)

// shape is one rare pattern the spike can produce on the local network.
type shape struct {
	command string
	meta    entryMeta
	run     func(ctx context.Context, c *chain) (produced, error)
}

// produced is what a shape did. Facts are built from the shape's own inputs,
// never by decoding the captured ledger (D-12). verify then checks the captured
// focus ledger really holds the pattern.
type produced struct {
	first, focus uint32
	txHash       string
	facts        []fact
	verify       func(tx ingest.LedgerTransaction) error
}

var localShapes = []shape{
	{
		command: "signed-payload",
		meta: entryMeta{
			ID:         "addr-signed-payload-signer-add-p32",
			Title:      "SetOptions adds a signed-payload signer with a 32-byte payload",
			Family:     "address",
			CAPs:       []string{"CAP-0040"},
			SEPs:       []string{"SEP-0023"},
			Introduced: 19,
			Why:        "A signed-payload signer key is 40 to 100 bytes. Code that assumes every signer key is 32 bytes fails or truncates.",
			Sightings:  []string{"https://github.com/stellar/wallet-backend/pull/729"},
			Guide:      "guide/addresses.md#signed-payload-signers",
		},
		run: runSignedPayload,
	},
	{
		command: "muxed-ttl",
		meta: entryMeta{
			ID:         "addr-muxed-source-extend-ttl",
			Title:      "ExtendFootprintTtl whose operation source is the muxed form of the transaction source",
			Family:     "address",
			CAPs:       []string{"CAP-0027"},
			SEPs:       []string{"SEP-0023"},
			Introduced: 20,
			Why:        "The transaction source G and the operation source M are one account. A reader that stores both forms writes the same participant twice.",
			Sightings:  []string{"https://github.com/stellar/wallet-backend/pull/753"},
			Guide:      "guide/addresses.md#muxed-accounts",
		},
		run: runMuxedTTL,
	},
	{
		command: "muxed-payment",
		meta: entryMeta{
			ID:         "addr-muxed-op-source-payment",
			Title:      "Classic payment whose operation source is the muxed form of the transaction source",
			Family:     "address",
			CAPs:       []string{"CAP-0027"},
			SEPs:       []string{"SEP-0023"},
			Introduced: 13,
			Why:        "An M address is 40 bytes, not 32. A reader that stores it in a 32-byte field truncates it or stores the same account twice.",
			Sightings:  []string{"https://github.com/stellar/wallet-backend/issues/716"},
			Guide:      "guide/addresses.md#muxed-accounts",
		},
		run: runMuxedPayment,
	},
}

func findShape(command string) (shape, bool) {
	for _, s := range localShapes {
		if s.command == command {
			return s, true
		}
	}
	return shape{}, false
}

// runSignedPayload: account A adds a P… signer (ed25519 key K + 32-byte payload).
func runSignedPayload(ctx context.Context, c *chain) (produced, error) {
	account := keypair.MustRandom()
	created, err := c.fund(ctx, account.Address())
	if err != nil {
		return produced{}, err
	}
	signer, err := strkey.NewSignedPayload(keypair.MustRandom().Address(), signedPayload32)
	if err != nil {
		return produced{}, err
	}
	pKey, err := signer.Encode()
	if err != nil {
		return produced{}, err
	}

	res, err := c.submit(ctx, account, &txnbuild.SetOptions{Signer: &txnbuild.Signer{Address: pKey, Weight: 1}})
	if err != nil {
		return produced{}, fmt.Errorf("SetOptions adding %s: %w", pKey, err)
	}

	a := account.Address()
	return produced{
		first: created.Ledger, focus: res.Ledger, txHash: res.Hash,
		facts: []fact{
			txFact(res, a),
			{Kind: "participant", Ledger: res.Ledger, TxHash: res.Hash, Address: a},
			signerFact(res.Ledger, res.Hash, a, pKey, 1),
		},
		verify: func(tx ingest.LedgerTransaction) error {
			if err := wantOp(tx, xdr.OperationTypeSetOptions, nil); err != nil {
				return err
			}
			return wantSignerAdded(tx, a, pKey, 1)
		},
	}, nil
}

// runMuxedTTL: account A deploys the SAC of its own asset, then extends the TTL
// of that contract instance with operation source M_A(muxedID) and transaction
// source G_A: one account in two forms in one transaction (PR 753).
func runMuxedTTL(ctx context.Context, c *chain) (produced, error) {
	account := keypair.MustRandom()
	created, err := c.fund(ctx, account.Address())
	if err != nil {
		return produced{}, err
	}
	instance, err := c.deployAssetContract(ctx, account, sacAssetCode)
	if err != nil {
		return produced{}, err
	}
	m, err := muxedAddress(account.Address(), muxedID)
	if err != nil {
		return produced{}, err
	}

	op := &txnbuild.ExtendFootprintTtl{
		ExtendTo:      extendTo,
		SourceAccount: m,
		// Simulation reads the footprint from the transaction it is given.
		Ext: xdr.TransactionExt{V: 1, SorobanData: &xdr.SorobanTransactionData{
			Resources: xdr.SorobanResources{Footprint: xdr.LedgerFootprint{ReadOnly: []xdr.LedgerKey{instance}}},
		}},
	}
	res, err := c.submit(ctx, account, op)
	if err != nil {
		return produced{}, fmt.Errorf("ExtendFootprintTtl with source %s: %w", m, err)
	}

	a := account.Address()
	return produced{
		first: created.Ledger, focus: res.Ledger, txHash: res.Hash,
		facts: []fact{
			txFact(res, a),
			{Kind: "participant", Ledger: res.Ledger, TxHash: res.Hash, Address: a},
			muxedFact(res, "op_source", 0, m, a),
		},
		verify: func(tx ingest.LedgerTransaction) error {
			if err := wantOp(tx, xdr.OperationTypeExtendFootprintTtl, &m); err != nil {
				return err
			}
			return wantChange(tx, xdr.LedgerEntryTypeTtl)
		},
	}, nil
}

// runMuxedPayment is the fallback for runMuxedTTL: a classic payment from A to B
// with operation source M_A(muxedID) and transaction source G_A.
func runMuxedPayment(ctx context.Context, c *chain) (produced, error) {
	from, to := keypair.MustRandom(), keypair.MustRandom()
	createdFrom, err := c.fund(ctx, from.Address())
	if err != nil {
		return produced{}, err
	}
	createdTo, err := c.fund(ctx, to.Address())
	if err != nil {
		return produced{}, err
	}
	m, err := muxedAddress(from.Address(), muxedID)
	if err != nil {
		return produced{}, err
	}

	res, err := c.submit(ctx, from, &txnbuild.Payment{
		Destination: to.Address(), Amount: "10", Asset: txnbuild.NativeAsset{}, SourceAccount: m,
	})
	if err != nil {
		return produced{}, fmt.Errorf("payment with source %s: %w", m, err)
	}

	a, b := from.Address(), to.Address()
	return produced{
		first: min(createdFrom.Ledger, createdTo.Ledger), focus: res.Ledger, txHash: res.Hash,
		facts: []fact{
			txFact(res, a),
			{Kind: "participant", Ledger: res.Ledger, TxHash: res.Hash, Address: a},
			{Kind: "participant", Ledger: res.Ledger, TxHash: res.Hash, Address: b},
			muxedFact(res, "op_source", 0, m, a),
		},
		verify: func(tx ingest.LedgerTransaction) error {
			return wantOp(tx, xdr.OperationTypePayment, &m)
		},
	}, nil
}

// deployAssetContract deploys the Stellar Asset Contract of code:issuer, with
// issuer as the source, and returns the ledger key of its contract instance.
func (c *chain) deployAssetContract(ctx context.Context, issuer *keypair.Full, code string) (xdr.LedgerKey, error) {
	asset, err := xdr.NewCreditAsset(code, issuer.Address())
	if err != nil {
		return xdr.LedgerKey{}, err
	}
	id, err := asset.ContractID(c.passphrase)
	if err != nil {
		return xdr.LedgerKey{}, err
	}
	contractID := xdr.ContractId(id)
	instance := xdr.LedgerKey{
		Type: xdr.LedgerEntryTypeContractData,
		ContractData: &xdr.LedgerKeyContractData{
			Contract:   xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &contractID},
			Key:        xdr.ScVal{Type: xdr.ScValTypeScvLedgerKeyContractInstance},
			Durability: xdr.ContractDataDurabilityPersistent,
		},
	}

	_, err = c.submit(ctx, issuer, &txnbuild.InvokeHostFunction{
		HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeCreateContract,
			CreateContract: &xdr.CreateContractArgs{
				ContractIdPreimage: xdr.ContractIdPreimage{Type: xdr.ContractIdPreimageTypeContractIdPreimageFromAsset, FromAsset: &asset},
				Executable:         xdr.ContractExecutable{Type: xdr.ContractExecutableTypeContractExecutableStellarAsset},
			},
		},
	})
	if err != nil {
		return xdr.LedgerKey{}, fmt.Errorf("deploying SAC for %s:%s: %w", code, issuer.Address(), err)
	}
	exists, err := c.ledgerEntryExists(ctx, instance)
	if err != nil {
		return xdr.LedgerKey{}, err
	}
	if !exists {
		return xdr.LedgerKey{}, fmt.Errorf("SAC for %s deployed but its instance entry is not found", code)
	}
	return instance, nil
}

// ---- Facts, built from inputs -------------------------------------------------

func txFact(res included, source string) fact {
	return fact{Kind: "tx", Ledger: res.Ledger, TxHash: res.Hash, Successful: ptr(true), Source: source}
}

func signerFact(ledger uint32, txHash, account, key string, weight int) fact {
	return fact{Kind: "signer", Ledger: ledger, TxHash: txHash, Account: account, Key: key, Weight: ptr(weight), Change: "added"}
}

func muxedFact(res included, role string, opIndex int, address, base string) fact {
	return fact{
		Kind: "muxed", Ledger: res.Ledger, TxHash: res.Hash, Role: role, OpIndex: ptr(opIndex),
		Address: address, Base: base, ID: strconv.FormatUint(muxedID, 10),
	}
}

func muxedAddress(base string, id uint64) (string, error) {
	m, err := xdr.MuxedAccountFromAccountId(base, id)
	if err != nil {
		return "", err
	}
	return m.GetAddress()
}

// ---- Checks on the captured focus ledger --------------------------------------

// wantOp checks that tx succeeded with one operation of type t and, when
// source is set, that the operation's source is exactly that address.
func wantOp(tx ingest.LedgerTransaction, t xdr.OperationType, source *string) error {
	if !tx.Successful() {
		return fmt.Errorf("tx %s did not succeed", tx.Hash.HexString())
	}
	ops := tx.Envelope.Operations()
	if len(ops) != 1 || ops[0].Body.Type != t {
		return fmt.Errorf("tx %s: want one %s operation, envelope has %d", tx.Hash.HexString(), t, len(ops))
	}
	if source == nil {
		return nil
	}
	if ops[0].SourceAccount == nil {
		return fmt.Errorf("tx %s: operation has no source, want %s", tx.Hash.HexString(), *source)
	}
	got, err := ops[0].SourceAccount.GetAddress()
	if err != nil {
		return fmt.Errorf("tx %s: operation source: %w", tx.Hash.HexString(), err)
	}
	if got != *source {
		return fmt.Errorf("tx %s: operation source %s, want %s", tx.Hash.HexString(), got, *source)
	}
	return nil
}

// wantSignerAdded checks the meta, not the envelope: the account entry after the
// transaction holds the signer with the weight, and did not hold it before.
func wantSignerAdded(tx ingest.LedgerTransaction, account, key string, weight uint32) error {
	changes, err := tx.GetChanges()
	if err != nil {
		return err
	}
	for _, ch := range changes {
		if ch.Type != xdr.LedgerEntryTypeAccount || ch.Post == nil {
			continue
		}
		post := ch.Post.Data.MustAccount()
		if post.AccountId.Address() != account {
			continue
		}
		if ch.Pre != nil && hasSigner(ch.Pre.Data.MustAccount(), key) {
			return fmt.Errorf("meta: account %s already had signer %s before the tx", account, key)
		}
		for _, s := range post.Signers {
			if s.Key.Address() == key {
				if uint32(s.Weight) != weight {
					return fmt.Errorf("meta: signer %s has weight %d, want %d", key, s.Weight, weight)
				}
				return nil
			}
		}
	}
	return fmt.Errorf("meta: no account change for %s adds signer %s", account, key)
}

func hasSigner(a xdr.AccountEntry, key string) bool {
	for _, s := range a.Signers {
		if s.Key.Address() == key {
			return true
		}
	}
	return false
}

// wantChange checks the meta holds at least one change to an entry of type t.
func wantChange(tx ingest.LedgerTransaction, t xdr.LedgerEntryType) error {
	changes, err := tx.GetChanges()
	if err != nil {
		return err
	}
	seen := make([]string, 0, len(changes))
	for _, ch := range changes {
		if ch.Type == t {
			return nil
		}
		seen = append(seen, fmt.Sprintf("%s %s", ch.Type, ch.ChangeType))
	}
	return fmt.Errorf("meta: tx %s changes no %s entry (changes: %v)", tx.Hash.HexString(), t, seen)
}
