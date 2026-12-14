package main

import "io"

const replaySummary = "replay corpus entries into an indexer through an adapter"

var replayCmd = command{
	name:    "replay",
	summary: replaySummary,
	run: func(args []string, _, stderr io.Writer) error {
		fs := newFlagSet("replay", replaySummary, "", stderr)
		if err := parseFlags(fs, args); err != nil {
			return err
		}
		return errNotImplemented
	},
}
