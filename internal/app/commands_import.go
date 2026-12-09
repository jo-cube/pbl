package app

import (
	"bufio"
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
	var sync, emitNew bool
	cmd := &cobra.Command{
		GroupID: "streams",
		Use:     "import <collection> --input-format <format>",
		Short:   "Import records from stdin",
		Long: `Import records; replace duplicate keys by default.
Use --duplicates keep to preserve values, or error to reject duplicates.
Bulk writes are batched; add --sync to sync data commits.

stdin: kv, line, ndjson, raw, or frame records; stdout: none.
With --emit-new, stdout contains new records.
See docs/commands/import-apply.md#import.`,
		Example: `  printf 'u1\tAda\nu2\tGrace\n' | pbl import names -i kv
  printf 'blocked-id\n' | pbl import blocked -i line --key-mode value
  printf '{"id":"u1","name":"Ada"}\n' | pbl import users -i ndjson --key-field id
  pbl import seen -i line --duplicates keep --emit-new < feed > new.txt`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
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
			s, err := c.openBulk(sync, false)
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			defer func() { err = c.finishBulk(s, err) }()
			collection := args[0]
			if err := s.EnsureCollection(collection); err != nil {
				return storageErr(err)
			}
			writeOpts := store.WriteOptions{Sync: sync}
			switch format {
			case "raw":
				newKey := true
				if duplicatePolicy != "replace" || emitNew {
					found, err := s.Has(collection, []byte(key))
					if err != nil {
						return storageErr(err)
					}
					if found && duplicatePolicy == "keep" {
						return nil
					}
					if found && duplicatePolicy == "error" {
						return badInputf("duplicate key")
					}
					newKey = !found
				}
				rawValue, err := codec.ReadRaw(c.stdin)
				if err != nil {
					if errors.Is(err, codec.ErrRecordTooLarge) {
						return badInputErr(err)
					}
					return runtimeErr(err)
				}
				if emitNew && newKey {
					if err := c.writeRecord(nil, rawValue, "raw"); err != nil {
						return err
					}
					if err := c.flushStdout(); err != nil {
						return err
					}
				}
				return storageWrap(s.Put(collection, []byte(key), rawValue, c.dataWriteOptions(writeOpts)))
			case "kv", "line", "ndjson", "frame":
				return c.importRecords(s, collection, format, keyMode, fields, keySep, duplicatePolicy, batchSize, batchBytes, writeOpts, emitNew)
			default:
				return usagef("unknown format %q", format)
			}
		},
	}
	cmd.Flags().StringVarP(&format, "input-format", "i", "", "(required) kv|line|ndjson|raw|frame input")
	cmd.Flags().StringVar(&keyMode, "key-mode", "value", "(line) value|line-number key mode")
	cmd.Flags().StringVar(&key, "key", "", "(raw) required key")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "(ndjson) one-byte compound key separator")
	cmd.Flags().StringArrayVar(&fields, "key-field", nil, "(ndjson) required string key field; repeat for compound keys")
	cmd.Flags().IntVar(&batchSize, "batch-size", 1000, "(kv,line,ndjson,frame) max records per batch")
	cmd.Flags().StringVar(&batchBytesText, "batch-bytes", "4MB", "(kv,line,ndjson,frame) approx bytes per batch")
	cmd.Flags().StringVar(&duplicatePolicy, "duplicates", "replace", "replace|keep|error for existing or repeated keys")
	cmd.Flags().BoolVar(&emitNew, "emit-new", false, "write records with new keys to stdout before committing")
	addSyncFlag(cmd, &sync, false)
	return cmd
}

func (c *cli) importRecords(s *store.Store, collection, format, keyMode string, fields []string, keySep, duplicatePolicy string, batchSize, batchBytes int, writeOpts store.WriteOptions, emitNew bool) error {
	var textOut *bufio.Writer
	if emitNew && format != "frame" {
		textOut, _ = c.stdout.(*bufio.Writer)
	}
	b := s.NewBatch()
	var batches int64
	seen := map[string]struct{}{}
	defer func() { _ = b.Close() }()
	flush := func() error {
		if b.Count() == 0 {
			return nil
		}
		if emitNew {
			if err := c.flushStdout(); err != nil {
				return err
			}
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
		newKey := true
		if duplicatePolicy != "replace" || emitNew {
			k := string(rec.Key)
			_, found := seen[k]
			if !found {
				var err error
				found, err = s.Has(collection, rec.Key)
				if err != nil {
					return storageErr(err)
				}
			}
			if found {
				if duplicatePolicy == "keep" {
					return nil
				}
				if duplicatePolicy == "error" {
					return badInputf("line %d: duplicate key", rec.Line)
				}
			}
			newKey = !found
			seen[k] = struct{}{}
		}
		if err := b.Put(collection, rec.Key, rec.Value); err != nil {
			return storageErr(err)
		}
		if emitNew && newKey {
			var err error
			if textOut != nil {
				_, err = textOut.Write(rec.Raw)
				if err == nil {
					err = textOut.WriteByte('\n')
				}
			} else if format == "frame" {
				err = codec.WriteFramePut(c.stdout, rec.Key, rec.Value)
			} else {
				err = codec.WriteLine(c.stdout, rec.Raw)
			}
			if err != nil {
				return runtimeErr(err)
			}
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
	return flush()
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
		Long: `Apply puts and deletes in order, in batches; add --sync to sync data commits.
Use kcat for compacted topics or frame for binary-safe input.

stdin: kcat or frame put/delete records; stdout: none (--stats uses stderr).
See docs/commands/import-apply.md#apply.`,
		Example: `  printf 'u1\t3\tAda\nu2\t-1\t\n' | pbl apply names -i kcat
  printf 'P 2 3\nu1AdaD 2\nu2' | pbl apply names -i frame`,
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
			s, err := c.openBulk(sync, false)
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
			start := time.Now()
			result, err := c.applyRecords(s, collection, format, batchSize, batchBytes, store.WriteOptions{Sync: sync}, deleteFilter)
			if err := c.finishBulk(s, err); err != nil {
				return err
			}
			elapsed := time.Since(start)
			if stats && !c.quiet {
				skipped := ""
				if bloomFilter {
					skipped = fmt.Sprintf(" deletes_skipped=%d", result.deletesSkipped)
				}
				if _, err := fmt.Fprintf(c.stderr, "pbl: applied records=%d puts=%d deletes=%d%s batches=%d bytes=%d duration=%s\n", result.records, result.puts, result.deletes, skipped, result.batches, result.bytes, elapsed.Round(time.Millisecond)); err != nil {
					return runtimeErr(err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&format, "input-format", "i", "", "(required) kcat|frame input")
	cmd.Flags().IntVar(&batchSize, "batch-size", 1000, "max records per batch")
	cmd.Flags().StringVar(&batchBytesText, "batch-bytes", "4MB", "approx bytes per batch")
	cmd.Flags().BoolVar(&stats, "stats", false, "write ingest stats to stderr")
	cmd.Flags().BoolVar(&bloomFilter, "bloom-filter", false, "skip deletes for keys definitely absent from the collection")
	cmd.Flags().StringVar(&expectedKeyCountText, "expected-key-count", "", "required with --bloom-filter: distinct key count; accepts K, M, B")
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
}

func (c *cli) applyRecords(s *store.Store, collection, format string, batchSize, batchBytes int, writeOpts store.WriteOptions, deleteFilter *deleteBloom) (applyStats, error) {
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
	return result, flush()
}
