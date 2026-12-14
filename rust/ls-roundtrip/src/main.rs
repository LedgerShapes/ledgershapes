//! Round-trip check: decode each LedgerCloseMeta file with the stellar-xdr
//! crate, re-encode it and compare the bytes with the input.
//!
//! Only `--version` is implemented so far.

use std::process::ExitCode;

const NAME: &str = env!("CARGO_PKG_NAME");
const VERSION: &str = env!("CARGO_PKG_VERSION");

/// Returns the line printed by `--version`.
fn version_line() -> String {
    format!("{NAME} {VERSION}")
}

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    match args.as_slice() {
        [flag] if flag == "--version" || flag == "-V" => {
            println!("{}", version_line());
            ExitCode::SUCCESS
        }
        _ => {
            eprintln!("{NAME}: round-trip check not implemented\nUsage: {NAME} --version");
            ExitCode::from(2)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn version_line_names_the_binary_and_its_version() {
        assert_eq!(
            version_line(),
            format!("ls-roundtrip {}", env!("CARGO_PKG_VERSION"))
        );
    }
}
