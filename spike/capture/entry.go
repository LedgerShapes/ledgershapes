package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// The types below follow manifest-spec §2 (entry.json v0). They are a draft for
// the spike only. Sprint 1 replaces them with internal/manifest.

const entrySchema = "ledgershapes/entry/v0"

// entryMeta is the hand-written part of an entry: what the pattern is and why
// a reader gets it wrong.
type entryMeta struct {
	ID         string
	Title      string
	Family     string
	CAPs       []string
	SEPs       []string
	Introduced int
	Why        string
	Sightings  []string
	Guide      string
}

type entry struct {
	Schema    string    `json:"schema"`
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Family    string    `json:"family"`
	Kind      string    `json:"kind"`
	CAPs      []string  `json:"caps"`
	SEPs      []string  `json:"seps,omitempty"`
	Protocol  protocol  `json:"protocol"`
	Source    source    `json:"source"`
	Ledgers   ledgerSet `json:"ledgers"`
	Expect    expect    `json:"expect"`
	Why       string    `json:"why"`
	Sightings []string  `json:"sightings,omitempty"`
	Guide     string    `json:"guide,omitempty"`
}

type protocol struct {
	Introduced int    `json:"introduced"`
	Captured   uint32 `json:"captured"`
}

type source struct {
	Type              string `json:"type"`
	Synthetic         bool   `json:"synthetic"`
	NetworkPassphrase string `json:"network_passphrase"`
	Generator         string `json:"generator,omitempty"`
	CoreVersion       string `json:"core_version,omitempty"`
	CapturedAt        string `json:"captured_at"`
}

type ledgerSet struct {
	First uint32       `json:"first"`
	Last  uint32       `json:"last"`
	Focus uint32       `json:"focus"`
	Files []ledgerFile `json:"files"`
}

type ledgerFile struct {
	Seq    uint32 `json:"seq"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type expect struct {
	Facts []fact `json:"facts"`
}

// fact is one expected fact (manifest-spec §4.1). Only the fields of its kind
// are set. 64-bit integers are decimal strings (D-13).
type fact struct {
	Kind       string `json:"kind"`
	Ledger     uint32 `json:"ledger"`
	TxHash     string `json:"tx_hash,omitempty"`
	Successful *bool  `json:"successful,omitempty"`
	Source     string `json:"source,omitempty"`
	Account    string `json:"account,omitempty"`
	Key        string `json:"key,omitempty"`
	Weight     *int   `json:"weight,omitempty"`
	Change     string `json:"change,omitempty"`
	Address    string `json:"address,omitempty"`
	Role       string `json:"role,omitempty"`
	OpIndex    *int   `json:"op_index,omitempty"`
	Base       string `json:"base,omitempty"`
	ID         string `json:"id,omitempty"`
}

func ptr[T any](v T) *T { return &v }

// capturedLedger is one raw LedgerCloseMeta as the network emitted it.
type capturedLedger struct {
	Seq      uint32
	Protocol uint32
	Raw      []byte
}

// ensureNew fails when the entry directory exists, so a capture never
// overwrites an entry, like `ledgershapes gen` without --force.
func ensureNew(outDir, id string) error {
	dir := filepath.Join(outDir, id)
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s exists: remove it to capture again", dir)
	}
	return nil
}

// writeEntry writes the ledger files and entry.json under outDir/<id>/.
func writeEntry(outDir string, e entry, ledgers []capturedLedger) (string, error) {
	if err := ensureNew(outDir, e.ID); err != nil {
		return "", err
	}
	dir := filepath.Join(outDir, e.ID)
	if err := os.MkdirAll(filepath.Join(dir, "ledgers"), 0o755); err != nil {
		return "", err
	}

	e.Schema, e.Status, e.Kind = entrySchema, "active", "ledger"
	e.Source.CapturedAt = time.Now().UTC().Format(time.DateOnly)
	e.Ledgers.Files = make([]ledgerFile, 0, len(ledgers))
	for _, l := range ledgers {
		rel := fmt.Sprintf("ledgers/%08d.xdr", l.Seq)
		if err := os.WriteFile(filepath.Join(dir, rel), l.Raw, 0o644); err != nil {
			return "", err
		}
		sum := sha256.Sum256(l.Raw)
		e.Ledgers.Files = append(e.Ledgers.Files, ledgerFile{Seq: l.Seq, Path: rel, SHA256: hex.EncodeToString(sum[:])})
	}

	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return "", err
	}
	return dir, os.WriteFile(filepath.Join(dir, "entry.json"), append(data, '\n'), 0o644)
}

func newEntry(m entryMeta, src source, ledgers []capturedLedger, focus uint32, facts []fact) entry {
	return entry{
		ID: m.ID, Title: m.Title, Family: m.Family, CAPs: m.CAPs, SEPs: m.SEPs,
		Protocol:  protocol{Introduced: m.Introduced, Captured: ledgers[len(ledgers)-1].Protocol},
		Source:    src,
		Ledgers:   ledgerSet{First: ledgers[0].Seq, Last: ledgers[len(ledgers)-1].Seq, Focus: focus},
		Expect:    expect{Facts: facts},
		Why:       m.Why,
		Sightings: m.Sightings,
		Guide:     m.Guide,
	}
}
