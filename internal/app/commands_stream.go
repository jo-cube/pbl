package app

import (
	"errors"

	"github.com/jo-cube/pbl/internal/codec"
	"github.com/jo-cube/pbl/internal/store"
	"github.com/spf13/cobra"
)

func (c *cli) getManyCommand() *cobra.Command {
	var inputFormat, format, missing, keySep string
	var fields []string
	cmd := &cobra.Command{
		GroupID: "streams",
		Use:     "get-many <collection>",
		Short:   "Read keys from stdin and emit values",
		Long: `Look up keys in input order; skip missing keys by default.
Line output adds LF; raw output concatenates value bytes.

stdin: line keys or ndjson objects; stdout: values in --output-format.
See docs/commands/streams.md#get-many.`,
		Example: `  printf 'u2\nu1\n' | pbl get-many names
  printf '{"id":"u1"}\n' | pbl get-many names -i ndjson --key-field id -o kv`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "input-format", inputFormat, "line", "ndjson"); err != nil {
				return err
			}
			if err := validateFormat(cmd, "output-format", format, "line", "raw", "kv", "ndjson", "keyed-ndjson"); err != nil {
				return err
			}
			if err := validateOneOf("missing", missing, "skip", "null", "error"); err != nil {
				return err
			}
			if err := requireInputFormat(cmd, inputFormat, "ndjson", "key-field", "key-sep"); err != nil {
				return err
			}
			if err := validateNDJSONKeyFields(inputFormat, fields, keySep); err != nil {
				return err
			}
			if err := validateMissingOutput(cmd, missing, format); err != nil {
				return err
			}
			s, err := c.openExisting()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			cache := lookupCache{disabled: c.disableLookupCache}
			return c.forInputRecords(inputFormat, fields, keySep, func(rec codec.Record) error {
				value, err := cache.get(s, args[0], rec.Key)
				if errors.Is(err, store.ErrNotFound) {
					return c.handleMissing(missing, rec.Key, format)
				}
				if err != nil {
					return storageErr(err)
				}
				return c.writeRecord(rec.Key, value, format)
			})
		},
	}
	cmd.Flags().StringVarP(&inputFormat, "input-format", "i", "line", "line|ndjson input")
	cmd.Flags().StringVarP(&format, "output-format", "o", "line", "line|raw|kv|ndjson|keyed-ndjson output")
	cmd.Flags().StringVar(&missing, "missing", "skip", "skip|null|error for missing keys (raw: skip|error)")
	cmd.Flags().StringArrayVar(&fields, "key-field", nil, "(ndjson) required string key field; repeat for compound keys")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "(ndjson) one-byte compound key separator")
	return cmd
}

func (c *cli) delManyCommand() *cobra.Command {
	var inputFormat, batchBytesText, keySep string
	var fields []string
	var batchSize int
	var sync bool
	cmd := &cobra.Command{
		GroupID: "streams",
		Use:     "del-many <collection>",
		Short:   "Read keys from stdin and delete them",
		Long: `Delete input keys in batches; missing keys succeed.
Add --sync to sync data commits. The database must exist.

stdin: line keys or ndjson objects; stdout: none.
See docs/commands/streams.md#del-many.`,
		Example: `  printf 'u1\nu2\n' | pbl del-many names
  printf '{"id":"u1"}\n' | pbl del-many names -i ndjson --key-field id`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "input-format", inputFormat, "line", "ndjson"); err != nil {
				return err
			}
			if err := validateBatchSize(batchSize); err != nil {
				return err
			}
			if err := requireInputFormat(cmd, inputFormat, "ndjson", "key-field", "key-sep"); err != nil {
				return err
			}
			if err := validateNDJSONKeyFields(inputFormat, fields, keySep); err != nil {
				return err
			}
			batchBytes, err := parseSize(batchBytesText)
			if err != nil {
				return usageErr(err)
			}
			s, err := c.openExisting()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			b := s.NewBatch()
			var batches int64
			defer func() { _ = b.Close() }()
			flush := func() error {
				if b.Count() == 0 {
					return nil
				}
				if err := b.Commit(c.dataWriteOptions(store.WriteOptions{Sync: sync})); err != nil {
					return storageErr(err)
				}
				batches++
				_ = b.Close()
				b = s.NewBatch()
				return nil
			}
			err = c.forInputRecords(inputFormat, fields, keySep, func(rec codec.Record) error {
				if err := b.Delete(args[0], rec.Key); err != nil {
					return storageErr(err)
				}
				if b.Count() >= batchSize || b.ApproxBytes() >= batchBytes {
					return flush()
				}
				return nil
			})
			if err != nil {
				return committedInputErr(err, batches)
			}
			if err := flush(); err != nil {
				return err
			}
			return storageWrap(s.FlushBulk())
		},
	}
	cmd.Flags().StringVarP(&inputFormat, "input-format", "i", "line", "line|ndjson input")
	cmd.Flags().StringArrayVar(&fields, "key-field", nil, "(ndjson) required string key field; repeat for compound keys")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "(ndjson) one-byte compound key separator")
	cmd.Flags().IntVar(&batchSize, "batch-size", 1000, "max records per batch")
	cmd.Flags().StringVar(&batchBytesText, "batch-bytes", "4MB", "approx bytes per batch")
	addSyncFlag(cmd, &sync, false)
	return cmd
}

