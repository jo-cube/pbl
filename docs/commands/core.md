# Core Commands

`--sync` controls data commits. Database initialization and new-collection
metadata are always durable before data; see [durability](../cli.md#durability).

## init

```text
pbl init [--if-not-exists]
```

Creates the Pebble directory if needed and writes pbl storage metadata. Success
writes no stdout. Running `init` on an initialized database is an error.

Flags:

- `--if-not-exists`: return success if the database is already initialized and
  compatible.

Behind the scenes: metadata records define the storage format version. pbl uses
that version check before normal reads and writes.

## checkpoint

```text
pbl checkpoint <dest>
```

Copies every collection and all metadata at one consistent point, including
earlier unsynced writes. Reads no stdin and writes no stdout. There are no
command flags; select the source with the usual `--db` / `-d` or `PBL_DB`.

The source must be an existing initialized database with no other process
holding it open. The destination must not exist, equal the source, or lie inside
it, after resolving symlinks and `..`. Destination argument errors exit 3 before
the source is opened. Missing or busy sources and write failures exit 5; write
failures remove the partial destination while preserving existing parents.

```sh
pbl --db ./data.pbl checkpoint ./snapshot.pbl
```

Open the checkpoint with `pbl --db ./snapshot.pbl info`, `scan`, or any other
command. Later writes to either database do not change the other.

Behind the scenes: the source opens read-write with WAL enabled, and Pebble
flushes and syncs its WAL before checkpointing. Immutable tables use hard links
where supported, with copying as a fallback; WAL and manifest files are copied.
Hard links share disk blocks on the same filesystem, so copy or archive the
checkpoint for a backup on other media. See
[Backups and snapshots](../usage.md#backups-and-snapshots).

## put

```text
pbl put <collection> <key> <value> [--sync[=true|false]]
pbl put <collection> <key> --stdin [--sync[=true|false]]
```

Stores or replaces one value. Without `--stdin`, `<value>` is the third
argument. With `--stdin`, pbl reads all stdin bytes, including newlines, as the
value.

Flags:

- `--stdin`: read the value from stdin instead of argv.
- `--sync`: sync the data commit before returning (default `true`). Use
  `--sync=false` to disable it; Boolean values require `=`.

Behind the scenes: `put` initializes the database if needed and writes collection
metadata before storing the key.

## get

```text
pbl get <collection> <key>
  [--output-format line|raw|kv|ndjson|keyed-ndjson]
  [--missing error|skip|null]
```

Reads one value. Default `line` output is value bytes plus LF.

Flags:

- `--output-format` (`-o`): `line` adds LF, `raw` emits only value bytes, `kv`
  emits `key<TAB>value` plus LF, `ndjson` emits a JSON value plus LF, and
  `keyed-ndjson` wraps JSON as `{"_key":...,"_value":...}` plus LF.
- `--missing`: choose whether missing keys exit 2 (default `error`), emit nothing
  (`skip`), or emit a null record (`null`). `null` with raw output is a usage error
  checked before opening the database.

Point keys must be non-empty.

Behind the scenes: read commands require the database directory to exist. Missing
null output is shaped to the selected format.

## del

```text
pbl del <collection> <key> [--missing skip|error] [--sync[=true|false]]
```

Deletes one key. Missing keys are success by default so deletes are idempotent in
scripts.

Flags:

- `--missing`: `skip` (default) succeeds if the key is absent; `error` exits 2.
- `--sync`: sync the data commit before returning (default `true`). Use
  `--sync=false` to disable it; Boolean values require `=`.

Behind the scenes: `--missing error` checks existence before deleting. With
`--missing skip`, Pebble deletion is used directly.

## drop

```text
pbl drop <collection> [--sync[=true|false]]
```

Deletes every record and the collection metadata. Success writes no stdout.
An absent collection is success, so repeated drops are idempotent. The database
must exist. A later put, import, or apply can recreate the collection.

The operation syncs by default. `--sync=false` disables the commit sync; Boolean
values require `=`.

Behind the scenes: a single Pebble batch deletes the collection key range and
its metadata atomically. No per-key scan or delete list is needed. Other
collections and database metadata are preserved. Pebble compaction reclaims disk
space later; drop does not force a compaction. Use `pbl compact <collection>`
to request reclamation after dropping a collection.

## compact

```text
pbl compact <collection>
```

Compacts the named collection's key range and waits for completion. Run it after
mass deletes or a collection drop to reclaim space. Reads no stdin and writes no
stdout. There are no command flags; choose the existing database with the usual
`--db` / `-d` or `PBL_DB`.

```sh
pbl del-many users < stale-ids.txt
pbl compact users
```

An absent or dropped collection succeeds without recreating its metadata.
Invalid collection names exit 3; missing or busy databases and compaction errors
exit 5. Other collections' data and all metadata are preserved.

Compaction rewrites data, needs temporary free space, and holds the database for
its duration. Space savings depend on the data and existing storage layout.

Behind the scenes: pbl passes only the collection bounds to Pebble's blocking
manual compaction. Pebble processes overlapping tables and discards obsolete
records and eligible deletion markers; shared tables can be rewritten while
preserving other collections' records and metadata.
