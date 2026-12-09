# Stream commands

Each command reads stdin one record at a time and keeps input order.

## Input

`get-many`, `del-many` and `exists` share these input flags:

- `-i`: `line` (default) or `ndjson`. With `line`, each line is a key.
- `--key-field`: for `ndjson`, required. Repeat it for a compound key; dotted
  paths address nested fields.
- `--key-sep`: separator between compound key parts (default `:`).

See [input formats](../cli.md#input-formats) and
[text input rules](../cli.md#text-input-rules).

## get-many

```text
pbl get-many <collection>
  [-i line|ndjson] [--key-field <field>] [--key-sep <sep>]
  [-o line|raw|kv|ndjson|keyed-ndjson]
  [--missing skip|null|error]
```

Reads keys from stdin and writes their values in the same order.

```sh
printf 'u2\nnope\nu1\n' | pbl get-many names -o kv
```

```text
u2	Grace
u1	Ada
```

Flags:

- `-o`: output format (default `line`). A stored empty value prints an empty
  line. See [output formats](../cli.md#output-formats).
- `--missing`: `skip` (default), `null` or `error`. See
  [missing keys](../cli.md#missing-keys).

## del-many

```text
pbl del-many <collection>
  [-i line|ndjson] [--key-field <field>] [--key-sep <sep>]
  [--batch-size <n>] [--batch-bytes <size>]
  [--sync[=true|false]]
```

Reads keys from stdin and deletes them in batches. Absent keys are not an
error. Writes no stdout.

Flags:

- `--batch-size`, `--batch-bytes`: as for
  [import](import-apply.md#import).
- `--sync`: sync each batch (default `false`). See
  [durability](../cli.md#durability).

## exists

```text
pbl exists <collection>
  [-i line|ndjson] [--key-field <field>] [--key-sep <sep>]
  [--invert]
```

Writes each input line whose key is stored, in input order. The line is
written without its trailing CR and ends in LF.

Flags:

- `--invert`: write the lines whose keys are missing instead.

`exists` exits 0 even when nothing matches. For a check that fails on a missing
key, see [strict membership](../cli.md#missing-keys).

## join

```text
pbl join <collection> --on <field> --as <field>
  [--on <field> ...] [--key-sep <sep>]
  [--missing null|skip|error]
```

Reads NDJSON objects and attaches the stored JSON value for each one, in input
order.

```sh
printf '{"user_id":"u1"}\n' | pbl join users --on user_id --as user
```

Flags:

- `--on`: the input field that holds the key; a JSON string. Dotted paths
  address nested fields. Repeat it in the same order as import's
  `--key-field` flags for a compound key.
- `--as`: the top-level output field for the stored value. An existing field
  with that name is replaced.
- `--key-sep`: separator between compound key parts (default `:`).
- `--missing`: `null` (default) attaches `null`, `skip` drops the input object,
  `error` stops. See [missing keys](../cli.md#missing-keys).

Stored values must be valid JSON; any JSON value works, including scalars and
`null`. Numbers keep their precision, including integers above 2^53. An input
object without the `--on` field exits 4, even with `--missing skip`.
