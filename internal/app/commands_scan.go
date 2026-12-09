package app

import (
	"encoding/json"
	"fmt"

	"github.com/jo-cube/pbl/internal/store"
	"github.com/spf13/cobra"
)

func (c *cli) scanCommand() *cobra.Command {
	var selection selectionOptions
	var opts scanOptions
	cmd := &cobra.Command{
		GroupID: "reads",
		Use:     "scan <collection>",
		Short:   "Scan collection records in key order",
		Long: `Emit records in key-byte order; use --reverse for descending order.
--prefix and the half-open range [--start, --end) select their intersection.
-o: kv, line, keys, raw, ndjson, keyed-ndjson, or frame (lossless export).

stdin: none; stdout: records in --output-format (kv by default).
See docs/commands/ordered-reads.md#scan.`,
		Example: `  pbl scan names --prefix u
  pbl scan names --reverse --limit 1 -o keys
  pbl scan names -o frame > names.frame`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateScanOptions(cmd, opts); err != nil {
				return err
			}
			scanOpts, err := selection.scanOptions(cmd)
			if err != nil {
				return err
			}
			scanOpts.Limit, scanOpts.Reverse, scanOpts.KeysOnly = opts.limit, opts.reverse, opts.format == "keys"
			s, err := c.openReadOnly()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			return storageWrap(s.Scan(args[0], scanOpts, func(r store.Record) error {
				return c.writeRecord(r.Key, r.Value, opts.format)
			}))
		},
	}
	addSelectionFlags(cmd, &selection)
	addScanFlags(cmd, &opts)
	return cmd
}

func (c *cli) countCommand() *cobra.Command {
	var selection selectionOptions
	cmd := &cobra.Command{
		GroupID: "reads",
		Use:     "count <collection>",
		Short:   "Count keys in a collection or selection",
		Long: `Count matching keys exactly; an empty or absent collection counts as zero.
Uses the same --prefix and half-open [--start, --end) selection as scan.

stdin: none; stdout: decimal count plus LF.
See docs/commands/ordered-reads.md#count.`,
		Example: `  pbl count names
  pbl count names --start u1 --end u3`,
		Args: collectionArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts, err := selection.scanOptions(cmd)
			if err != nil {
				return err
			}
			opts.KeysOnly = true
			s, err := c.openReadOnly()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			var n int64
			if err := s.Scan(args[0], opts, func(store.Record) error { n++; return nil }); err != nil {
				return storageErr(err)
			}
			_, err = fmt.Fprintln(c.stdout, n)
			return runtimeWrap(err)
		},
	}
	addSelectionFlags(cmd, &selection)
	return cmd
}

func (c *cli) collectionsCommand() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		GroupID: "database",
		Use:     "collections",
		Short:   "List collections",
		Long: `List logical collection names from database metadata.

stdin: none; stdout: names plus LF, or ndjson objects with a name field.
See docs/commands/metadata.md#collections.`,
		Example: `  pbl collections
  pbl collections -o ndjson`,
		Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "output-format", format, "line", "ndjson"); err != nil {
				return err
			}
			s, err := c.openReadOnly()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			names, err := s.ListCollections()
			if err != nil {
				return storageErr(err)
			}
			for _, name := range names {
				if format == "ndjson" {
					b, err := json.Marshal(map[string]string{"name": name})
					if err != nil {
						return runtimeErr(err)
					}
					if _, err := fmt.Fprintln(c.stdout, string(b)); err != nil {
						return runtimeErr(err)
					}
				} else {
					if _, err := fmt.Fprintln(c.stdout, name); err != nil {
						return runtimeErr(err)
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&format, "output-format", "o", "line", "line|ndjson output")
	return cmd
}

func (c *cli) infoCommand() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		GroupID: "database",
		Use:     "info",
		Short:   "Show database information",
		Long: `Show database path, storage format version, collection count, and creation time.

stdin: none; stdout: metadata as text or one ndjson object.
See docs/commands/metadata.md#info.`,
		Example: `  pbl info
  pbl info -o ndjson`,
		Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "output-format", format, "text", "ndjson"); err != nil {
				return err
			}
			s, err := c.openReadOnly()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			info, err := s.Info()
			if err != nil {
				return storageErr(err)
			}
			if format == "ndjson" {
				return runtimeWrap(json.NewEncoder(c.stdout).Encode(info))
			}
			if _, err := fmt.Fprintf(c.stdout, "path: %s\nstorage_format_version: %d\ncollections: %d\n", info.Path, info.StorageFormatVersion, info.CollectionCount); err != nil {
				return runtimeErr(err)
			}
			if info.CreatedAt != "" {
				if _, err := fmt.Fprintf(c.stdout, "created_at: %s\n", info.CreatedAt); err != nil {
					return runtimeErr(err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&format, "output-format", "o", "text", "text|ndjson output")
	return cmd
}

func (c *cli) statsCommand() *cobra.Command {
	var format string
	var raw bool
	cmd := &cobra.Command{
		GroupID: "database",
		Use:     "stats",
		Short:   "Show storage metrics",
		Long: `Show disk usage for the database directory.
--raw includes Pebble's own metrics dump; its format may change.

stdin: none; stdout: storage metrics as text or one ndjson object.
See docs/commands/metadata.md#stats.`,
		Example: `  pbl stats
  pbl stats --raw`,
		Args: exactArgs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(cmd, "output-format", format, "text", "ndjson"); err != nil {
				return err
			}
			s, err := c.openReadOnly()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			stats, err := s.Stats(raw)
			if err != nil {
				return storageErr(err)
			}
			if format == "ndjson" {
				return runtimeWrap(json.NewEncoder(c.stdout).Encode(stats))
			}
			if _, err := fmt.Fprintf(c.stdout, "path: %s\ndisk_used: %d\n", stats.Path, stats.DiskUsed); err != nil {
				return runtimeErr(err)
			}
			if raw {
				if _, err := fmt.Fprint(c.stdout, stats.Raw); err != nil {
					return runtimeErr(err)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&format, "output-format", "o", "text", "text|ndjson output")
	cmd.Flags().BoolVar(&raw, "raw", false, "include raw Pebble metrics")
	return cmd
}
