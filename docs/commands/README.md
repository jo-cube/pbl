# Command Manual

This directory holds the expanded command reference for `pbl`.

- [Core commands](core.md): `init`, `checkpoint`, `put`, `get`, `del`, `drop`, `compact`
- [Ordered reads](ordered-reads.md): `scan`, `count`
- [Import and apply](import-apply.md): `import`, `apply`
- [Stream commands](streams.md): `get-many`, `del-many`, `exists`, `join`
- [Metadata commands](metadata.md): `collections`, `info`, `stats`

For common workflows, see [../usage.md](../usage.md). For the compact CLI
contract, global flags, formats, and exit codes, see [../cli.md](../cli.md).

## Shared Rules

- stdout is data. Diagnostics, errors, and optional ingest stats go to stderr.
- Values are opaque bytes. Formats only describe CLI input and output.
- Keys are ordered by raw bytes.
- Stream commands preserve input order.
- One Pebble directory stores every logical collection.
- `--db` overrides `PBL_DB`; if neither is set, `.pbl` is used.
- Single-key writes and collection drops sync by default. Bulk commands
  (`import`, `apply`, and `del-many`) do not sync each batch unless `--sync` is set.
- `--limit 0` means no limit.
- Text input records, raw values, and each binary-format key/value are limited
  to 64 MiB.
- User keys passed to point and stream operations must be non-empty.
- Bulk commands commit incrementally; an error can leave earlier batches stored.

## Formats

Use `--input-format` (`-i`) for stdin and `--output-format` (`-o`) for stdout.

`raw` output is exactly the stored value bytes; multiple values concatenate.
`line` output is value bytes followed by LF. Input `line` reads one record per line.
`keys` output is key bytes followed by LF and is available only on scans.

`kv` is one input or output record per line:

```text
key<TAB>value
```

`ndjson` input is one JSON object per line. Key fields must be strings. Repeated
`--key-field` flags build a compound key joined with the one-byte `--key-sep`,
which defaults to `:`; key parts may not contain the separator. Output occupies
one JSON value per line. `keyed-ndjson` output wraps each value as
`{"_key":...,"_value":...}` followed by LF.

`frame` is a binary-safe format. Frame export emits puts; restore them with
`import -i frame` without losing key or value bytes. Use `apply -i frame` for
put/delete streams.
