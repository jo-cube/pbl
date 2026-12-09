# Usage guide

This guide shows the jobs `pbl` is meant to make easy: lookups, persistent sets,
NDJSON joins, ordered scans and compacted streams. The
[CLI reference](cli.md) holds the contracts, and the
[command manuals](commands/README.md) hold every flag.

## Database path

Use `-d` for one command or `PBL_DB` for a shell session:

```sh
export PBL_DB=./work.pbl
pbl init
pbl info
```

`put`, `import` and `apply` create the database when needed; other commands
require it to exist. See [database path](cli.md#database-path).

## Pipelines on one database

Two pbl commands on the same database in one pipeline conflict: whichever opens
second exits 5. Stage the data through a file instead:

```sh
pbl scan users -o kv > users.tsv &&
  pbl import users-copy -i kv < users.tsv
```

In every pipeline, run `set -o pipefail` first. Otherwise a downstream exit 0
can hide an upstream failure; for example, import exits 0 on empty input.

```sh
set -o pipefail
```

When `head` or another reader closes the pipe early, the pbl command writing to
it can be killed by SIGPIPE (status 141). With `pipefail` the pipeline reports
that. For scans, use `--limit` when you need only the first records. See
[exit codes](cli.md#exit-codes).

## Durability

`put`, `del` and `drop` sync by default; `import`, `apply` and `del-many` do
not. See [durability](cli.md#durability) for what survives a crash and how to
build a database all or nothing.

## Backups and snapshots

Copy every collection and all metadata at one consistent point:

```sh
pbl -d ./work.pbl checkpoint ./snapshot.pbl
pbl -d ./snapshot.pbl info
```

The destination must be a new path outside the source. On the same filesystem
the copy shares disk blocks with the source, so copy or archive it before you
treat it as a backup on other media. See [checkpoint](commands/core.md#checkpoint).

## Key/value table

Import tab-separated rows:

```sh
printf 'u2\tGrace\nu1\tAda\n' | pbl import names -i kv
```

By default the last value for each key wins (`--duplicates replace`). Use
`--duplicates keep` to keep the first, or `--duplicates error` to reject
repeats. Policies compare against both stored keys and keys earlier in the same
input. See [import](commands/import-apply.md#import).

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

Use `--missing null` when downstream needs one output record per input key.
See [missing keys](cli.md#missing-keys) for the bytes each format writes.

## Persistent set

Store each line as both key and value:

```sh
pbl import blocked -i line < blocked_ids.txt
```

Keep only input lines whose keys are in the set, or, with `--invert`, only those
that are not:

```sh
pbl exists blocked < incoming_ids.txt
pbl exists blocked --invert < incoming_ids.txt
```

`exists` exits 0 even when nothing matches. To fail on the first key that is
not in the set, see [strict membership](cli.md#missing-keys).

To record new keys and select their first occurrence in one step:

```sh
pbl import seen -i line --duplicates keep --emit-new < feed > new.txt
```

Records are written before their batch is stored, so delivery is
at-least-once: after a failure or crash, a rerun can emit some records again.
Write to a file, and start downstream only after import exits 0, for example
`... > new.txt && process < new.txt`. If downstream is another pbl command on
the same database, a file is required anyway. See
[emit new records](commands/import-apply.md#emit-new-records).

## NDJSON lookup and join

Import JSON objects keyed by a field:

```sh
pbl import users -i ndjson --key-field id < users.ndjson
```

Join JSON events with stored user objects:

```sh
pbl join users --on user_id --as user < events.ndjson
```

Missing joins attach `null` by default. Use `--missing skip` for an inner join,
or `--missing error` to fail on the first missing lookup.

Key fields must be JSON strings, so quote IDs even when they hold only digits.
Attached values keep their number precision, including large IDs such as
`9007199254740993`.

## Compound ordered keys

Repeated `--key-field` flags build one key with `--key-sep` (default `:`)
between the parts. See [compound keys](cli.md#names-keys-and-limits).

```sh
pbl import events -i ndjson --key-field user_id --key-field ts < events.ndjson
```

Scan one user's prefix:

```sh
pbl scan events --prefix 'u123:'
```

Scan a half-open range, `start <= key < end`:

```sh
pbl scan events --start 'u123:2026-01-01' --end 'u123:2026-02-01'
```

Read the latest ten events for that user without scanning the whole collection:

```sh
pbl scan events --prefix 'u123:' --reverse --limit 10 -o ndjson
```

Prefix and range bounds combine, and either bound may be left out:

```sh
pbl scan events --prefix 'u123:' --start 'u123:2026-01-01' -o keys
pbl count events --prefix 'u123:' --end 'u123:2026-02-01'
```

`count` visits keys without reading values.

For compound joins, repeat `--on` in the same order as the import key fields:

```sh
pbl join events --on user_id --on ts --as event < requests.ndjson
```

## Raw values

Use `raw` for one opaque value under one key:

```sh
pbl import artifacts -i raw --key build.tar < payload.bin
pbl get artifacts build.tar -o raw > build.tar
```

`put --stdin` also stores all of stdin as one value.

## Lossless export

Use the `frame` format to keep arbitrary key and value bytes:

```sh
pbl scan src -o frame > src.frame
pbl import dst -i frame < src.frame
```

Frame import merges into the destination like any other import. See
[frame](cli.md#input-formats) for the byte layout.

## Compacted streams

Apply a compacted Kafka topic with `kcat`, the Kafka command-line consumer:

```sh
kcat -C -b "$BROKERS" -t "$TOPIC" -o beginning -e -f '%k\t%S\t%s\n' |
  pbl apply users -i kcat --batch-size 5000 --batch-bytes 32MB
```

A payload length of `-1` deletes the key. See [kcat](cli.md#input-formats) for
the record layout, and use `frame` for producers that need binary-safe keys.

For delete-heavy streams, add an in-memory Bloom filter. It skips deletes for
keys that are certainly absent:

```sh
kcat -C -b "$BROKERS" -t "$TOPIC" -o beginning -e -f '%k\t%S\t%s\n' |
  pbl apply users -i kcat --bloom-filter --expected-key-count 800M \
    --batch-size 5000 --batch-bytes 32MB
```

See [apply](commands/import-apply.md#apply) to size `--expected-key-count`.

## Collection cleanup

`del` succeeds when the key is absent; add `--missing error` to require it.
After mass deletes, reclaim disk space with `compact`:

```sh
pbl del-many users < stale-ids.txt
pbl compact users
```

Remove a collection and all its data, then reclaim its space:

```sh
pbl drop scratch
pbl compact scratch
```

`drop` succeeds if the collection is already absent. A later write recreates
it. See [drop](commands/core.md#drop) and [compact](commands/core.md#compact).
