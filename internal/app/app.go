package app

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/jo-cube/pbl/internal/buildinfo"
	"github.com/jo-cube/pbl/internal/store"
	"github.com/spf13/cobra"
)

func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runMain(args, stdin, stdout, stderr, false)
}

func runMain(args []string, stdin io.Reader, stdout, stderr io.Writer, disableLookupCache bool) int {
	out := &countingWriter{w: stdout}
	bufferedOut := bufio.NewWriterSize(out, 64*1024)
	c := &cli{stdin: stdin, stdout: bufferedOut, stderr: stderr, dbPath: ".pbl"}
	c.disableLookupCache = disableLookupCache
	cmd := c.command()
	cmd.SetArgs(args)
	cmd.SetIn(stdin)
	cmd.SetOut(bufferedOut)
	cmd.SetErr(stderr)
	executed, err := cmd.ExecuteC()
	if err != nil && executed != nil && (exitCode(err) == codeNotFound || exitCode(err) == codeBadInput) {
		if args := executed.Flags().Args(); len(args) > 0 {
			err = fmt.Errorf("%s %s: %w", executed.Name(), quoteText(args[0]), err)
		}
	}
	if c.closeErr != nil {
		err = storageErr(errors.Join(err, c.closeErr))
	}
	if flushErr := bufferedOut.Flush(); flushErr != nil {
		if err == nil {
			err = runtimeErr(flushErr)
		} else {
			err = fmt.Errorf("%w; writing stdout: %v", err, flushErr)
		}
	}
	if err != nil {
		if !isAppError(err) {
			err = usageErr(err)
		}
		if out.n > 0 {
			err = partialErr(err)
		}
		if !c.quiet {
			fmt.Fprintf(stderr, "pbl: %v\n", err)
		}
		return exitCode(err)
	}
	return codeOK
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (w *countingWriter) Write(p []byte) (int, error) {
	n, err := w.w.Write(p)
	w.n += int64(n)
	return n, err
}

type cli struct {
	stdin              io.Reader
	stdout             io.Writer
	stderr             io.Writer
	dbPath             string
	quiet              bool
	closeErr           error
	disableLookupCache bool
	onDataWrite        func(store.WriteOptions)
	beforeCheckpoint   func()
}

type selectionOptions struct {
	prefix, start, end string
}

type scanOptions struct {
	format  string
	limit   int64
	reverse bool
}

func (c *cli) command() *cobra.Command {
	if env := os.Getenv("PBL_DB"); env != "" {
		c.dbPath = env
	}
	root := &cobra.Command{
		Use:   "pbl",
		Short: "Local ordered key-value storage for shell workflows",
		Long: `Local ordered key-value storage for shell workflows.

One pbl process opens a database at a time, readers included.
Stage same-database pipeline steps through a file.
stdout is data; diagnostics go to stderr. Streams preserve input order.

Exit codes:
  0 success
  1 runtime error
  2 not found / no required match
  3 bad usage
  4 bad input data
  5 storage / open / lock error
  6 partial failure after stdout began

Docs: docs/usage.md (workflows), docs/cli.md (reference),
      docs/commands/ (command manuals).`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       buildinfo.Version(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	root.SetVersionTemplate("pbl {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVarP(&c.dbPath, "db", "d", c.dbPath, "database directory; overrides PBL_DB")
	// Keep help's fallback stable when PBL_DB supplies the runtime path.
	root.PersistentFlags().Lookup("db").DefValue = ".pbl"
	root.PersistentFlags().BoolVar(&c.quiet, "quiet", false, "suppress diagnostics on stderr")
	root.AddGroup(
		&cobra.Group{ID: "records", Title: "Records:"},
		&cobra.Group{ID: "reads", Title: "Ordered reads:"},
		&cobra.Group{ID: "streams", Title: "Streams:"},
		&cobra.Group{ID: "database", Title: "Collections and database:"},
		&cobra.Group{ID: "help", Title: "Help:"},
	)
	root.SetHelpCommand(&cobra.Command{
		Use:     "help [command]",
		Short:   "Help about any command",
		GroupID: "help",
		RunE: func(cmd *cobra.Command, args []string) error {
			target, remaining, err := root.Find(args)
			if err != nil {
				return usageErr(err)
			}
			if len(remaining) > 0 {
				return usagef("unknown command %s for %s", quoteText(remaining[0]), quoteText(target.CommandPath()))
			}
			target.InitDefaultHelpFlag()
			target.InitDefaultVersionFlag()
			return target.Help()
		},
	})
	root.AddCommand(
		c.initCommand(),
		c.checkpointCommand(),
		c.putCommand(),
		c.getCommand(),
		c.delCommand(),
		c.scanCommand(),
		c.countCommand(),
		c.dropCommand(),
		c.compactCommand(),
		c.collectionsCommand(),
		c.infoCommand(),
		c.statsCommand(),
		c.importCommand(),
		c.applyCommand(),
		c.getManyCommand(),
		c.delManyCommand(),
		c.existsCommand(),
		c.joinCommand(),
	)
	return root
}

func (c *cli) open() (*store.Store, error) {
	return c.openWith(store.OpenOptions{})
}

func (c *cli) openWith(opts store.OpenOptions) (*store.Store, error) {
	s, err := store.OpenWith(c.dbPath, opts)
	if err != nil {
		return nil, c.openError(err)
	}
	return s, nil
}

func (c *cli) openExisting() (*store.Store, error) {
	return c.openExistingWith(store.OpenOptions{})
}

func (c *cli) openReadOnly() (*store.Store, error) {
	return c.openExistingWith(store.OpenOptions{ReadOnly: true})
}

func (c *cli) openExistingWith(opts store.OpenOptions) (*store.Store, error) {
	if _, err := os.Stat(c.dbPath); err != nil {
		if os.IsNotExist(err) {
			return nil, storageErr(fmt.Errorf("database does not exist: %s", c.dbPath))
		}
		return nil, storageErr(err)
	}
	s, err := store.OpenExistingWith(c.dbPath, opts)
	if err != nil {
		return nil, c.openError(err)
	}
	return s, nil
}

func (c *cli) openError(err error) error {
	if errors.Is(err, store.ErrBusy) {
		return &appError{
			kind: kindStorage,
			msg:  fmt.Sprintf("database %s is busy: another pbl process has it open; stage same-database pipeline steps through a file", quoteText(c.dbPath)),
			err:  err,
		}
	}
	return storageErr(err)
}

// openBulk skips the WAL unless every data commit syncs; callers must end with finishBulk.
func (c *cli) openBulk(sync, existing bool) (*store.Store, error) {
	opts := store.OpenOptions{DisableWAL: !sync}
	if existing {
		return c.openExistingWith(opts)
	}
	return c.openWith(opts)
}

// finishBulk flushes on every exit path, so committed batches outlive the
// process. A flush failure after another error keeps that error's exit code.
func (c *cli) finishBulk(s *store.Store, err error) error {
	flushErr := s.FlushBulk()
	switch {
	case flushErr == nil:
		return err
	case err == nil:
		return storageErr(flushErr)
	default:
		return fmt.Errorf("%w; flushing: %v", err, flushErr)
	}
}

func (c *cli) closeStore(s *store.Store) {
	c.closeErr = errors.Join(c.closeErr, s.Close())
}

func (c *cli) dataWriteOptions(opts store.WriteOptions) store.WriteOptions {
	if c.onDataWrite != nil {
		c.onDataWrite(opts)
	}
	return opts
}
