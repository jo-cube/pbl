package app

import (
	"errors"
	"fmt"
	"time"

	"github.com/jo-cube/pbl/internal/codec"
	"github.com/jo-cube/pbl/internal/store"
	"github.com/spf13/cobra"
)

func (c *cli) importCommand() *cobra.Command {
	var format, keyMode, key, keySep, batchBytesText, duplicatePolicy string
	var fields []string
	var batchSize int
	var sync bool
	cmd := &cobra.Command{
		GroupID: "streams",
		Use:     "import <collection> --input-format <format>",
		Short:   "Import records from stdin",
		Long: `Import records from stdin into a collection.

Formats decide how input becomes keys and values: kv splits on the first tab,
line stores each line, ndjson reads fields from JSON objects, and raw stores all
stdin bytes under --key. Frame restores binary-safe put records; use apply for
put/delete streams. Import writes are batched and not synced unless --sync is set.

--duplicates chooses replace (default), keep (stored or first input value wins),
or error (exit 4 on an existing or repeated key). Raw keep can return without
reading stdin when the key already exists.`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if format == "" {
				return usagef("import: --input-format is required")
			}
			if err := validateFormat(cmd, "input-format", format, "kv", "line", "ndjson", "raw", "frame"); err != nil {
				return err
			}
			if err := requireInputFormat(cmd, format, "ndjson", "key-field", "key-sep"); err != nil {
				return err
			}
			if err := requireInputFormat(cmd, format, "line", "key-mode"); err != nil {
				return err
			}
			if err := requireInputFormat(cmd, format, "raw", "key"); err != nil {
				return err
			}
			if format == "raw" {
				for _, flag := range []string{"batch-size", "batch-bytes"} {
					if cmd.Flags().Changed(flag) {
						return usagef("import: --%s requires --input-format kv, line, ndjson or frame", flag)
					}
				}
			}
			if err := validateOneOf("key-mode", keyMode, "value", "line-number"); err != nil {
				return err
			}
			if err := validateBatchSize(batchSize); err != nil {
				return err
			}
			if err := validateNDJSONKeyFields(format, fields, keySep); err != nil {
				return err
			}
			if format == "raw" && key == "" {
				return usagef("raw import requires --key")
			}
			if err := validateFormat(cmd, "duplicates", duplicatePolicy, "replace", "keep", "error"); err != nil {
				return err
			}
			batchBytes, err := parseSize(batchBytesText)
			if err != nil {
				return usageErr(err)
			}
			s, err := c.open()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			collection := args[0]
			if err := s.EnsureCollection(collection); err != nil {
				return storageErr(err)
			}
			writeOpts := store.WriteOptions{Sync: sync}
			switch format {
			case "raw":
				if duplicatePolicy != "replace" {
					found, err := s.Has(collection, []byte(key))
					if err != nil {
						return storageErr(err)
					}
					if found && duplicatePolicy == "keep" {
						return nil
					}
					if found {
						return badInputf("duplicate key")
					}
				}
				rawValue, err := codec.ReadRaw(c.stdin)
				if err != nil {
					if errors.Is(err, codec.ErrRecordTooLarge) {
						return badInputErr(err)
					}
					return runtimeErr(err)
				}
				return storageWrap(s.Put(collection, []byte(key), rawValue, c.dataWriteOptions(writeOpts)))
			case "kv", "line", "ndjson", "frame":
				return c.importRecords(s, collection, format, keyMode, fields, keySep, duplicatePolicy, batchSize, batchBytes, writeOpts)
			default:
				return usagef("unknown format %q", format)
			}
		},
	}
	cmd.Flags().StringVarP(&format, "input-format", "i", "", "kv|line|ndjson|raw|frame input")
	cmd.Flags().StringVar(&keyMode, "key-mode", "value", "value|line-number key mode for line input")
	cmd.Flags().StringVar(&key, "key", "", "key for raw input")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "one-byte compound key separator")
	cmd.Flags().StringArrayVar(&fields, "key-field", nil, "ndjson string key field; repeat for compound keys")
	cmd.Flags().IntVar(&batchSize, "batch-size", 1000, "max records per batch")
	cmd.Flags().StringVar(&batchBytesText, "batch-bytes", "4MB", "approx bytes per batch")
	cmd.Flags().StringVar(&duplicatePolicy, "duplicates", "replace", "replace|keep|error for existing or repeated keys")
	addSyncFlag(cmd, &sync, false)
	return cmd
}

