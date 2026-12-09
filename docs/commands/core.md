# Core commands

## init

```text
pbl init [--if-not-exists]
```

Creates the database directory if needed and writes pbl metadata, including
the storage format version. Writes no stdout. On an initialized database,
`init` exits 5 with `database is already initialized`.

Flags:

- `--if-not-exists`: succeed if the database is already initialized.

## checkpoint

```text
pbl checkpoint <dest>
```

Copies every collection and all metadata at one consistent point, including
earlier unsynced writes. Reads no stdin and writes no stdout. There are no
command flags; select the source with `-d` or `PBL_DB`.

```sh
pbl -d ./data.pbl checkpoint ./snapshot.pbl
pbl -d ./snapshot.pbl info
```

| Condition | Exit |
| --- | --- |
| `<dest>` exists, equals the source, or is inside it (after resolving symlinks and `..`) | 3, before the source opens |
| The source is missing or busy | 5 |
| The copy fails | 5; the partial destination is removed and existing parent directories are kept |

The copy is an independent database: later writes to either one do not change
the other. On the same filesystem, the copy shares disk blocks with the source
through hard links. Copy or archive it before you treat it as a backup on other
media. Keeping an old checkpoint can also keep disk space in use after the
source changes.

## put

```text
pbl put <collection> <key> <value> [--sync[=true|false]]
pbl put <collection> <key> --stdin [--sync[=true|false]]
```

Stores or replaces one value. With `--stdin`, all of stdin, newlines included,
is the value.

Flags:

- `--stdin`: read the value from stdin instead of the third argument.
- `--sync`: sync the data commit before returning (default `true`). See
  [durability](../cli.md#durability).

## get

```text
pbl get <collection> <key>
  [-o line|raw|kv|ndjson|keyed-ndjson]
  [--missing error|skip|null]
```

Reads one value. The default `line` output is the value plus LF.

Flags:

- `-o`: output format (default `line`). See
  [output formats](../cli.md#output-formats).
- `--missing`: `error` (default) exits 2, `skip` writes nothing, `null` writes a
  placeholder. See [missing keys](../cli.md#missing-keys).

## del

```text
pbl del <collection> <key> [--missing skip|error] [--sync[=true|false]]
```

Deletes one key. An absent key is success by default, so repeated deletes are
safe in scripts.

Flags:

- `--missing`: `skip` (default) succeeds if the key is absent; `error` exits 2.
- `--sync`: sync the data commit before returning (default `true`). See
  [durability](../cli.md#durability).

## drop

```text
pbl drop <collection> [--sync[=true|false]]
```

Deletes every record and the collection's metadata in one atomic step. Writes
no stdout. An absent collection is success. The database must exist, and other
collections are untouched. A later `put`, `import` or `apply` recreates the
collection empty.

Flags:

- `--sync`: sync the data commit before returning (default `true`). See
  [durability](../cli.md#durability).

`drop` does not free disk space at once. Run `pbl compact <collection>` to
reclaim it.

## compact

```text
pbl compact <collection>
```

Rewrites the collection's stored data to reclaim space after mass deletes or a
drop, and waits until done. Reads no stdin and writes no stdout. There are no
command flags; select the database with `-d` or `PBL_DB`.

```sh
pbl del-many users < stale-ids.txt
pbl compact users
```

- An absent or dropped collection succeeds and is not recreated.
- Other collections' data and all metadata are preserved.
- An invalid collection name exits 3. A missing or busy database, or a failed
  compaction, exits 5.
- Compaction needs temporary free disk space and holds the database until it
  finishes. How much space it frees depends on the data.
