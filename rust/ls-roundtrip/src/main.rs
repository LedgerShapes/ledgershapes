//! Round-trip check: decode each LedgerCloseMeta file with the stellar-xdr
//! crate, re-encode it and compare the bytes with the input.
//!
//! Usage:
//!   ls-roundtrip <file>...    one line per file, exit 1 if any file fails
//!   ls-roundtrip --version
//!
//! Output lines follow manifest-spec §6 check V7:
//!   <file>  OK
//!   <file>  ROUNDTRIP-RS first diff at byte N
//!   <file>  DECODE <reason>

use std::path::Path;
use std::process::ExitCode;

use stellar_xdr::{LedgerCloseMeta, Limits, ReadXdr, WriteXdr};

const NAME: &str = env!("CARGO_PKG_NAME");
const VERSION: &str = env!("CARGO_PKG_VERSION");

/// Deepest XDR nesting accepted while decoding. It bounds recursion on hostile
/// input. Real ledgers stay far below it.
const MAX_DEPTH: u32 = 1000;

/// Result of checking one file.
#[derive(Debug, PartialEq, Eq)]
enum Outcome {
    /// Decoding and re-encoding gave back the same bytes.
    Same,
    /// Re-encoding gave different bytes. Holds the index of the first difference.
    Differs(usize),
    /// The bytes are not exactly one LedgerCloseMeta.
    Undecodable(String),
}

/// Returns the line printed by `--version`.
fn version_line() -> String {
    format!("{NAME} {VERSION}")
}

/// Decodes `bytes` as one LedgerCloseMeta, with no trailing bytes, and
/// re-encodes it. Decoding never reads past the input, so the input size bounds
/// every allocation.
fn round_trip(bytes: &[u8]) -> Outcome {
    let limits = Limits {
        depth: MAX_DEPTH,
        len: bytes.len(),
    };
    let lcm = match LedgerCloseMeta::from_xdr(bytes, limits) {
        Ok(lcm) => lcm,
        Err(e) => return Outcome::Undecodable(e.to_string()),
    };
    match lcm.to_xdr(Limits::none()) {
        Ok(again) => first_diff(bytes, &again).map_or(Outcome::Same, Outcome::Differs),
        Err(e) => Outcome::Undecodable(format!("re-encode: {e}")),
    }
}

/// Returns the index of the first byte where `a` and `b` differ. When one is a
/// prefix of the other, that is the length of the shorter one.
fn first_diff(a: &[u8], b: &[u8]) -> Option<usize> {
    a.iter()
        .zip(b)
        .position(|(x, y)| x != y)
        .or_else(|| (a.len() != b.len()).then(|| a.len().min(b.len())))
}

/// Checks one file and prints its line. Returns true when the file passed.
fn check_file(path: &Path) -> bool {
    let line = match std::fs::read(path) {
        Ok(bytes) => match round_trip(&bytes) {
            Outcome::Same => return report(path, "OK", true),
            Outcome::Differs(at) => format!("ROUNDTRIP-RS first diff at byte {at}"),
            Outcome::Undecodable(reason) => format!("DECODE {reason}"),
        },
        Err(e) => format!("READ {e}"),
    };
    report(path, &line, false)
}

fn report(path: &Path, line: &str, ok: bool) -> bool {
    println!("{}  {line}", path.display());
    ok
}

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    match args.as_slice() {
        [flag] if flag == "--version" || flag == "-V" => {
            println!("{}", version_line());
            ExitCode::SUCCESS
        }
        [] => {
            eprintln!("Usage: {NAME} <file>...\n       {NAME} --version");
            ExitCode::from(2)
        }
        files => {
            // Check every file, even after a failure, so one run reports all of them.
            let failed = files.iter().filter(|f| !check_file(Path::new(f))).count();
            if failed == 0 {
                ExitCode::SUCCESS
            } else {
                ExitCode::from(1)
            }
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

    #[test]
    fn first_diff_finds_the_first_differing_byte() {
        assert_eq!(first_diff(b"abc", b"abc"), None);
        assert_eq!(first_diff(b"abc", b"abd"), Some(2));
        assert_eq!(first_diff(b"abc", b"ab"), Some(2));
        assert_eq!(first_diff(b"", b"a"), Some(0));
    }

    #[test]
    fn garbage_is_undecodable_not_a_panic() {
        assert!(matches!(round_trip(&[0xff; 16]), Outcome::Undecodable(_)));
        assert!(matches!(round_trip(&[]), Outcome::Undecodable(_)));
    }

    #[test]
    fn trailing_bytes_are_rejected() {
        let mut bytes = std::fs::read(fixture()).expect("fixture");
        assert_eq!(round_trip(&bytes), Outcome::Same);
        bytes.extend_from_slice(&[0, 0, 0, 0]);
        assert!(matches!(round_trip(&bytes), Outcome::Undecodable(_)));
    }

    /// A real LedgerCloseMeta captured from a local network in the Sprint 0 spike.
    fn fixture() -> std::path::PathBuf {
        Path::new(env!("CARGO_MANIFEST_DIR")).join("testdata/ledger.xdr")
    }
}
