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
		Use:   "get-many <collection>",
		Short: "Read keys from stdin and emit values",
		Long: `Read lookup keys from stdin and emit matching values in the same order.

Line input treats each line as a key. NDJSON input reads one or more --key-field
values from each object. Missing keys are skipped by default.
Default line output adds a newline to each value; raw concatenates value bytes.`,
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
			return c.forInputRecords(inputFormat, fields, keySep, func(rec codec.Record) error {
				value, err := s.Get(args[0], rec.Key)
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
	cmd.Flags().StringVar(&missing, "missing", "skip", "skip|null|error for missing keys")
	cmd.Flags().StringArrayVar(&fields, "key-field", nil, "ndjson string key field; repeat for compound keys")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "one-byte compound key separator")
	return cmd
}

func (c *cli) delManyCommand() *cobra.Command {
	var inputFormat, batchBytesText, keySep string
	var fields []string
	var batchSize int
	var sync syncOptions
	cmd := &cobra.Command{
		Use:   "del-many <collection>",
		Short: "Read keys from stdin and delete them",
		Long: `Read keys from stdin and delete them from a collection in batches.

Line input treats each line as a key. NDJSON input reads one or more --key-field
values from each object. Success writes no stdout.`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "input-format", inputFormat, "line", "ndjson"); err != nil {
				return err
			}
			if err := validateSync(sync); err != nil {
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
				if err := b.Commit(store.WriteOptions{Sync: writeSync(sync, false)}); err != nil {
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
	cmd.Flags().StringArrayVar(&fields, "key-field", nil, "ndjson string key field; repeat for compound keys")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "one-byte compound key separator")
	cmd.Flags().IntVar(&batchSize, "batch-size", 1000, "max records per batch")
	cmd.Flags().StringVar(&batchBytesText, "batch-bytes", "4MB", "approx bytes per batch")
	addSyncFlags(cmd, &sync)
	return cmd
}

func (c *cli) existsCommand() *cobra.Command {
	var inputFormat, missing, keySep string
	var fields []string
	var invert bool
	cmd := &cobra.Command{
		Use:   "exists <collection>",
		Short: "Filter stdin by key existence",
		Long: `Filter stdin records by whether their key exists in a collection.

Matching records are emitted in input order, with lines re-terminated with LF.
This includes CRLF input and unterminated final lines. Use --invert to emit
missing records instead. --missing error fails on the first missing key.`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "input-format", inputFormat, "line", "ndjson"); err != nil {
				return err
			}
			if err := validateOneOf("missing", missing, "skip", "error"); err != nil {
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
			return c.forInputRecords(inputFormat, fields, keySep, func(rec codec.Record) error {
				found, err := s.Has(args[0], rec.Key)
				if err != nil {
					return storageErr(err)
				}
				if !found && missing == "error" {
					return notFoundf("key %s not found", quoteText(string(rec.Key)))
				}
				if found != invert {
					return runtimeWrap(codec.WriteLine(c.stdout, rec.Raw))
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVarP(&inputFormat, "input-format", "i", "line", "line|ndjson input")
	cmd.Flags().StringArrayVar(&fields, "key-field", nil, "ndjson string key field; repeat for compound keys")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "one-byte compound key separator")
	cmd.Flags().BoolVar(&invert, "invert", false, "pass missing records")
	cmd.Flags().StringVar(&missing, "missing", "skip", "skip|error for missing keys")
	return cmd
}

func (c *cli) joinCommand() *cobra.Command {
	var asField, missing, keySep string
	var fields []string
	cmd := &cobra.Command{
		Use:   "join <collection> --on <field> --as <field>",
		Short: "Join NDJSON stdin with stored JSON values",
		Long: `Attach stored JSON values to NDJSON input records in input order.

Repeat --on to construct compound keys in the same order as import's --key-field.
--as names the output field. Missing keys attach null by default.`,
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
			return c.forInputRecords("ndjson", fields, keySep, func(rec codec.Record) error {
				value, err := s.Get(args[0], rec.Key)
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
	cmd.Flags().StringArrayVar(&fields, "on", nil, "ndjson string key field; repeat for compound keys")
	cmd.Flags().StringVar(&keySep, "key-sep", ":", "one-byte compound key separator")
	cmd.Flags().StringVar(&asField, "as", "", "output field for stored JSON value")
	cmd.Flags().StringVar(&missing, "missing", "null", "null|skip|error for missing keys")
	return cmd
}
