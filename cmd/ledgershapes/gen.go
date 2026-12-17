package main

import "io"

const genSummary = "generate a corpus entry on a local Stellar network"

var genCmd = command{
	name:    "gen",
	summary: genSummary,
	run: func(args []string, _, stderr io.Writer) error {
		fs := newFlagSet("gen", genSummary, "", stderr)
		if err := parseFlags(fs, args); err != nil {
			return err
		}
		return errNotImplemented
	},
}
