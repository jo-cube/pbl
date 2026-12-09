# Development

How to build, test and check `pbl`. It is intentionally a small Go CLI with
direct packages rather than an internal framework. For engine design and
measurements, see the [performance notes](performance-notes.md).

## Package shape

```text
cmd/pbl                  binary entrypoint
internal/app             Cobra command tree, IO wiring, formatting, exit codes
internal/app/commands_*  command families
internal/buildinfo       version hook
internal/codec           raw, line, KV, NDJSON, frame, and kcat edge codecs
internal/keyenc          physical Pebble key encoding and bounds
internal/store           Pebble-backed collection operations
tests/cli                functional use-case tests
tests/perf               opt-in volume and benchmark checks
scripts/install.sh       checksum-verifying release installer
scripts/ramdisk.sh       temporary RAM disk for builds and checks
.github/workflows        CI and release packaging
Makefile                 local build, test, run, install shortcuts
```

`internal/keyenc` is the only package that should construct physical Pebble
keys.

## Design principles

- Keep stdout clean; it is data.
- Keep stderr for errors and diagnostics.
- Stream stdin/stdout workflows with bounded memory.
- Batch imports and deletes.
- Ensure collection metadata before committing batched puts.
- Use one bounded Pebble iterator for prefix/range reads, in either direction.
- Count and key-only scans skip value fetches. Keep counts exact without counters.
- Drop collection data and metadata atomically using a range deletion.
- Treat slices passed to streaming callbacks as views; copy only when retaining
  them after the callback returns.
- Keep values opaque in storage.
- Add flags only when behavior is worth documenting and testing.

## Normal checks

```sh
make test
go vet ./...
go mod tidy -diff
```

### Checks on a RAM disk

Run a command with its temporary files and Go build directory in RAM:

```sh
scripts/ramdisk.sh -- go test -p 2 ./...
```

On macOS this creates and removes a private APFS RAM disk (1024 MiB by default;
use `-s <MiB>` before `--` for 1–4096 MiB). On Linux it uses a fresh directory
under `/dev/shm`, sharing its capacity. The command's exit status is preserved.
The script reports device bytes written and space still used to stderr; cumulative
writes are unavailable on Linux. The Go build cache stays in its usual location.

## Optional code navigation

When a local `.codegraph/` index is present, `codegraph explore` can navigate
symbols and call paths before raw source searches. The index is generated,
git-ignored, and optional; creating it is a developer decision.

## Local workflow

Quick CLI checks:

```sh
make run ARGS='--help'
make run ARGS='--version'
```

Build into `./bin`:

```sh
make build
```

Install from source into `~/.local/bin`:

```sh
make install
```

## Functional tests

The tests in `tests/cli` double as executable examples. They cover the main
workflows:

- KV import and scans with prefix/range selection.
- Compacted put/delete stream apply.
- Persistent set membership with `exists`.
- NDJSON import and `join`.
- Compound key prefix scans and joins.
- `get-many` and `del-many`.

Contract tests in `internal/app` and `internal/store` cover initialization and
ownership, exit codes, output failures, duplicate policies, partial bulk writes,
metadata, binary-safe frame restore, bounded scans in both directions, exact
counts, collection drop/recreate, read-only opens, checkpoint isolation,
collection compaction, and emit-before-commit delivery.

Help output is compared byte for byte with `internal/app/testdata/help/`.
After an intentional help edit, refresh the root and command pages with:

```sh
scripts/ramdisk.sh -- go test -p 2 ./internal/app/ -run '^TestHelpGolden$' -update
```

The same test checks `--help` and `help <command>` under different terminal and
database environment settings, and enforces the help page line limits and an
80-column width.

Keep these tests readable; they are a reference for future docs.

User docs: [README](../README.md) for the quickstart, [usage.md](usage.md) for
workflows and [cli.md](cli.md) for contracts. State each contract once in
cli.md and link to it.

## Performance checks

Volume and benchmark checks are opt-in. The quickest smoke run is:

```sh
go test ./tests/perf -run '^$' -bench . -benchtime=1x
```

See [benchmarks](performance-notes.md#benchmarks) for the full set and what
each one measures.

## Release packaging

GitHub Actions builds and publishes release artifacts:

- CI runs `make test` and `make build` on pushes to `main` and pull requests.
- CI also runs `go vet ./...` and `go mod tidy -diff`.
- CI cross-builds `pbl` for `linux/amd64`, `linux/arm64`, and `darwin/arm64`.
- Pushing a `v*` tag publishes tarball release assets named
  `pbl_<goos>_<goarch>.tar.gz`.
- Release jobs also publish `.sha256` files, and `scripts/install.sh` verifies
  them before installing.

## Boundaries

Do not add these without a concrete product decision:

- SQL or a general query language.
- Arbitrary predicates or aggregations.
- Secondary indexes.
- Server, daemon, or remote mode.
- Stored collection to stored collection joins.
- RocksDB file compatibility.
- Shell completion or progress UI.
- Complex Pebble tuning.
