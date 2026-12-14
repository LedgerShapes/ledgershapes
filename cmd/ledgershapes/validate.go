package main

import (
	"fmt"
	"io"
	"os"

	"github.com/LedgerShapes/ledgershapes/internal/manifest"
)

const (
	validateSummary  = "check corpus entries: schema, hashes, decoding and round trip"
	defaultCorpusDir = "corpus"
)

var validateCmd = command{
	name:    "validate",
	summary: validateSummary,
	run: func(args []string, stdout, stderr io.Writer) error {
		fs := newFlagSet("validate", validateSummary, "[corpus-dir]", stderr)
		if err := parseFlags(fs, args); err != nil {
			return err
		}
		if fs.NArg() > 1 {
			fs.Usage()
			return errUsage
		}
		root := defaultCorpusDir
		if fs.NArg() == 1 {
			root = fs.Arg(0)
		}

		ids, err := manifest.EntryIDs(os.DirFS(root))
		if err != nil {
			return fmt.Errorf("%s: %w", root, err)
		}
		if len(ids) > 0 {
			return fmt.Errorf("%s: found %d entries, entry checks are %w", root, len(ids), errNotImplemented)
		}
		fmt.Fprintln(stdout, "0 entries")
		return nil
	},
}
