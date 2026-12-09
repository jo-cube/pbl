# Storage format

This document describes storage format v1. Treat it as compatibility-sensitive.

`pbl` stores one Pebble database directory. Logical collections are encoded into
physical Pebble keys; values are stored unchanged.

## Keyspaces

```text
metadata: 0x00 <metadata-name>
data:     0x01 <collection-name-length-uvarint> <collection-name-bytes> 0x00 <user-key-bytes>
```

All physical key construction belongs in `internal/keyenc`.

## Metadata

Required records:

```text
0x00 "format-version" -> "1"
0x00 "created-at"     -> RFC3339Nano timestamp
```

Collection records:

```text
0x00 "collection/" <collection-name>
```

The value is a JSON object with two string fields:

```json
{"name":"users","created_at":"2026-01-02T03:04:05.123456Z"}
```

`name` repeats the collection name, and `created_at` is an RFC3339Nano UTC
timestamp of the first write that created the collection.

Collections are listed from these metadata records. Do not infer collection
names by scanning data keys; the encoded collection length affects ordering.

## Data keys

For collection `users` and user key `u1`, the physical key is:

```text
0x01 0x05 "users" 0x00 "u1"
```

Storage format v1 stores the collection name directly in each data key. This is
intentionally simple and keeps collection bounds self-contained; changing it
requires a format bump and migration plan.

Ordering inside a collection follows raw user-key byte order. This is what
makes prefix and half-open range selections efficient in either scan direction.

## Bounds

`collectionBase` is the data-key prefix shared by every key of one collection:

```text
collectionBase(c) = 0x01 uvarint(len(c)) c 0x00
```

`NextPrefix(p)` is the smallest key greater than every key that starts with `p`.

Whole collection scan:

```text
lower = collectionBase(collection)
upper = NextPrefix(collectionBase(collection))
```

Prefix scan:

```text
lower = collectionBase(collection) + userPrefix
upper = NextPrefix(collectionBase(collection) + userPrefix)
```

Range scan:

```text
lower = collectionBase(collection) + start
upper = collectionBase(collection) + end
```

Omitted range bounds use the corresponding collection bound. A prefix and range
intersect by taking the larger lower bound and smaller upper bound. Empty
intersections return no records. Reverse scans use the same bounds.

Range semantics are half-open:

```text
start <= key < end
```

## Versioning

The supported format version is `1`.

Open behavior:

- Missing metadata is initialized only by commands allowed to create the DB.
- A non-empty Pebble database without pbl format metadata is rejected.
- Missing or malformed required metadata is rejected.
- Future or older unsupported versions fail with storage exit code `5`.
- Physical key encoding must not change without a format bump and migration
  plan.

## Current limits

Collection names must be non-empty UTF-8 made of Unicode letters, Unicode
digits, `.`, `_` and `-`; see
[names, keys and limits](cli.md#names-keys-and-limits). `len(c)` above is the
name's length in bytes.

CLI point operations, imports, apply streams, and stream lookups reject empty
user keys. The physical encoding can represent them, but they are not accepted
user-facing input in v1.

`drop` deletes the full collection key range and its metadata record in one
atomic Pebble batch. It preserves database metadata and other collections. A
later write may recreate the collection; old records do not reappear.
