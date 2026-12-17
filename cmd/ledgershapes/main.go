// Command ledgershapes is the LedgerShapes CLI: corpus validation, entry
// generation and replay of the corpus into an indexer.
//
// This package only parses flags and wires packages together. Anything that
// needs a test belongs in internal/.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = ""

// Exit codes shared by every subcommand.
const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

// errNotImplemented is returned by subcommands that exist only as a stub.
var errNotImplemented = errors.New("not implemented")

// command is one subcommand of the CLI.
type command struct {
	name    string
	summary string
	// run receives the arguments after the subcommand name.
	run func(args []string, stdout, stderr io.Writer) error
}

// commands lists the subcommands in the order they appear in the help text.
var commands = []command{
	validateCmd,
	genCmd,
	replayCmd,
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ledgershapes", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { usage(stderr) }
	showVersion := fs.Bool("version", false, "print the version and exit")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if *showVersion {
		fmt.Fprintf(stdout, "ledgershapes %s\n", resolveVersion())
		return exitOK
	}
	if fs.NArg() == 0 {
		usage(stderr)
		return exitUsage
	}

	name, rest := fs.Arg(0), fs.Args()[1:]
	for _, c := range commands {
		if c.name != name {
			continue
		}
		err := c.run(rest, stdout, stderr)
		switch {
		case err == nil:
			return exitOK
		case errors.Is(err, flag.ErrHelp):
			return exitOK
		case errors.Is(err, errUsage):
			return exitUsage
		default:
			fmt.Fprintf(stderr, "ledgershapes %s: %v\n", name, err)
			return exitFail
		}
	}
	fmt.Fprintf(stderr, "ledgershapes: unknown command %q\n\n", name)
	usage(stderr)
	return exitUsage
}

// errUsage marks a flag parsing error that the flag package already printed.
var errUsage = errors.New("usage error")

// newFlagSet returns a flag set for a subcommand that writes its help to
// stderr. operands describes the positional arguments, for example "[dir]".
func newFlagSet(name, summary, operands string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("ledgershapes "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		usageLine := strings.TrimSpace("ledgershapes " + name + " [flags] " + operands)
		fmt.Fprintf(stderr, "%s\n\nUsage: %s\n\nFlags:\n", summary, usageLine)
		fs.PrintDefaults()
	}
	return fs
}

// parseFlags parses args and maps flag errors to errUsage. Help stays flag.ErrHelp.
func parseFlags(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return err
	}
	return errUsage
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "LedgerShapes: a test kit for apps that read the Stellar ledger.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage: ledgershapes <command> [flags]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-10s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Flags:")
	fmt.Fprintln(w, "  --version  print the version and exit")
	fmt.Fprintln(w)
	fmt.Fprintln(w, `Run "ledgershapes <command> -h" for the flags of one command.`)
}

// resolveVersion prefers the version set at link time, then the module
// version recorded by "go install", then "dev".
func resolveVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}