func (c *cli) existsCommand() *cobra.Command {
	var inputFormat, keySep string
	var fields []string
	var invert bool
	cmd := &cobra.Command{
		GroupID: "streams",
		Use:     "exists <collection>",
		Short:   "Filter stdin by key existence",
		Long: `Filter records by key existence in input order; --invert selects missing keys.
Output lines end in LF. No matches still exit 0.

stdin: line keys or ndjson objects; stdout: selected input records plus LF.
See docs/commands/streams.md#exists.`,
		Example: `  printf 'u1\nmissing\n' | pbl exists names
  printf 'u1\nmissing\n' | pbl exists names --invert`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "input-format", inputFormat, "line", "ndjson"); err != nil {
				return err
			}
			if err := requireInputFormat(cmd, inputFormat, "ndjson", "key-field", "key-sep"); err != nil {
				return err
			}
			if err := validateNDJSONKeyFields(inputFormat, fields, keySep); err != nil {
				return err
			}
			s, err := c.openExisting()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			cache := lookupCache{disabled: c.disableLookupCache}
			return c.forInputRecords(inputFormat, fields, keySep, func(rec codec.Record) error {
				found, err := cache.has(s, args[0], rec.Key)
				if err != nil {
					return storageErr(err)
				}
				if found != invert {
					return runtimeWrap(codec.WriteLine(c.stdout, rec.Raw))
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVarP(&inputFormat, "input-format", "i", "line", "line|ndjson input")
	cmd.Flags().StringArrayVar(&fields, "key-field", nil, "(ndjson) required string key field; repeat for compound keys")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "(ndjson) one-byte compound key separator")
	cmd.Flags().BoolVar(&invert, "invert", false, "pass missing records")
	return cmd
}

func (c *cli) joinCommand() *cobra.Command {
	var asField, missing, keySep string
	var fields []string
	cmd := &cobra.Command{
		GroupID: "streams",
		Use:     "join <collection> --on <field> --as <field>",
		Short:   "Join NDJSON stdin with stored JSON values",
		Long: `Attach stored JSON values to input objects in input order.
Repeat --on for compound keys; --as names the output field.
Missing keys attach null by default. Stored values must be valid JSON.

stdin: ndjson objects; stdout: enriched ndjson objects.
See docs/commands/streams.md#join.`,
		Example: `  printf '{"user_id":"u1"}\n' | pbl join users --on user_id --as user
  printf '{"user_id":"missing"}\n' | pbl join users --on user_id --as user --missing skip`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(fields) == 0 || asField == "" {
				return usagef("join requires --on and --as")
			}
			if err := validateOneOf("missing", missing, "null", "skip", "error"); err != nil {
				return err
			}
			if err := validateNDJSONKeyFields("ndjson", fields, keySep); err != nil {
				return err
			}
			s, err := c.openExisting()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			cache := lookupCache{disabled: c.disableLookupCache}
			return c.forInputRecords("ndjson", fields, keySep, func(rec codec.Record) error {
				value, err := cache.get(s, args[0], rec.Key)
				if errors.Is(err, store.ErrNotFound) {
					switch missing {
					case "skip":
						return nil
					case "error":
						return notFoundf("key %s not found", quoteText(string(rec.Key)))
					case "null":
						return c.writeJoin(rec, nil, asField, true)
					}
				}
				if err != nil {
					return storageErr(err)
				}
				return c.writeJoin(rec, value, asField, false)
			})
		},
	}
	cmd.Flags().StringArrayVar(&fields, "on", nil, "(required) string key field; repeat for compound keys")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "(ndjson) one-byte compound key separator")
	cmd.Flags().StringVar(&asField, "as", "", "(required) output field for stored JSON value")
	cmd.Flags().StringVar(&missing, "missing", "null", "null|skip|error for missing keys")
	return cmd
}
