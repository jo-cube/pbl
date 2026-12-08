package app

import (
	"errors"

	"github.com/jo-cube/pbl/internal/codec"
	"github.com/jo-cube/pbl/internal/store"
	"github.com/spf13/cobra"
)

func (c *cli) initCommand() *cobra.Command {
	var ifNotExists bool
	cmd := &cobra.Command{
		GroupID: "database",
		Use:     "init",
		Short:   "Initialize a database",
		Long: `Initialize the Pebble directory and write pbl storage metadata.

Success writes no stdout. Use --if-not-exists in scripts that should tolerate an
already-initialized compatible database.`,
		Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := c.open()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			err = s.Init()
			if errors.Is(err, store.ErrAlreadyInitialized) && ifNotExists {
				return nil
			}
			return storageWrap(err)
		},
	}
	cmd.Flags().BoolVar(&ifNotExists, "if-not-exists", false, "succeed if already initialized")
	return cmd
}

func (c *cli) putCommand() *cobra.Command {
	var stdinValue bool
	var sync bool
	cmd := &cobra.Command{
		GroupID: "records",
		Use:     "put <collection> <key> <value>",
		Short:   "Store a key-value pair",
		Long: `Store or replace one key in a collection.

Without --stdin, the value is the third argument. With --stdin, pbl reads all
stdin bytes as the value, including newlines. Single-key writes sync by default;
use --sync=false when throughput matters more than crash durability.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if stdinValue {
				return collectionKeyArgs(2)(cmd, args)
			}
			return collectionKeyArgs(3)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			var value []byte
			if stdinValue {
				b, err := codec.ReadRaw(c.stdin)
				if err != nil {
					if errors.Is(err, codec.ErrRecordTooLarge) {
						return badInputErr(err)
					}
					return runtimeErr(err)
				}
				value = b
			} else {
				value = []byte(args[2])
			}
			s, err := c.open()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			return storageWrap(s.Put(args[0], []byte(args[1]), value, c.dataWriteOptions(store.WriteOptions{Sync: sync})))
		},
	}
	cmd.Flags().BoolVar(&stdinValue, "stdin", false, "read value from stdin")
	addSyncFlag(cmd, &sync, true)
	return cmd
}

func (c *cli) getCommand() *cobra.Command {
	var format, missing string
	cmd := &cobra.Command{
		GroupID: "records",
		Use:     "get <collection> <key>",
		Short:   "Read a value",
		Long: `Read one key from a collection.

Default line output is the value plus a newline. Use --output-format when downstream
tools need key/value or NDJSON output. Missing keys exit 2 by default; --missing
can skip them or emit a null-shaped record instead.`,
		Args: collectionKeyArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "output-format", format, "line", "raw", "kv", "ndjson", "keyed-ndjson"); err != nil {
				return err
			}
			if err := validateOneOf("missing", missing, "error", "skip", "null"); err != nil {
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
			key := []byte(args[1])
			value, err := s.Get(args[0], key)
			if errors.Is(err, store.ErrNotFound) {
				return c.handleMissing(missing, key, format)
			}
			if err != nil {
				return storageErr(err)
			}
			return c.writeRecord(key, value, format)
		},
	}
	cmd.Flags().StringVarP(&format, "output-format", "o", "line", "line|raw|kv|ndjson|keyed-ndjson output")
	cmd.Flags().StringVar(&missing, "missing", "error", "error|skip|null for missing keys")
	return cmd
}

func (c *cli) delCommand() *cobra.Command {
	var missing string
	var sync bool
	cmd := &cobra.Command{
		GroupID: "records",
		Use:     "del <collection> <key>",
		Short:   "Delete a key",
		Long: `Delete one key from a collection.

Missing keys are success by default so delete is idempotent in scripts. Add
--missing error when absence should exit 2. Single-key deletes sync by default.`,
		Args: collectionKeyArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "missing", missing, "skip", "error"); err != nil {
				return err
			}
			s, err := c.openExisting()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			if missing == "error" {
				found, err := s.Has(args[0], []byte(args[1]))
				if err != nil {
					return storageErr(err)
				}
				if !found {
					return notFoundf("not found")
				}
			}
			return storageWrap(s.Delete(args[0], []byte(args[1]), c.dataWriteOptions(store.WriteOptions{Sync: sync})))
		},
	}
	cmd.Flags().StringVar(&missing, "missing", "skip", "skip|error for missing keys")
	addSyncFlag(cmd, &sync, true)
	return cmd
}

func (c *cli) dropCommand() *cobra.Command {
	var sync bool
	cmd := &cobra.Command{
		GroupID: "database",
		Use:     "drop <collection>",
		Short:   "Delete a collection and all its records",
		Long: `Atomically delete all records and metadata for one collection.

An absent collection is success. The database must exist. The operation syncs
by default and writes no stdout. Disk space is reclaimed by Pebble compaction.`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := c.openExisting()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			return storageWrap(s.Drop(args[0], c.dataWriteOptions(store.WriteOptions{Sync: sync})))
		},
	}
	addSyncFlag(cmd, &sync, true)
	return cmd
}
