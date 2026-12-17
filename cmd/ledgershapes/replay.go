package main

import "io"

var replayCmd = command{
	name:    "replay",
	summary: "replay corpus entries into an indexer through an adapter",
	run: func(args []string, _, stderr io.Writer) error {
		fs := newFlagSet("replay", "replay corpus entries into an indexer through an adapter", stderr)
		if err := parseFlags(fs, args); err != nil {
			return err
		}
		return errNotImplemented
	},
}
