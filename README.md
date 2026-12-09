# pbl

`pbl` is a local ordered key-value CLI backed by Pebble. It gives shell scripts a
persistent lookup table, set, cache, or sorted index without running a server.

```sh
pbl --db ./data.pbl import users --input-format kv < users.tsv
pbl --db ./data.pbl get users u1
cat ids.txt | pbl --db ./data.pbl get-many users
```

Values are stored as bytes. Formats such as `kv`, `line`, `raw`, and `ndjson`
are only import/export conventions at the CLI edge.

## What It Is For

Use `pbl` when a shell workflow needs local state between steps:

- load IDs once, then filter future streams by membership;
- keep a small lookup table for enrichment;
- materialize a compacted stream into the latest value for each key;
- scan compound keys in byte order by prefix or half-open range;
- keep a local cache or artifact map by key.

It is deliberately not a database shell. There is no SQL, daemon, network
service, secondary index system, or query planner. The shape is closer to
`sort`, `join`, `grep`, and `sqlite` habits: plain commands, stable exit codes,
and stdout that can be piped to the next tool.

## Install

Install the latest release to `~/.local/bin`:

```sh
curl -fsSL https://raw.githubusercontent.com/jo-cube/pbl/main/scripts/install.sh | sh
```

Install to a custom directory:

```sh
curl -fsSL https://raw.githubusercontent.com/jo-cube/pbl/main/scripts/install.sh | sh -s -- "$HOME/bin"
```

Install a specific version:

```sh
curl -fsSL https://raw.githubusercontent.com/jo-cube/pbl/main/scripts/install.sh | VERSION=v0.1.0 sh
```

Release archives are verified with SHA-256 checksums. Published platforms:

- `linux/amd64`
- `linux/arm64`
- `darwin/arm64`

Other platforms can build from source with Go.

## Quick Use

Pick a database directory with `--db` or `PBL_DB`. If neither is set, `pbl` uses
`.pbl` in the current directory.

```sh
pbl --db ./local.pbl init
export PBL_DB=./local.pbl
pbl collections
```

Common jobs:

```sh
# Import tab-separated key/value rows.
printf 'u2\tGrace\nu1\tAda\n' | pbl import names --input-format kv

# Read one value.
pbl get names u1

# Read many keys in input order.
printf 'u2\nmissing\nu1\n' | pbl get-many names

# Use a stored collection as a persistent set.
cat blocked_ids.txt | pbl import blocked --input-format line --key-mode value
cat incoming_ids.txt | pbl exists blocked
cat incoming_ids.txt | pbl import seen -i line --duplicates keep --emit-new

# Join NDJSON events with stored JSON objects.
cat users.ndjson | pbl import users --input-format ndjson --key-field id
cat events.ndjson | pbl join users --on user_id --as user
```

`exists` filters input and exits 0 when nothing matches. For strict membership,
use `get-many --missing error` with stdout discarded; a missing key exits 2, or
6 if output was already written. `del` skips absent keys by default; use
`--missing error` to require a present key.

## Data Model

One Pebble directory stores all collections. A collection is a named logical
keyspace. Keys are ordered bytes; values are opaque bytes.

Use `--input-format` (`-i`) for input and `--output-format` (`-o`) for output.
`get` and `get-many` default to `line` (value plus LF); `scan` defaults to `kv`.
Raw output adds no bytes, so several values concatenate. `keys` emits scan keys
plus LF; `keyed-ndjson` wraps each JSON value with `_key` and `_value`.

Import replaces duplicate keys by default. Use `--duplicates keep` to preserve
a stored value or first input occurrence, or `--duplicates error` to reject
existing or repeated keys with exit 4.

The CLI formats are edge formats:

- `kv`: one `key<TAB>value` record per line.
- `line`: one line per record, often useful for persistent sets.
- `raw`: one stdin payload stored under `--key`.
- `ndjson`: one JSON object per line, keyed by one or more fields.
- `frame`: binary-safe key/value records for lossless export and restore.

NDJSON key fields must be strings. Compound key parts may not contain
the one-byte `--key-sep`, which defaults to `:`. Text input records, raw values,
and each key/value in `frame` or `kcat` records are limited to 64 MiB.

Scans are ordered by raw key bytes, ascending by default. `--reverse` reads
from the high end of the selected index. Range bounds are half-open:

```text
start <= key < end
```

Stream commands preserve input order. Diagnostics go to stderr; stdout is data.

`put`, `del`, and `drop` sync data commits by default; `import`, `apply`, and
`del-many` default to no data-commit sync. Use `--sync` to enable it or
`--sync=false` to disable it. Boolean values require `=`. Without `--sync`, bulk
commands skip the write-ahead log and flush before exiting; a killed process keeps
a prefix of the input (see [durability](docs/cli.md#durability)). Database
initialization and new-collection metadata are always durable before data.

## Command Map

Run `pbl --help` to choose a command by task: records, ordered reads, streams,
or collections and database. Use `pbl <command> --help` for input/output,
flags, and pasteable examples. See the [CLI command map](docs/cli.md#command-map)
for all invocations and links to detailed command manuals.

## Docs

- [Usage guide](docs/usage.md): practical workflows with examples.
- [CLI reference](docs/cli.md): global flags, formats, exit codes, and command
  map.
- [Command manual](docs/commands/README.md): per-command flags, parameters, and
  behind-the-scenes behavior.
- [Emit new records](docs/commands/import-apply.md#emit-new-records): record and
  select new keys in one pass.
- [Checkpoint](docs/commands/core.md#checkpoint) and
  [compact](docs/commands/core.md#compact): copy a database or reclaim space.
- [Storage format](docs/storage-format.md): compatibility-sensitive physical key
  layout.
- [Development notes](docs/development.md): package shape, checks, and project
  boundaries.

## Development

```sh
make test
go vet ./...
go mod tidy -diff
```
