# Usage Guide

This guide shows the workflows `pbl` is meant to make easy: local lookups,
persistent sets, NDJSON joins, ordered scans, and compacted stream materializing.
See [cli.md](cli.md) for the CLI contract and [commands/](commands/) for every
command flag.

## Database Path

Use `--db` for one command or `PBL_DB` for a shell session:

```sh
export PBL_DB=./work.pbl
pbl init
pbl info
```

Write commands that create records initialize the database when needed. Read,
delete, metadata, and stream lookup commands require the database directory to
already exist.

## Pipelines on one database

Follow the [database access rule](cli.md#database-access) by staging dependent
steps through a file, so their database opens happen in sequence:

```sh
set -o pipefail
pbl scan users --output-format kv > users.tsv &&
  pbl import users-copy --input-format kv < users.tsv
```

In Bash or Zsh, `set -o pipefail` makes a pipeline fail when any step fails.
Without it, `pbl scan A | pbl import B --input-format kv` can report success: `scan`
fails to open the busy database while `import` exits 0 after receiving no records.
Staging avoids competing opens; `pipefail` exposes upstream failures in pipelines.

When a downstream command such as `head` closes its input early, any pbl command
writing to the pipe can be terminated by SIGPIPE. Bash and Zsh report pbl's
status as 141; with `pipefail`, the pipeline reports that failure even if `head`
succeeds. See [exit codes](cli.md#exit-codes). For scans, prefer `--limit` when
you need only the first records.

## Durability

`put`, `del`, and `drop` default to `--sync=true`. Bulk commands (`import`,
`apply`, and `del-many`) default to `--sync=false`; add `--sync` to sync each
data commit. Values require `=`: use `--sync=false` to disable sync, because a
bare `false` is a positional argument. Without `--sync`, bulk commands skip the
write-ahead log and flush before exiting; a killed process keeps a prefix of the
input, so rerun the command or use `--sync` (see
[durability](cli.md#durability)). Database initialization and new-collection
metadata are always durable before data.

## Backups and snapshots

Copy every collection and all metadata at one consistent point:

```sh
pbl --db ./work.pbl checkpoint ./snapshot.pbl
pbl --db ./snapshot.pbl info
```

The source must exist and be free of other pbl processes. The destination must
not exist and must be outside the source directory. Earlier unsynced writes
are included. Later writes to either database do not change the other.
Success writes nothing to stdout.

On the same filesystem, hard links share disk blocks with the source. Copy or
archive the checkpoint for a backup on other media; retaining a checkpoint can
keep disk blocks in use after the source changes.

## Key/Value Table

Import tab-separated rows:

```sh
printf 'u2\tGrace\nu1\tAda\n' | pbl import names --input-format kv
```

Import defaults to `--duplicates replace`: the last value for each key wins.
Use `--duplicates keep` to preserve a stored value or the first input occurrence,
or `--duplicates error` to exit 4 on an existing or repeated key. Policies apply
across batches and to raw import; raw keep can return without reading stdin
when the key already exists.

Scan returns records ordered by key:

```sh
pbl scan names
```

```text
u1	Ada
u2	Grace
```

Read one key:

```sh
pbl get names u1
```

Read many keys in input order. Missing keys are skipped by default:

```sh
printf 'u2\nmissing\nu1\n' | pbl get-many names
```

```text
Grace
Ada
```

Use `--missing null` when downstream tools need one output record per input key.

## Persistent Set

Store each line as both key and value:

```sh
cat blocked_ids.txt | pbl import blocked --input-format line --key-mode value
```

Keep only records that exist in the set:

```sh
cat incoming_ids.txt | pbl exists blocked
```

Keep only records that are not in the set:

```sh
cat incoming_ids.txt | pbl exists blocked --invert
```

To record new keys and select their first occurrence in one step:

```sh
pbl import seen -i line --duplicates keep --emit-new < feed > new.txt
```

Staging through a file lets pbl close the database before the next step; one pbl
process holds a database at a time. Use a pipe only when downstream tolerates
repeats. Import emits and flushes each batch before committing it, so a failure
can leave emitted records unrecorded. A rerun emits those records again;
without `--sync`, a crash can repeat more than the last batch. See
[emit new records](commands/import-apply.md#emit-new-records) for the delivery
contract and output formats. The stored keys track import, rather than whether
downstream processing completed; retrying that processing needs its own recovery
plan. Start the next command only after import succeeds.

`exists` exits 0 even when no records match, with or without `--invert`. For
strict membership validation, use:

```sh
cat incoming_ids.txt | pbl get-many blocked --missing error > /dev/null
```

The first missing key exits non-zero: 2, or 6 if output was already written,
including when stdout is discarded.

## NDJSON Lookup And Join

Import JSON objects keyed by a field:

```sh
cat users.ndjson | pbl import users --input-format ndjson --key-field id
```

Join JSON events with stored user objects:

```sh
cat events.ndjson | pbl join users --on user_id --as user
```

Missing joins attach `null` by default. Use `--missing skip` for inner-join
behavior or `--missing error` to fail if a lookup is missing.

Stored values must be valid JSON when they are attached to NDJSON input.
Fields used as keys must be strings. JSON numbers in attached values retain their
precision, including large IDs such as `9007199254740993`. Use string fields for
lookup keys even when an ID contains only digits.

## Compound Ordered Keys

Repeated `--key-field` flags build one key with `--key-sep` between parts. The
default separator is `:`.

The separator must be one byte, and key parts may not contain it. This keeps the
compound key mapping unambiguous; choose a different `--key-sep` when the data
contains `:`.

```sh
cat events.ndjson \
  | pbl import events --input-format ndjson --key-field user_id --key-field ts
```

Scan one user's prefix:

```sh
pbl scan events --prefix 'u123:'
```

Scan a half-open range:

```sh
pbl scan events --start 'u123:2026-01-01' --end 'u123:2026-02-01'
```

Read the latest ten events for that user without scanning the whole collection:

```sh
pbl scan events --prefix 'u123:' --reverse --limit 10 --output-format ndjson
```

Prefix and range bounds can be combined. Either range bound may be omitted:

```sh
pbl scan events --prefix 'u123:' --start 'u123:2026-01-01' --output-format keys
pbl count events --prefix 'u123:' --end 'u123:2026-02-01'
```

`count` visits matching keys without fetching values. It counts records correctly
regardless of newlines inside keys. With `scan`, use `--output-format line` to emit
one value per line, or `--output-format raw` to concatenate values without
separators.

For compound joins, repeat `--on` in the same order as the import key fields:

```sh
cat requests.ndjson | pbl join events --on user_id --on ts --as event
```

## Raw Values

Use `raw` for one opaque value under one key:

```sh
cat payload.bin | pbl import artifacts --input-format raw --key build.tar
pbl get artifacts build.tar --output-format raw > build.tar
```

`raw` import and `put --stdin` read one complete value from stdin.

Text input records and raw values are limited to 64 MiB. Frame and kcat keys
and values each have an independent 64 MiB limit.

## Lossless Export

Use frame format to preserve arbitrary key and value bytes:

```sh
pbl scan src -o frame > src.frame
pbl import dst -i frame < src.frame
```

Frame import merges put records into the destination using `--duplicates`,
`--batch-size`, `--batch-bytes` and `--sync` like KV import. Delete records are
bad input (exit 4); use `apply -i frame` for put/delete streams.

## Compacted Streams

Apply a compacted Kafka topic through `kcat`:

```sh
kcat -C -b "$BROKERS" -t "$TOPIC" -o beginning -e -f '%k\t%S\t%s\n' \
  | pbl apply users --input-format kcat --batch-size 5000 --batch-bytes 32MB
```

Payload length `-1` deletes the key. Payload length `0` stores an empty value.

For delete-heavy streams, use an in-memory Bloom filter to avoid writing
deletes for keys definitely absent from the collection:

```sh
kcat -C -b "$BROKERS" -t "$TOPIC" -o beginning -e -f '%k\t%S\t%s\n' \
  | pbl apply users --input-format kcat --bloom-filter \
      --expected-key-count 800M --batch-size 5000 --batch-bytes 32MB
```

The expected count includes existing keys and distinct keys put by the input.
`800M` uses about 1.1 GB. Existing collections are scanned once before stdin is
consumed; values are not copied into application memory.

For binary-safe producers, emit frame records instead:

```text
P <key-bytes> <value-bytes>\n<key><value>
D <key-bytes>\n<key>
```

`import` and `apply` commit incrementally. If later input is invalid, records in
earlier committed batches remain stored.

## Collection Cleanup

`del` succeeds when the key is absent by default (`--missing skip`). Use
`pbl del users u1 --missing error` to require a present key and exit 2 otherwise.
`del-many` always tolerates missing keys.

After mass deletes with `del-many`, `del`, or `apply`, request disk space
reclamation with `compact`:

```sh
pbl del-many users < stale-ids.txt
pbl compact users
```

Remove a collection and all its data:

```sh
pbl drop scratch
pbl collections
```

Drop removes the records and collection metadata atomically, syncs by default,
and succeeds if the collection is already absent. Other collections stay intact.
A subsequent write recreates the collection. Disk space is reclaimed during
Pebble compaction.

To request reclamation immediately after a drop, use the same collection name:

```sh
pbl drop scratch
pbl compact scratch
```

`compact` accepts absent or dropped collection names without recreating them.
It preserves other collections' data and all metadata, reads no stdin, and
writes no stdout. The database must exist. Compaction rewrites data, needs
temporary free space, and holds the database for its duration; exact savings
depend on the stored data and layout.

## Useful Commands

```text
pbl collections
pbl info
pbl stats
pbl count <collection>
pbl scan <collection>
pbl del <collection> <key>
pbl del-many <collection>
pbl drop <collection>
pbl compact <collection>
```
