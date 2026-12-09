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
		Long: `Initialize the database directory and storage metadata.
Use --if-not-exists to tolerate an initialized compatible database.

stdin: none; stdout: none.
See docs/commands/core.md#init.`,
		Example: `  pbl --db ./data.pbl init
  pbl init --if-not-exists`,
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
		Use:     "put <collection> <key> [value]",
		Short:   "Store a key-value pair",
		Long: `Store or replace one value; create the database and collection if needed.
Pass a value argument, or use --stdin to read all bytes. Syncs by default.

stdin: raw value with --stdin, otherwise none; stdout: none.
See docs/commands/core.md#put.`,
		Example: `  pbl put names u1 Ada
  printf 'Grace\n' | pbl put names u2 --stdin`,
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
		Long: `Read one value; missing keys exit 2 by default.
Line output adds LF; raw output adds no bytes.

stdin: none; stdout: value in --output-format.
See docs/commands/core.md#get.`,
		Example: `  pbl get names u1
  pbl get names u1 -o raw > name.txt`,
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
			s, err := c.openReadOnly()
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
	cmd.Flags().StringVar(&missing, "missing", "error", "error|skip|null for missing keys (raw: error|skip)")
	return cmd
}

func (c *cli) delCommand() *cobra.Command {
	var missing string
	var sync bool
	cmd := &cobra.Command{
		GroupID: "records",
		Use:     "del <collection> <key>",
		Short:   "Delete a key",
		Long: `Delete one key; missing keys succeed unless --missing error is set.
Syncs by default. The database must exist.

stdin: none; stdout: none.
See docs/commands/core.md#del.`,
		Example: `  pbl del names u1
  pbl del names u2 --missing error`,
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
		Long: `Atomically delete a collection's records and metadata; sync by default.
An absent collection succeeds. The database must exist.

stdin: none; stdout: none.
See docs/commands/core.md#drop.`,
		Example: `  pbl drop scratch`,
		Args:    collectionArgs(1),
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

func (c *cli) compactCommand() *cobra.Command {
	return &cobra.Command{
		GroupID: "database",
		Use:     "compact <collection>",
		Short:   "Reclaim space after collection deletes",
		Long: `Compact a collection's key range and wait for completion.
An absent or dropped collection succeeds. The database must exist.
Compaction rewrites data, needs temporary free space, and holds the database
for its duration. Other collections' data and all metadata are preserved.

stdin: none; stdout: none.
See docs/commands/core.md#compact.`,
		Example: `  pbl del-many users < stale-ids.txt
  pbl compact users`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := c.openExisting()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			return storageWrap(s.Compact(args[0]))
		},
	}
}
