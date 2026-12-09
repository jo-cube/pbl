# CLI Reference

`pbl` follows a narrow rule: data goes to stdout, diagnostics go to stderr.
Commands are meant to compose with pipes and shell redirection.

For expanded command behavior, parameters, and behind-the-scenes notes, see the
[command manual](commands/README.md).

```text
pbl [global flags] <command> [command flags] [args]
```

Use `pbl --help` for commands grouped by task, or `pbl <command> --help`
(equivalently `pbl help <command>`) for input/output, flags, and examples.
Requested help goes to stdout. Unknown commands and help topics are
[usage errors](#exit-codes) reported on stderr.

## Global Flags

```text
-d, --db <path>   database directory
--quiet           suppress diagnostics
-h, --help        print help
-v, --version     print version
```

Database path resolution:

1. `--db` / `-d`
2. `PBL_DB`
3. `.pbl`

Write commands that create records initialize the database if needed. Read,
delete, metadata, and stream lookup commands require the database directory to
exist.

An empty uninitialized Pebble database may be initialized by a write command.
A non-empty Pebble database without pbl format metadata is rejected.

## Database Access

One pbl process opens a database directory at a time, readers included.
Concurrent opens fail with exit code 5. See [Pipelines on one database](usage.md#pipelines-on-one-database)
for staging steps through a file and detecting pipeline failures.

`checkpoint <dest>` copies the whole database at one consistent point, including
earlier unsynced writes. It opens the existing source read-write and requires
exclusive access. The destination must not exist or be inside the source,
after resolving symlinks and `..`; these argument errors exit 3 before opening
the source. Missing or busy sources and checkpoint write failures exit 5.
A failed checkpoint removes its partial destination and preserves existing
parent directories. Success exits 0 with no stdout. Open the copy with
`pbl --db <dest> ...`; see [Backups and snapshots](usage.md#backups-and-snapshots).

`compact <collection>` reclaims space after mass deletes or a drop by compacting
that collection's key range and waiting for completion. The database must exist;
an absent or dropped collection succeeds without recreating metadata. Success
exits 0 with no stdout; invalid names exit 3, and open or compaction failures
exit 5. Other collections' data and all metadata are preserved. Compaction
rewrites data, needs temporary free space, and holds the database for its
duration; exact space savings vary. See [compact](commands/core.md#compact).

## Exit Codes

```text
0 success
1 general runtime error
2 not found / no required match
3 bad usage
4 bad input data
5 storage/open/lock error
6 partial failure after stdout output began
```

Exit-6 diagnostics end with `; stdout is incomplete`.
If a command fails and flushing stdout also fails, the command's error is kept
and `; writing stdout: <error>` is appended. A flush failure alone exits 1;
either case exits 6 if bytes were already written to stdout.

If downstream closes a pipe, for example with `| head`, writing to stdout can
terminate pbl with SIGPIPE. Bash and Zsh report status 141 for pbl in that case,
without a pbl diagnostic. This is signal termination, outside the exit codes
above; use `set -o pipefail` to detect it in a pipeline. See
[pipeline handling](usage.md#pipelines-on-one-database).

## Durability

Single-key writes and collection drops sync by default. Bulk commands (`import`,
`apply`, and `del-many`) batch records and do not sync each batch unless `--sync`
is set.
Use `--sync=false` on `put`, `del`, or `drop` to disable data-commit sync.
Boolean values require `=`: a bare `false` is read as a positional argument.
Database initialization and new-collection metadata are always durable before
any data is written, independently of this flag.

Without `--sync`, bulk commands write without a write-ahead log. If the
process is killed or the machine stops, the collection keeps a prefix of the
committed input, which can be shorter than the batches already reported; rerun
the command, or use `--sync` to make each batch durable as it commits.

Without `--sync`, a bulk command flushes committed batches to disk before a
normal return, including handled input errors. When that flush succeeds, a
reported `; N batches already committed` holds after the command returns.
Signal termination, including SIGPIPE, bypasses this cleanup; a flush or storage
failure can also prevent durability.

To build a new database all or nothing, import into a temporary path and rename
it on success:

```sh
pbl -d new.tmp import users -i kv < users.tsv && mv new.tmp new
```

## Missing Keys

`del --missing skip|error` defaults to `skip`; `error` exits 2 for an absent key.
`get` defaults to `--missing error`, `get-many` to `--missing skip`, and `join`
to `--missing null`. `del-many` always tolerates missing keys.

`exists` is a filter with optional `--invert`, and exits 0 when nothing matches.
For strict membership, use `get-many --missing error` with stdout discarded. It
exits non-zero on the first missing key: 2, or 6 if output was already written,
even when redirected to `/dev/null`.

## Formats

Use `--input-format` (`-i`) for stdin and `--output-format` (`-o`) for stdout.
`import` and `apply` require an input format. `get-many`, `del-many`, and `exists`
default to line input. `join` always reads and writes NDJSON without format flags.
Invalid formats are usage errors and list the available choices.

Explicit `--key-field` and `--key-sep` require NDJSON input. Import's `--key-mode`
requires line input and `--key` requires raw input. Raw import does not use batches;
explicit `--batch-size` or `--batch-bytes` is a usage error. Defaults do not trigger
these errors.

Output formats and defaults:

| Commands | Allowed output formats | Default |
| --- | --- | --- |
| get, get-many | line, raw, kv, ndjson, keyed-ndjson | line |
| scan | kv, line, keys, raw, ndjson, keyed-ndjson, frame | kv |
| collections | line, ndjson | line |
| info, stats | text, ndjson | text |

`line` output is value bytes plus LF. `raw` output is exactly value bytes,
without separators or added newlines; multiple values concatenate. `keys` emits
key bytes plus LF. `kv` emits key bytes, TAB, value bytes, LF. `ndjson` emits a
validated JSON value plus LF. `keyed-ndjson` emits
`{"_key":...,"_value":...}` plus LF. `frame` preserves binary keys and values.
`--missing null` with raw output is a usage error before the database opens.

`raw` input is uninterpreted bytes.

`line` is one record per input line.

`kv` is one record per line, split on the first tab:

```text
key<TAB>value
```

`ndjson` input is one JSON object per line. Key fields must be strings. Repeated
`--key-field` flags build a compound key joined with the one-byte `--key-sep`,
which defaults to `:`. Compound key parts may not contain that separator.
Point operations, imports, apply streams, and stream lookups reject empty user
keys. NDJSON output is normalized as needed to one JSON value per line. Text
input records, raw values, and each key/value in frame or kcat records are limited
to 64 MiB. When JSON is wrapped with a key or attached by join, numeric literals
retain their precision. Output may compact whitespace and escape characters;
object member order is not a contract.

`frame` output is a binary-safe sequence of put records restored with
`import --input-format frame`. Use it when an export must preserve arbitrary
key and value bytes. Frame import merges into the collection and rejects delete
records with exit 4; use `apply --input-format frame` for put/delete streams.

Import uses `--duplicates replace|keep|error`, default `replace`. `keep` preserves
the stored value or first input occurrence; `error` exits 4 on an existing or
repeated key. Policies apply across batches, including frame input, and to raw
input. Raw keep can return without reading stdin for an existing key.

Bulk commands commit incrementally. An input error can leave earlier batches
committed.

`import --emit-new` writes new records in input order, flushing stdout before
each batch commit. See [emit new records](commands/import-apply.md#emit-new-records)
for output bytes and the at-least-once delivery contract.

## Command Map

Records:

```text
pbl put <collection> <key> <value>
pbl get <collection> <key>
pbl del <collection> <key>
```

See [core commands](commands/core.md).

Ordered reads:

```text
pbl scan <collection> [--prefix <prefix>] [--start <start>] [--end <end>]
  [--reverse] [--limit <n>] [--output-format kv|line|keys|raw|ndjson|keyed-ndjson|frame]
pbl count <collection> [--prefix <prefix>] [--start <start>] [--end <end>]
```

See [ordered reads](commands/ordered-reads.md).

Streams:

```text
pbl import <collection> --input-format kv|line|ndjson|raw|frame
pbl apply <collection> --input-format kcat|frame
pbl get-many <collection>
pbl del-many <collection>
pbl exists <collection>
pbl join <collection> --on <field> --as <field>
```

See [import and apply](commands/import-apply.md) and
[stream commands](commands/streams.md).

Collections and database:

```text
pbl init
pbl checkpoint <dest>
pbl collections
pbl drop <collection>
pbl compact <collection>
pbl info
pbl stats
```

See [init, checkpoint, drop and compact](commands/core.md) and [metadata commands](commands/metadata.md).
