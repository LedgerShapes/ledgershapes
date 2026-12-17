// Command capture is throwaway Sprint 0 spike code (issue F2). It produces rare
// ledger shapes, captures their LedgerCloseMeta, checks them, and writes a draft
// corpus entry for each under spike/out/<entry-id>/.
//
//	go run ./spike/capture signed-payload   # P… signer, local network
//	go run ./spike/capture muxed-ttl        # M… op source on ExtendFootprintTtl, local network
//	go run ./spike/capture muxed-payment    # fallback: M… op source on a payment, local network
//	go run ./spike/capture testnet          # testnet ledger 4437357, read only
//
// Transactions go to the local Quickstart network only (spike/quickstart.sh).
// The testnet command loads no key and sends nothing.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

type config struct {
	rpcURL       string
	friendbotURL string
	outDir       string
	testnetLake  string
	testnetRPC   string
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("capture failed", "err", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	var cfg config
	fs := flag.NewFlagSet("capture", flag.ContinueOnError)
	fs.StringVar(&cfg.rpcURL, "rpc", "http://localhost:8000/rpc", "local Stellar RPC URL")
	fs.StringVar(&cfg.friendbotURL, "friendbot", "http://localhost:8000/friendbot", "local friendbot URL")
	fs.StringVar(&cfg.outDir, "out", "spike/out", "output directory for entries")
	fs.StringVar(&cfg.testnetRPC, "testnet-rpc", "https://soroban-testnet.stellar.org", "public testnet RPC (read only)")
	fs.StringVar(&cfg.testnetLake, "testnet-lake",
		"https://aws-public-blockchain.s3.us-east-2.amazonaws.com/v1.1/stellar/ledgers/testnet/2025-12-18",
		"public testnet data lake in Galexie layout (read only)")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: capture [flags] <%s>\n", commandNames())
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("exactly one command is required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	name := fs.Arg(0)
	if name == "testnet" {
		return captureTestnet(ctx, cfg)
	}
	s, ok := findShape(name)
	if !ok {
		fs.Usage()
		return fmt.Errorf("unknown command %q", name)
	}
	return captureLocal(ctx, cfg, s)
}

func commandNames() string {
	names := make([]string, 0, len(localShapes)+1)
	for _, s := range localShapes {
		names = append(names, s.command)
	}
	return strings.Join(append(names, "testnet"), "|")
}
