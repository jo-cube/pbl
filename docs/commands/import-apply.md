# Import and apply

Both commands write in batches and do not sync by default. See
[durability](../cli.md#durability) for what a crash keeps.

## import

```text
pbl import <collection> -i kv|line|ndjson|raw|frame
  [--key-mode value|line-number]
  [--key <key>]
  [--key-field <field>]
  [--key-sep <sep>]
  [--batch-size <n>]
  [--batch-bytes <size>]
  [--duplicates replace|keep|error]
  [--emit-new]
  [--sync[=true|false]]
```

Imports records from stdin into the collection. Writes no stdout unless
`--emit-new` is set. See [input formats](../cli.md#input-formats) for each
format's layout and the flags it allows.

```sh
printf 'u1\tAda\nu2\tGrace\n' | pbl import names -i kv
pbl import users -i ndjson --key-field id < users.ndjson
pbl import artifacts -i raw --key build.tar < build.tar
```

Flags:

- `-i`: required input format.
- `--key-mode`: for `line` input, the key is the line itself (`value`, the
  default) or its 1-based line number (`line-number`).
- `--key`: the key for `raw` input; required.
- `--key-field`: for `ndjson` input; required. Repeat it for a compound key.
- `--key-sep`: separator between compound key parts (default `:`).
- `--batch-size`: most records per batch (default `1000`).
- `--batch-bytes`: approximate bytes per batch (default `4MB`). Suffixes `K`,
  `KB`, `M` and `MB` are powers of 1024 and ignore case, so `64k` works; `1G`
  is rejected.
- `--duplicates`: what to do with a key that is already stored or appeared
  earlier in the input (default `replace`). See [duplicates](#duplicates).
- `--emit-new`: write records with new keys to stdout. See
  [emit new records](#emit-new-records).
- `--sync`: sync each batch (default `false`).

### Duplicates

| Policy | Stored key or earlier input key |
| --- | --- |
| `replace` | The later value wins. |
| `keep` | The first value stays: a stored value, or else the first input value. |
| `error` | Exit 4 at the first repeat. |

Policies hold across batches and for every input format. With `keep`, raw
import of a stored key returns without reading stdin.

### Emit new records

With `--emit-new`, import writes each record whose key is neither stored nor
seen earlier in the input, in input order.

| Input | Written for each new record |
| --- | --- |
| kv, line, ndjson | the input line, without its CR, plus LF; JSON is not reformatted |
| frame | the put record |
| raw | all of stdin, verbatim with no LF added, if the key is new; otherwise nothing |

Every duplicate policy works with it. Under `keep`, repeats are skipped. Under
`replace`, every record is stored but only new keys are written. Under `error`,
new records are written until the first repeat, which exits 4, or 6 once output
has begun.

Delivery is at-least-once:

- Each batch's new records are written and stdout is flushed before the batch
  is stored. If anything fails, that batch is not stored; earlier batches are.
- A rerun writes the records of an unstored batch again. Without `--sync`, a
  crash can lose earlier batches too, and a rerun writes them again.
- A flush means only that the bytes left pbl, not that downstream processed
  them. If SIGPIPE kills pbl, the batch being written is not stored.

To use the output safely, see the [persistent set recipe](../usage.md#persistent-set).

## apply

```text
pbl apply <collection> -i kcat|frame
  [--batch-size <n>]
  [--batch-bytes <size>]
  [--bloom-filter --expected-key-count <count>]
  [--stats]
  [--sync[=true|false]]
```

Applies an ordered stream of puts and deletes, so the collection ends with the
latest value for each key. Writes no stdout. See
[kcat and frame](../cli.md#input-formats) for the record layouts.

```sh
printf 'u1\t3\tAda\nu2\t-1\t\n' | pbl apply names -i kcat
pbl scan names
```

```text
u1	Ada
```

Flags:

- `-i`: required input format, `kcat` or `frame`.
- `--batch-size`, `--batch-bytes`: as for [import](#import).
- `--bloom-filter`: skip deletes for keys that are certainly absent. See
  [Bloom filter](#bloom-filter).
- `--expected-key-count`: required with `--bloom-filter`. Suffixes `K`, `M` and
  `B` are powers of 1000.
- `--stats`: after success, write one summary line to stderr.
- `--sync`: sync each batch (default `false`).

### Bloom filter

With `--bloom-filter`, apply first reads every key in the collection, then
reads stdin. A delete is skipped when its key was neither in the collection at
the start nor put earlier in the stream. Results are the same with or without
the filter; only the number of deletes written changes.

- **Size:** set `--expected-key-count` to the existing keys plus the distinct
  keys the stream puts. Repeated puts of one key count once. The filter uses
  about 1.4 bytes per key: `10M` takes about 14 MB, `800M` about 1.1 GB.
- **Underestimating** only lets more deletes through; results do not change.
- **Cost:** reading a large collection's keys first can cost more than a short
  stream saves.

### Stats

`--stats` writes one line to stderr after success, for example:

```text
pbl: applied records=2 puts=1 deletes=1 batches=1 bytes=16 duration=1ms
```

With `--bloom-filter`, `deletes_skipped=N` counts the deletes the filter
skipped, and `records` and `deletes` count only what was applied. `duration`
covers reading and writing records, not opening or closing the database or
building the filter. `--quiet` hides the line. It is for people, and its fields may change.
