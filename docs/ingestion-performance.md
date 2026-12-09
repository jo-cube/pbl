# Ingestion performance notes

These notes describe the retained ingestion design and relative results from
warm synthetic workloads. They do not establish production Kafka throughput or
cold-storage performance.

## Retained design

Bulk ingestion uses ordinary Pebble batches and the existing ordered decoders:

- 16 MiB steady-state memtables reduce flush frequency. Pebble's small initial
  allocation remains; larger/recycled WAL files and queued memtables cost space.
- A fixed 128-key sample enables coalescing when at least 16 sampled operations
  repeat keys. A stable sort retains the last put/delete per full physical key
  within the atomic batch. Input operation counts and byte limits still determine
  commits. Scratch buffers are cleared and pooled only up to 4,096 entries.
- Without `--sync`, import, apply, and del-many open Pebble with the WAL
  disabled. New metadata is flushed before input is read, and committed batches are
  flushed before a normal return, including handled input errors. Compared with
  writing the WAL, this writes fewer bytes and uses less CPU and peak memory in
  new-database imports and applies to existing collections. Compressible values
  benefit more than random values. A killed process can keep a shorter prefix
  than the batches already committed in memory. SIGPIPE also bypasses the final
  flush; see [durability](cli.md#durability).
- With `--sync`, the commands write and sync the WAL per batch as before, and a
  successful command flushes WAL tails above 4 MiB before close, bounding
  next-command replay. Smaller tails avoid this extra IO.
- Failure paths retain earlier committed batches and discard pending operations.
  A flush error after another error is appended to it; that error keeps its exit
  code.
- The optional application delete Bloom filter uses eleven bits per expected key,
  rounded to 64-byte blocks, one seeded 64-bit hash, six local multiplicative
  probes, and a fixed one-bit reduction. It allocates no memory per operation.

The filter covers initially live keys and every incoming put, including pending
puts. It never clears bits. Repeated puts need no additional capacity; deletes
of formerly live keys remain positive until a subsequent invocation rebuilds
from recovered live state. Underestimation raises false positives, not false
negatives. No per-delete database lookup or persistent filter state is added.

Storage format v1, metadata, opaque values, and input ordering are unchanged.
Pebble's separate SST filters, Snappy compression, and compaction settings are
unchanged. Coalescing is valid because this batch wrapper only accepts puts and
point deletes, and intermediate operations within an atomic batch are not
separately visible.

## Ingestion measurements

The memtable, sampled coalescing, and final-tail-flush comparison used the
original application Bloom filter on both sides. These results concern the WAL
path; unsynced bulk commands now skip the WAL. Keep this comparison separate
from the filter comparison below rather than multiplying their gains.

Shuffled unique keys, broad churn, and hot-key workloads used less CPU and
allocated fewer bytes. An already-filtered delete-heavy stream changed less.
A direct-store comparison including flush, full compaction, and close also
wrote fewer table bytes while preserving the same live data.

Larger memtables can leave more memory and compaction work queued at the producer
boundary. On the WAL path, recycled log files can make a closed directory larger
even when total table writes fall. Final live data and cumulative writes measure
different things.

Flushing a large WAL tail before close reduces replay work on the next command.
Complete workflow times were too variable to establish a separate gain from that
flush alone. Warm settled reads showed no material regression; cold-read latency
was not established. Unsynced bulk commands instead flush committed memtables
on handled exits because there is no data WAL to replay.

## Bloom measurements

The blocked application filter was compared with a filter using global probes,
with the same ingestion design on both sides. In a large stream dominated by
never-added deletes, blocked probes reduced CPU and improved throughput. Final
counts and digests matched, with similar final live data. Fresh-process scans
and mixed lookups showed no measurable read regression.

The retained filter uses more bitset memory. Accuracy improved at nominal
capacity but was worse when underfilled: local probes increase occupancy
variation between blocks, so lower global occupancy does not guarantee fewer
false positives. Construction and absent lookups used less CPU; both designs
avoided per-operation allocations.

## Mixed-workload regressions

Better filter accuracy does not guarantee fewer table writes. In mixed workloads,
fewer accepted deletes sometimes changed table boundaries enough to trigger
larger compactions. A trace crossed the pinned
[Pebble density picker's](https://github.com/cockroachdb/pebble/blob/v2.1.6/compaction_picker.go)
exclusion boundary. Disabling that picker in a diagnostic comparison removed the
increase, but changing engine policy can leave tombstones that hurt reads and
is not part of the implementation.

Replaying the same accepted stream and batches at different rates also changed
table writes. Randomizing put order reversed one small write regression; longer
runs had overlapping ranges, so they did not establish a storage improvement.

A previously observed all-historical timing penalty did not reproduce in
alternating matched trials. Both filters still pass deletes for keys added at
any earlier point, including already-deleted keys. The unfiltered path can use
less CPU on such streams. Preloading a large collection also makes the optional
filter expensive for short input.

A long-key workload retained a table-write regression: the blocked path rewrote
tables that the original moved without rewriting. Slowing input did not remove
it, and disabling density picking increased the original's writes. The exact
picker cutoff was not established for this case. Precompacting the seed removed
the difference in a separate check, but is not a recommended step before every
import.

## Alternatives and remaining limits

Unconditional sorting, larger application batches, extra compaction workers,
compression changes, and small-file SST ingestion did not justify retention.
Presorting added allocation cost; small SST chunks produced excessive L0 files.
Sampled coalescing helps hot keys without paying that cost universally. Smaller
memtables traded lower footprint for slower ingestion; larger ones added memory
without a useful broad-churn gain.

More blocked probes improved underfilled accuracy but added lookup and build
work. A larger bitset reduced false positives and writes at a memory cost,
without an established sustained-throughput benefit sufficient to change the
retained budget. Alternate hash, block, and fingerprint-set experiments offered
no compelling overall benefit. No additional filter tuning flags are exposed.

Tests cover ordered reference-map state, duplicate keys, deletes, binary keys
and values, borrowed buffers, snapshots, batch failure boundaries, overflow,
underestimated capacity, and rebuilding from synced WAL recovery. Storage v1
reopen compatibility was checked in both directions. These checks do not
establish exhaustive device-fault behavior, physical write amplification, cold
reads, or long-running compaction behavior.

Representative Kafka traces would help establish distinct put cardinality,
never-added versus historical deletes, backpressure, payload entropy, CPU and
memory use, WAL and table writes, compaction, and read latency. Synthetic table
thresholds alone are insufficient grounds for changing filter or engine policy.

## Routine reproduction

```sh
go test ./tests/perf -run '^$' -bench BenchmarkKafkaApply -benchmem -benchtime=3x -count=3
go test ./internal/app -run '^$' -bench 'BenchmarkDeleteBloom(Build|Cardinality)$' -benchmem -benchtime=300ms -count=3
go test ./tests/perf -run '^$' -bench BenchmarkBloomApplyExisting -benchmem -benchtime=1x -count=3
```

The first benchmark uses shuffled unique/churn/hot keys and a one-million-record
99.5%-delete stream. The existing-DB benchmark uses bounded generation inside
the timer, four million records, 16-byte values, 50K/1M initial keys, and
0%/1%/50%/100% historical targets. Both measure real CLI completion, including
normal tail flush and close; they do not force final full compaction. Filter
lookup/build checks isolate cardinality and hit/miss costs.

The routine benchmarks cover workload families, rather than reproducing every
instrumented compaction experiment above. Compare the same workload and sync
policy on both sides; include close and the subsequent read when measuring the
whole workflow. Keep generated databases and build caches on a RAM disk when
running local checks; see [development notes](development.md#checks-on-a-ram-disk).
