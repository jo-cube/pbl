# Core Commands

`--sync` controls data commits. Database initialization and new-collection
metadata are always synced.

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
space later; drop does not force a compaction.
