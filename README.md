# pbl

`pbl` is a local ordered key-value CLI backed by Pebble. It gives shell scripts a
persistent lookup table, set, cache or sorted index without running a server.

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
curl -fsSL https://raw.githubusercontent.com/jo-cube/pbl/main/scripts/install.sh | VERSION=v0.9.0 sh
```

Release archives are verified with SHA-256 checksums. Published platforms:

- `linux/amd64`
- `linux/arm64`
- `darwin/arm64`

Other platforms can build from source with Go.

## Quickstart

```sh
export PBL_DB=./demo.pbl
printf 'u1\tAda\nu2\tGrace\n' | pbl import names -i kv
pbl get names u1
```

```text
Ada
```

Look up many keys in input order; missing keys are skipped:

```sh
printf 'u2\nnope\nu1\n' | pbl get-many names
```

```text
Grace
Ada
```

Keep only input keys that are not stored:

```sh
printf 'u1\nu3\n' | pbl exists names --invert
```

```text
u3
```

Scan the collection in key order:

```sh
pbl scan names
```

```text
u1	Ada
u2	Grace
```

The [usage guide](docs/usage.md) has recipes for sets, joins, ordered keys and
compacted streams.

## What it is for

Use `pbl` when a shell workflow needs local state between steps:

- load IDs once, then filter future streams by membership;
- keep a small lookup table for enrichment;
- materialize a compacted stream into the latest value for each key;
- scan compound keys in byte order by prefix or half-open range;
- keep a local cache or artifact map by key.

It is deliberately not a database shell. There is no SQL, daemon, network
service, secondary index or query planner. The shape is closer to `sort`,
`join` and `grep`: plain commands, stable exit codes, and stdout that pipes to
the next tool.

## Data model

- One directory holds every collection.
- Keys are ordered bytes; values are opaque bytes.
- Formats such as `kv`, `line` and `ndjson` exist only at the edges.
- stdout is data; stderr is diagnostics.
- One process opens a database at a time.

The [CLI reference](docs/cli.md) holds the contracts:
[formats](docs/cli.md#formats), [durability](docs/cli.md#durability) and
[exit codes](docs/cli.md#exit-codes).

## Docs

- [Usage guide](docs/usage.md): workflows with examples.
- [CLI reference](docs/cli.md): formats, names and limits, missing keys, exit
  codes, durability and the command map.
- [Command manuals](docs/commands/README.md): every command's flags and
  examples.
- [Storage format](docs/storage-format.md): the physical key layout of storage
  format v1.
- [Development](docs/development.md): build, test and check; for contributors.
- [Performance notes](docs/performance-notes.md): engine design and
  measurements; for contributors.

Run `pbl --help` for commands by task and `pbl <command> --help` for a
command's flags and examples.
