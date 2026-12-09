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

## Data model

- One directory holds every collection.
- Keys are ordered bytes; values are opaque bytes.
- Formats such as `kv`, `line` and `ndjson` exist only at the edges.
- stdout is data; stderr is diagnostics.
- One process opens a database at a time.

The [CLI reference](docs/cli.md) holds the contracts:
[formats](docs/cli.md#formats), [durability](docs/cli.md#durability) and
[exit codes](docs/cli.md#exit-codes).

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