func (c *cli) importRecords(s *store.Store, collection, format, keyMode string, fields []string, keySep, duplicatePolicy string, batchSize, batchBytes int, writeOpts store.WriteOptions) error {
	b := s.NewBatch()
	var batches int64
	seen := map[string]struct{}{}
	defer func() { _ = b.Close() }()
	flush := func() error {
		if b.Count() == 0 {
			return nil
		}
		if err := b.Commit(c.dataWriteOptions(writeOpts)); err != nil {
			return storageErr(err)
		}
		batches++
		_ = b.Close()
		b = s.NewBatch()
		clear(seen)
		return nil
	}
	add := func(rec codec.Record) error {
		if len(rec.Key) == 0 {
			return badInputf("line %d: empty key", rec.Line)
		}
		if duplicatePolicy != "replace" {
			k := string(rec.Key)
			if _, ok := seen[k]; ok {
				if duplicatePolicy == "keep" {
					return nil
				}
				return badInputf("line %d: duplicate key", rec.Line)
			}
			found, err := s.Has(collection, rec.Key)
			if err != nil {
				return storageErr(err)
			}
			if found {
				if duplicatePolicy == "keep" {
					return nil
				}
				return badInputf("line %d: duplicate key", rec.Line)
			}
			seen[k] = struct{}{}
		}
		if err := b.Put(collection, rec.Key, rec.Value); err != nil {
			return storageErr(err)
		}
		if b.Count() >= batchSize || b.ApproxBytes() >= batchBytes {
			return flush()
		}
		return nil
	}
	var err error
	switch format {
	case "kv":
		err = codec.ReadKVRecords(c.stdin, add)
	case "line":
		err = codec.ReadLineRecords(c.stdin, keyMode, add)
	case "ndjson":
		err = codec.ReadNDJSONRecords(c.stdin, fields, keySep, add)
	case "frame":
		err = codec.ReadFrameApplyRecords(c.stdin, func(rec codec.ApplyRecord) error {
			if rec.Delete {
				return badInputf("record %d: delete record; use apply for put/delete streams", rec.Line)
			}
			return add(codec.Record{Key: rec.Key, Value: rec.Value, Line: rec.Line})
		})
	}
	if err != nil {
		return committedInputErr(err, batches)
	}
	if err := flush(); err != nil {
		return err
	}
	return storageWrap(s.FlushBulk())
}

