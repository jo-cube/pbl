# Import And Apply

Database initialization and new-collection metadata are always durable before
any data is written, independently of `--sync`. Without `--sync`, writes skip
the write-ahead log; see [durability](../cli.md#durability) for what a killed
process keeps.

## import

```text
pbl import <collection> --input-format kv|line|ndjson|raw|frame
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

Imports records from stdin. Existing values are replaced by default.
Frame input restores the binary-safe put records emitted by `scan -o frame`,
merging them into the collection. Delete records are bad input (exit 4): use
`apply -i frame` for put/delete streams. Frame keys and values each have an
independent 64 MiB limit; empty values are accepted.

Explicit `--key-mode` requires line input; `--key` requires raw input; `--key-field`
and `--key-sep` require NDJSON input. Raw import rejects explicit `--batch-size`
and `--batch-bytes`. Default flag values do not trigger these usage errors.

Flags:

- `--input-format` (`-i`): required input format.
- `--key-mode`: for `line` input, use the line value (default `value`) or
  1-based line number as the key.
- `--key`: required key for `raw` import.
- `--key-field`: required for NDJSON input; repeat for compound keys. Dotted
  paths address nested fields.
- `--key-sep`: one-byte separator between compound key parts; parts may not
  contain it.
- `--batch-size`: maximum records per write batch (default `1000`).
- `--batch-bytes`: approximate bytes per write batch, accepting plain numbers,
  `K`, `KB`, `M`, or `MB` (default `4MB`).
- `--duplicates`: `replace` (default) keeps the last input value; `keep` preserves
  an existing stored value, otherwise the first input value; `error` exits 4 on
  an existing or repeated input key. These policies apply across batches and
  to frame and raw input. Raw `keep` can return without reading stdin if the key
  exists.
- `--emit-new`: write records whose keys are absent from the collection and
  from earlier records in this input, in input order. Default `false`.
- `--sync`: write each data commit through the write-ahead log and sync it
  (default `false`; see [durability](../cli.md#durability)). Use `--sync=true` or
  `--sync` to enable it, and `--sync=false` to disable it; values require `=`.

Behind the scenes: import initializes the database if needed, ensures collection
metadata exists, batches writes, and rejects empty user keys. NDJSON key fields
must be strings. If input fails after a batch commit, earlier batches remain
stored.

### Emit new records

With `--emit-new`, stdout contains only new records. Without it, import writes
no stdout. Under `keep`, duplicates are skipped; under `replace`, all records
are stored but only new keys are emitted. Under `error`, new records are emitted
until the first duplicate, which exits 4, or 6 if stdout has begun.

For `kv`, `line`, and `ndjson`, output is the selected input line plus LF, with
the same CR/LF trimming as `exists`. JSON whitespace and field order are
preserved. Frame records are written as put frames; raw output is all of stdin,
verbatim, with no LF added, if the key is new, and nothing otherwise.

Delivery is at-least-once: import writes each batch's new records and flushes
stdout before committing that batch. If a write or flush fails, the current
batch is not committed and the command stops. Bad input or an `error` duplicate
also discards the current batch. Earlier batches remain stored; records emitted
from an uncommitted batch can be emitted again on a rerun. Handled errors exit 6
once stdout has begun. Raw import follows the same write, flush, then store order
for its single record.

If downstream closes a pipe, such as with `| head`, a stdout write can terminate
pbl with SIGPIPE (status 141 in Bash and Zsh), with no pbl diagnostic. The batch
being emitted is not stored. Without `--sync`, earlier batches may also be lost
and emitted again on a rerun, as with a crash. See [exit codes](../cli.md#exit-codes).

Without `--sync`, the no-WAL bulk path makes committed data durable at the end
of the run. A crash can therefore cause more than the last batch to be emitted
again. Downstream must tolerate repeats. Flushing stdout does not acknowledge
that downstream has finished processing a record.

Stage through a file when later commands use the same database: one pbl process
holds a database at a time. See the [persistent set recipe](../usage.md#persistent-set).

## apply

```text
pbl apply <collection> --input-format kcat|frame
  [--batch-size <n>]
  [--batch-bytes <size>]
  [--bloom-filter --expected-key-count <count>]
  [--stats]
  [--sync[=true|false]]
```

Applies an ordered stream of puts and deletes. Success writes no stdout.
Keys and values are each limited to 64 MiB, independently.

Flags:

- `--input-format` (`-i`): required; `kcat` text records or binary-safe `frame` records.
- `--batch-size`, `--batch-bytes`: the same limits and defaults as
  [import](#import).
- `--bloom-filter`: skip deletes for keys definitely absent from the
  collection.
- `--expected-key-count`: expected number of distinct stored or incoming put keys;
  required with `--bloom-filter`. Counts accept plain numbers or decimal `K`,
  `M`, and `B` suffixes.
- `--stats`: after success, write ingest stats to stderr.
- `--sync`: write each data commit through the write-ahead log and sync it
  (default `false`; see [durability](../cli.md#durability)). Use `--sync=true` or
  `--sync` to enable it, and `--sync=false` to disable it; values require `=`.

Behind the scenes: `apply` materializes the latest state from an ordered stream.
It batches writes and deletes, then commits each batch to Pebble. If input fails
after a batch commit, earlier batches remain stored.

The optional Bloom filter first scans the collection's live keys without
copying values, then adds every incoming put. It never removes keys. A negative
lookup safely skips a delete; a false positive only writes an unnecessary
delete. Its probes stay within one 64-byte block. The filter uses about 1.375
bytes per expected key, rounded up to 64 bytes: `10M` needs about 13.75 MB and
`800M` about 1.1 GB. Size for the union of existing keys and distinct incoming
put keys, rather than the total record count. Repeated puts do not require
additional capacity. Underestimating the count reduces effectiveness but does
not change results. Deletes of previously added keys continue to pass the
filter even after those keys have been deleted from Pebble.
With `--stats`, `records` and `deletes` count accepted input operations after
filtering, before within-batch coalescing; filtered runs also report
`deletes_skipped`. The reported `duration` excludes database open, filter
construction and preload, and database close; use command wall time to measure
the complete operation. Batch limits and counts continue to describe these input
operations. Repeated keys within a batch may be reduced to their final operation.

Without `--sync`, bulk commands flush committed batches before closing, on
success and on errors after the first commit. With `--sync`, they flush a
remaining WAL tail larger than 4 MiB before closing, limiting replay work on the
next invocation.
