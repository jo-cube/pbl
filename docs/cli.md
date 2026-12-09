# CLI reference

This page is the contract for scripts. Each shared rule is stated here once;
the [command manuals](commands/README.md) cover each command's own flags.

```text
pbl [global flags] <command> [command flags] [args]
```

stdout is data and stderr is diagnostics. `pbl --help` lists commands by task.
`pbl <command> --help`, or `pbl help <command>`, shows input, output, flags and
examples. Requested help goes to stdout. An unknown command or help topic is a
usage error (exit 3) reported on stderr.

## Global flags

```text
-d, --db <path>   database directory
    --quiet       write nothing to stderr
-h, --help        print help
-v, --version     print version
```

`--quiet` suppresses every stderr line: error messages, diagnostics and
`apply --stats`. Exit codes are unchanged.

## Database path

pbl uses the first of these that is set:

1. `-d` / `--db`
2. `PBL_DB`
3. `.pbl` in the current directory

`init`, `put`, `import` and `apply` create the database if needed. Every other
command requires an existing database and exits 5 without one.

A write command also initializes a directory holding an empty Pebble database
without pbl metadata. A non-empty Pebble database without pbl metadata is
rejected with exit 5.

## Database access

One pbl process opens a database at a time, readers included. A second process
exits 5 with a message that the database is busy. To chain commands on one
database, stage the data through a file; see
[pipelines on one database](usage.md#pipelines-on-one-database).

## Names, keys and limits

- **Collection names** are non-empty UTF-8 made of Unicode letters, Unicode
  digits, `.`, `_` and `-`. For example, `café` and `user-v2` are valid; `a/b`
  and `a b` exit 3.
- **Keys** are non-empty bytes. An empty key is bad input (exit 4) in a stream
  and bad usage (exit 3) as an argument.
- **Key order** is raw byte order. Scans run ascending unless `--reverse` is
  set.
- **Compound keys:** repeated `--key-field` (or `join --on`) values are joined
  with `--key-sep`, default `:`. With more than one field, the separator must be
  one byte, and a key part that contains it is bad input (exit 4). Choose
  another separator if the data contains `:`.
- **Size limit:** a text input line, a raw value, and each key and each value
  in kcat or frame input may be at most 64 MiB. Larger input exits 4.

## Formats

Formats exist only at the edges. Stored values are opaque bytes.

`-i` (`--input-format`) selects the stdin format and `-o` (`--output-format`)
selects the stdout format. An unknown format exits 3 and lists the choices.
`import` and `apply` require `-i`. `get-many`, `del-many` and `exists` read
`line` by default. `join` always reads and writes NDJSON.

Flags that belong to one input format exit 3 when set with another: `--key-mode`
needs `line`, `--key` needs `raw`, `--key-field` and `--key-sep` need `ndjson`,
and raw import rejects `--batch-size` and `--batch-bytes`. Default values never
trigger this.

### Input formats

| Format | One record is | Used by |
| --- | --- | --- |
| `line` | one line; the line is the key (and, for import, the value) | import, get-many, del-many, exists |
| `kv` | `<key> TAB <value> LF`, split at the first TAB | import |
| `ndjson` | one JSON object per line; the key comes from `--key-field` | import, get-many, del-many, exists, join |
| `raw` | all of stdin, stored under `--key` | import |
| `kcat` | `<key> TAB <len> TAB <payload> LF` | apply |
| `frame` | a binary-safe put or delete header and body | import (puts only), apply |

NDJSON key fields must be JSON strings; a number exits 4, so quote numeric IDs.
Dotted paths such as `user.id` address nested fields.

**kcat** is the output of `kcat` (the Kafka command-line consumer) with
`-f '%k\t%S\t%s\n'`:

```text
<key> TAB <len> TAB <payload> LF
```

- `<key>` is every byte up to the first TAB. It is non-empty and may contain LF.
- `<len>` is a decimal byte count. `-1` deletes the key; `0` stores an empty value.
- `<payload>` is exactly `<len>` bytes and may contain TAB or LF. A delete has
  no payload.
- The final LF of the stream is optional.

**frame** is pbl's binary-safe format. Lengths are decimal ASCII; the body
follows the header's LF with no separator after it:

```text
P SP <klen> SP <vlen> LF <key bytes><value bytes>    put
D SP <klen> LF <key bytes>                           delete
```

For example, `printf 'P 2 3\nu1AdaD 2\nu2'` puts `u1`=`Ada` and deletes `u2`.
`scan -o frame` writes put records; `import -i frame` accepts only puts and
exits 4 on a delete. Use `apply -i frame` for put and delete streams.

### Text input rules

These apply to `line`, `kv` and `ndjson` input:

- A record ends at LF. The final line may lack one.
- One trailing CR is removed from each line, so CRLF input works. `a\r\r\n`
  becomes `a\r`.
- An empty line is bad input (exit 4). For `line` input it is an empty key.
- Commands that reprint input lines (`exists`, `import --emit-new`) write the
  line without its CR, followed by LF.

### Output formats

| Format | Bytes per record |
| --- | --- |
| `line` | value LF |
| `raw` | value only, with nothing added; several values run together |
| `kv` | key TAB value LF |
| `keys` | key LF |
| `ndjson` | the value, validated as JSON, LF |
| `keyed-ndjson` | `{"_key":<key>,"_value":<value>}` LF |
| `frame` | a put record, as above |
| `text` | `field: value` lines for people |

| Commands | Output formats | Default |
| --- | --- | --- |
| get, get-many | line, raw, kv, ndjson, keyed-ndjson | line |
| scan | kv, line, keys, raw, ndjson, keyed-ndjson, frame | kv |
| collections | line, ndjson | line |
| info, stats | text, ndjson | text |

`line`, `kv` and `keys` do not escape TAB or LF inside keys and values. Use
`frame` for arbitrary bytes.

`ndjson` and `keyed-ndjson` exit 4 if a stored value is not valid JSON.
Numbers keep their precision. Whitespace may be compacted, characters may be
escaped, and object member order is not part of the contract.

`keyed-ndjson` writes `_key` as a JSON string. Bytes that are not valid UTF-8
become U+FFFD, so the key cannot be recovered; use `frame` for binary keys.

The `text` output of `info` and `stats` is for people; its fields may change.
Use `-o ndjson` in scripts.

## Missing keys

| Command | `--missing` choices | Default |
| --- | --- | --- |
| get | error, skip, null | error |
| get-many | skip, null, error | skip |
| join | null, skip, error | null |
| del | skip, error | skip |
| del-many | (always skips) | |
| exists | (filter; see below) | |

- `error` exits 2 at the first missing key, or 6 if output has begun.
- `skip` writes nothing for the key.
- `null` writes a placeholder record. `join` attaches JSON `null`.

| Output format | `--missing null` writes |
| --- | --- |
| line, ndjson | `null` LF |
| kv | `<key> TAB null` LF |
| keyed-ndjson | `{"_key":"<key>","_value":null}` LF |
| raw | not allowed: exit 3 before the database opens |

A stored value `null` prints the same bytes. When a stored value could be
`null`, use `-o kv` or `-o keyed-ndjson` with `--missing skip`: each record
names its key, so a key without a record is missing.

`exists` filters its input and exits 0 even when nothing matches, with or
without `--invert`. For strict membership, discard the values of
`get-many --missing error`; it exits 2, or 6 once output has begun, even when
stdout is `/dev/null`:

```sh
pbl get-many users --missing error < ids.txt > /dev/null
```

## Exit codes

```text
0 success
1 runtime error
2 not found / no required match
3 bad usage
4 bad input data
5 storage / open / lock error
6 partial failure after stdout began
```

Once any byte has reached stdout, every failure exits 6. The diagnostic still
names the cause and ends with `; stdout is incomplete`. If writing stdout also
fails, `; writing stdout: <error>` is appended to the first error. A stdout
failure alone exits 1, or 6 after output.

A process killed by a signal has no pbl exit code. When downstream closes a
pipe early, for example `| head`, the next write can kill pbl with SIGPIPE (the
signal sent on writing to a closed pipe). Bash and Zsh report status 141, and
pbl prints no diagnostic. `set -o pipefail` makes the pipeline report it.

## Durability

A **data commit** is one single-key write, one drop, or one batch of a bulk
command. `--sync` makes each data commit durable before pbl continues. pbl
always makes database initialization and new-collection metadata durable before
any data, whatever `--sync` says.

| Commands | Default | If killed or the machine stops mid-run | After pbl returns |
| --- | --- | --- | --- |
| put, del, drop | `--sync` | the write is either durable or absent | durable |
| import, apply, del-many | no sync | a prefix of the committed batches survives, possibly none | committed batches are durable; a failed flush exits 5 |
| import, apply, del-many with `--sync` | sync each batch | every committed batch survives | durable |

- Bulk commands commit as they go. An error stops the command, and batches
  committed before it stay stored. The error message says how many.
- `--sync` takes its value after `=`: `--sync=false`. A bare `false` is read as
  an extra argument (exit 3).
- "After pbl returns" covers success and handled errors. A signal, SIGPIPE
  included, skips the final flush; treat it like a kill.
- `put`, `del` or `drop` with `--sync=false` writes to the log without a sync.
  A machine stop can lose the write. Until a later write command flushes it,
  every read replays it from the log.

To build a new database all or nothing, import into a temporary path and rename
it on success. Neither path may exist beforehand. After a failure, delete
`new.tmp` before retrying; otherwise the next run merges into it.

```sh
test ! -e new.tmp && test ! -e new &&
  pbl -d new.tmp import users -i kv < users.tsv && mv new.tmp new
```

## Command map

| Task | Commands | Manual |
| --- | --- | --- |
| Records | `put`, `get`, `del` | [core](commands/core.md) |
| Ordered reads | `scan`, `count` | [ordered reads](commands/ordered-reads.md) |
| Bulk writes | `import`, `apply` | [import and apply](commands/import-apply.md) |
| Streams | `get-many`, `del-many`, `exists`, `join` | [streams](commands/streams.md) |
| Database | `init`, `checkpoint`, `drop`, `compact` | [core](commands/core.md) |
| Metadata | `collections`, `info`, `stats` | [metadata](commands/metadata.md) |

```text
pbl put <collection> <key> <value>|--stdin
pbl get <collection> <key>
pbl del <collection> <key>
pbl scan <collection> [--prefix <p>] [--start <s>] [--end <e>] [--reverse] [--limit <n>]
pbl count <collection> [--prefix <p>] [--start <s>] [--end <e>]
pbl import <collection> -i kv|line|ndjson|raw|frame
pbl apply <collection> -i kcat|frame
pbl get-many <collection>
pbl del-many <collection>
pbl exists <collection>
pbl join <collection> --on <field> --as <field>
pbl init
pbl checkpoint <dest>
pbl drop <collection>
pbl compact <collection>
pbl collections
pbl info
pbl stats
```
