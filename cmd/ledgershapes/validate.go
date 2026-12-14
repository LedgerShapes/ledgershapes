package main

import "io"

var validateCmd = command{
	name:    "validate",
	summary: "check corpus entries: schema, hashes, decoding and round trip",
	run: func(args []string, _, stderr io.Writer) error {
		fs := newFlagSet("validate", "check corpus entries: schema, hashes, decoding and round trip", stderr)
		if err := parseFlags(fs, args); err != nil {
			return err
		}
		return errNotImplemented
	},
}
