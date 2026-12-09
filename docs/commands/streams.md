# Stream Commands

## get-many

```text
pbl get-many <collection>
  [--input-format line|ndjson]
  [--key-field <field>]
  [--key-sep <sep>]
  [--output-format line|raw|kv|ndjson|keyed-ndjson]
  [--missing skip|null|error]
```

Reads lookup keys from stdin and emits matching values in the same order. Missing
keys are skipped by default. With `--missing null`, missing keys emit a null
record; a present empty value in default `line` output emits an empty line.
`--input-format` (`-i`) defaults to `line`. `--output-format` (`-o`) defaults to
`line`: value bytes plus LF. `raw` concatenates values without separators; `kv`
emits `key<TAB>value` plus LF. `ndjson` emits JSON values plus LF, and
`keyed-ndjson` emits `{"_key":...,"_value":...}` plus LF. `--missing null` with
raw output is a usage error checked before opening the database.

NDJSON key fields must be strings. `get-many` joins repeated key fields with
the one-byte `--key-sep`, which defaults to `:`; compound key parts may not
contain the separator.

Behind the scenes: each input record is looked up independently. If a later
lookup fails after stdout has already been written, pbl exits with partial
failure code 6. See [exit codes](../cli.md#exit-codes) for signal termination.

## del-many

```text
pbl del-many <collection>
  [--input-format line|ndjson]
  [--key-field <field>]
  [--key-sep <sep>]
  [--batch-size <n>]
  [--batch-bytes <size>]
  [--sync[=true|false]]
```

Reads keys from stdin and deletes them in batches. Success writes no stdout.
`--batch-size` and `--batch-bytes` use the same limits and defaults as
[import](import-apply.md#import).
`--sync` defaults to `false`; set it to sync each data batch through the
write-ahead log. Use `--sync=false` to disable it; Boolean values require `=`.
Without `--sync`, deletes skip the write-ahead log; see
[durability](../cli.md#durability) for what a killed process keeps.

Behind the scenes: deletes are batched like import records. Missing keys are not
an error.

## exists

```text
pbl exists <collection>
  [--input-format line|ndjson]
  [--key-field <field>]
  [--key-sep <sep>]
  [--invert]
```

Filters stdin by key existence and emits matching input lines in order.
Lines are re-terminated with LF, including CRLF input and unterminated final lines.

Flags:

- `--invert`: emit missing records instead of existing records.

No matches still exit 0, with or without `--invert`. To check strict membership,
use `get-many --missing error` and discard stdout:

```sh
cat keys.txt | pbl get-many users --missing error > /dev/null
```

This stops at the first missing key and exits non-zero: 2, or 6 if output was
already written, even when stdout is discarded.

Behind the scenes: `exists` is a membership test against the selected collection;
it does not copy stored values into application memory.

`--input-format` (`-i`) defaults to `line` for `del-many` and `exists` as well.
Explicit `--key-field` and `--key-sep` require `--input-format ndjson` on these
stream commands. NDJSON input requires `--key-field`; repeat it for compound
keys, or use dotted paths for nested fields. The shared `--key-sep` default and
constraints are described under [formats](../cli.md#formats).

## join

```text
pbl join <collection> --on <field> --as <field>
  [--on <field> ...] [--key-sep <sep>]
  [--missing null|skip|error]
```

Attaches stored JSON values to NDJSON input objects, preserving input order.
`--on` names an input string field; dotted paths address nested fields. Repeat
`--on` in the same order as import's `--key-field` flags to build compound keys.
The one-byte `--key-sep` defaults to `:`; compound parts may not contain it.

`--as` names the top-level output field. An existing field with that name is
replaced. Stored values must be valid JSON, including scalars and null. Numbers
retain their precision, including integers larger than 2^53. Output is one JSON
object per line; member order is not guaranteed.

Missing keys attach `null` by default. `--missing skip` omits those input records;
`--missing error` fails at the first missing key, with exit 2 or exit 6 if output
has already begun.

Behind the scenes: each input object supplies a key for a point lookup, and the
stored JSON bytes are attached without decoding their numbers to floating point.
