//! Round-trip check: decode each LedgerCloseMeta file with the stellar-xdr
//! crate, re-encode it and compare the bytes with the input.

use std::process::ExitCode;

fn main() -> ExitCode {
    eprintln!("ls-roundtrip: not implemented");
    ExitCode::FAILURE
}