func (c *cli) applyCommand() *cobra.Command {
	var format, batchBytesText, expectedKeyCountText string
	var batchSize int
	var sync bool
	var stats, bloomFilter bool
	cmd := &cobra.Command{
		GroupID: "streams",
		Use:     "apply <collection> --input-format <format>",
		Short:   "Apply put/delete records from stdin",
		Long: `Apply an ordered stream of puts and deletes to a collection.

The kcat format materializes compacted Kafka topics. The frame format is
binary-safe for custom producers. Writes are batched and not synced unless
--sync is set. Success writes no stdout; --stats writes ingest metrics to
stderr. Use --bloom-filter with --expected-key-count to skip deletes for keys
definitely absent from the collection.`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if format == "" {
				return usagef("apply: --input-format is required")
			}
			if err := validateFormat(cmd, "input-format", format, "kcat", "frame"); err != nil {
				return err
			}
			if err := validateBatchSize(batchSize); err != nil {
				return err
			}
			if bloomFilter != (expectedKeyCountText != "") {
				return usagef("--bloom-filter and --expected-key-count must be used together")
			}
			var expectedKeyCount uint64
			if bloomFilter {
				var err error
				expectedKeyCount, err = parseCount(expectedKeyCountText)
				if err != nil {
					return usagef("invalid --expected-key-count")
				}
			}
			batchBytes, err := parseSize(batchBytesText)
			if err != nil {
				return usageErr(err)
			}
			var deleteFilter *deleteBloom
			if bloomFilter {
				deleteFilter, err = newDeleteBloom(expectedKeyCount)
				if err != nil {
					return usageErr(err)
				}
			}
			s, err := c.open()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			collection := args[0]
			if err := s.EnsureCollection(collection); err != nil {
				return storageErr(err)
			}
			if bloomFilter {
				if err := s.Scan(collection, store.ScanOptions{KeysOnly: true}, func(rec store.Record) error {
					deleteFilter.Add(rec.Key)
					return nil
				}); err != nil {
					return storageErr(err)
				}
			}
			result, err := c.applyRecords(s, collection, format, batchSize, batchBytes, store.WriteOptions{Sync: sync}, deleteFilter)
			if err != nil {
				return err
			}
			if stats && !c.quiet {
				skipped := ""
				if bloomFilter {
					skipped = fmt.Sprintf(" deletes_skipped=%d", result.deletesSkipped)
				}
				if _, err := fmt.Fprintf(c.stderr, "pbl: applied records=%d puts=%d deletes=%d%s batches=%d bytes=%d duration=%s\n", result.records, result.puts, result.deletes, skipped, result.batches, result.bytes, result.elapsed.Round(time.Millisecond)); err != nil {
					return runtimeErr(err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&format, "input-format", "i", "", "kcat|frame input")
	cmd.Flags().IntVar(&batchSize, "batch-size", 1000, "max records per batch")
	cmd.Flags().StringVar(&batchBytesText, "batch-bytes", "4MB", "approx bytes per batch")
	cmd.Flags().BoolVar(&stats, "stats", false, "write ingest stats to stderr")
	cmd.Flags().BoolVar(&bloomFilter, "bloom-filter", false, "skip deletes for keys definitely absent from the collection")
	cmd.Flags().StringVar(&expectedKeyCountText, "expected-key-count", "", "expected distinct stored or incoming put keys; supports decimal K, M, B; requires --bloom-filter")
	addSyncFlag(cmd, &sync, false)
	return cmd
}

type applyStats struct {
	records        int64
	puts           int64
	deletes        int64
	deletesSkipped int64
	batches        int64
	bytes          int64
	elapsed        time.Duration
}

func (c *cli) applyRecords(s *store.Store, collection, format string, batchSize, batchBytes int, writeOpts store.WriteOptions, deleteFilter *deleteBloom) (applyStats, error) {
	start := time.Now()
	var result applyStats
	b := s.NewBatch()
	defer func() { _ = b.Close() }()
	flush := func() error {
		if b.Count() == 0 {
			return nil
		}
		if err := b.Commit(c.dataWriteOptions(writeOpts)); err != nil {
			return storageErr(err)
		}
		result.batches++
		_ = b.Close()
		b = s.NewBatch()
		return nil
	}
	add := func(rec codec.ApplyRecord) error {
		result.bytes = rec.Bytes
		if len(rec.Key) == 0 {
			return badInputf("record %d: empty key", rec.Line)
		}
		if rec.Delete && deleteFilter != nil && !deleteFilter.MayContain(rec.Key) {
			result.deletesSkipped++
			return nil
		}
		var err error
		if rec.Delete {
			err = b.Delete(collection, rec.Key)
			result.deletes++
		} else {
			if deleteFilter != nil {
				deleteFilter.Add(rec.Key)
			}
			err = b.Put(collection, rec.Key, rec.Value)
			result.puts++
		}
		if err != nil {
			return storageErr(err)
		}
		result.records++
		if b.Count() >= batchSize || b.ApproxBytes() >= batchBytes {
			return flush()
		}
		return nil
	}
	var err error
	switch format {
	case "kcat":
		err = codec.ReadKcatApplyRecords(c.stdin, add)
	case "frame":
		err = codec.ReadFrameApplyRecords(c.stdin, add)
	}
	if err != nil {
		return result, committedInputErr(err, result.batches)
	}
	if err := flush(); err != nil {
		return result, err
	}
	if err := s.FlushBulk(); err != nil {
		return result, storageErr(err)
	}
	result.elapsed = time.Since(start)
	return result, nil
}
