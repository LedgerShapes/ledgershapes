package main

import "io"

var genCmd = command{
	name:    "gen",
	summary: "generate a corpus entry on a local Stellar network",
	run: func(args []string, _, stderr io.Writer) error {
		fs := newFlagSet("gen", "generate a corpus entry on a local Stellar network", stderr)
		if err := parseFlags(fs, args); err != nil {
			return err
		}
		return errNotImplemented
	},
}
