# Ordered reads

## scan

```text
pbl scan <collection>
  [--prefix <prefix>] [--start <start>] [--end <end>]
  [--reverse] [--limit <n>]
  [-o kv|line|keys|raw|ndjson|keyed-ndjson|frame]
```

Writes records in raw key-byte order, ascending by default.

```sh
pbl scan users -o keyed-ndjson
```

```text
{"_key":"u1","_value":{"id":"u1","name":"Ada"}}
{"_key":"u2","_value":{"id":"u2","name":"Grace"}}
```

Selection flags combine; a key must match all of them:

- `--prefix`: keys that begin with these bytes. An empty prefix matches all.
- `--start`: inclusive lower bound on the whole key.
- `--end`: exclusive upper bound on the whole key. `--end ''` selects nothing.
- Leave out either bound to leave that side open.
- Equal bounds, or a prefix outside the range, select nothing. A start greater
  than the end exits 3.

Other flags:

- `--reverse`: descending key order over the same selection.
- `--limit`: stop after this many records in the chosen direction; `0` (the
  default) means no limit. Reading stops at the limit, so
  `--reverse --limit 10` reads only ten records.
- `-o`: output format (default `kv`). See
  [output formats](../cli.md#output-formats); use `frame` for arbitrary bytes.
  `-o keys` does not read values.

An absent collection writes nothing; the database must exist.

## count

```text
pbl count <collection> [--prefix <prefix>] [--start <start>] [--end <end>]
```

Prints the exact number of matching keys and LF, with the same selection rules
as `scan`. An empty or absent collection prints `0`; the database must exist.
Keys that contain LF count once. `count` reads keys only, so its time grows
with the number of matching keys; there is no stored counter.

## Examples

```sh
# The latest ten events for one user, with sortable timestamps in the keys.
pbl scan events --prefix 'u123:' --reverse --limit 10 -o ndjson

# Events for one user from January onward.
pbl scan events --prefix 'u123:' --start 'u123:2026-01-01'

# Count events before February.
pbl count events --prefix 'u123:' --end 'u123:2026-02-01'

# Lossless export and restore, including binary keys and values.
pbl scan artifacts -o frame > artifacts.frame
pbl import restored -i frame < artifacts.frame
```
