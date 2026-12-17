package xdrio

import (
	// The XDR decoder comes from the Go SDK. This import pins the SDK version in
	// go.mod, so every package decodes with the same version as the pipelines
	// under test. Remove it once this package uses the xdr package directly.
	_ "github.com/stellar/go-stellar-sdk/xdr"
)
