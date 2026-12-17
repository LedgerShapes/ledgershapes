# reproductions

Expected-verdict files, one per public sighting and adapter ref. CI runs
`ledgershapes replay --expect <file>` and passes when the observed verdicts match.

```json
{
  "adapter": "wallet-backend",
  "ref": "<full commit hash>",
  "sighting": "<URL of the upstream issue or pull request>",
  "expect": { "<entry-id>": "halted", "<other-entry-id>": "*" }
}
```

`"*"` means "do not assert". Entries not listed must `pass`. Refs are full commit hashes.
The first files are added in Sprint 1.
