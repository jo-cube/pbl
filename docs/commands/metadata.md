# Metadata commands

`info` and `stats` write `text` for people by default; its fields may change.
Use `-o ndjson` in scripts.

## collections

```text
pbl collections [-o line|ndjson]
```

Lists collection names in byte order from pbl metadata. `line` (the default)
writes each name and LF; `ndjson` writes `{"name":"<name>"}` and LF.

## info

```text
pbl info [-o text|ndjson]
```

Shows the database path, storage format version, collection count and creation
time.

```text
$ pbl info
path: ./demo.pbl
storage_format_version: 1
collections: 1
created_at: 2026-01-02T03:04:05.123456Z

$ pbl info -o ndjson
{"path":"./demo.pbl","storage_format_version":1,"collection_count":1,"created_at":"2026-01-02T03:04:05.123456Z"}
```

The text field `collections` is `collection_count` in NDJSON.

## stats

```text
pbl stats [-o text|ndjson] [--raw]
```

Shows the database path and `disk_used`, the bytes the database uses on disk.

```text
$ pbl stats
path: ./demo.pbl
disk_used: 2651
```

`--raw` adds Pebble's own metrics: appended to text output, or as the `raw`
field in NDJSON. Their content follows the Pebble version and may change.
