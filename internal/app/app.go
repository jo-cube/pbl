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
	out := &countingWriter{w: stdout}
	bufferedOut := bufio.NewWriterSize(out, 64*1024)
	c := &cli{stdin: stdin, stdout: bufferedOut, stderr: stderr, dbPath: ".pbl"}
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
	stdin       io.Reader
	stdout      io.Writer
	stderr      io.Writer
	dbPath      string
	quiet       bool
	closeErr    error
	onDataWrite func(store.WriteOptions)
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
		Short: "Pebble-backed key-value CLI",
		Long: `pbl stores ordered byte keys and opaque byte values in one local Pebble
directory. Collections are logical keyspaces inside that one directory.

One pbl process opens a database at a time, readers included. Run same-database pipeline steps through a file.

stdout is data; diagnostics go to stderr. Stream commands preserve input order.
Write commands that create records initialize the database when needed. Read,
delete, metadata, and stream read commands require the database directory to exist.`,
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
	root.PersistentFlags().BoolVar(&c.quiet, "quiet", false, "suppress diagnostics on stderr")
	root.AddCommand(
		c.initCommand(),
		c.putCommand(),
		c.getCommand(),
		c.delCommand(),
		c.scanCommand(),
		c.countCommand(),
		c.dropCommand(),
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
	s, err := store.Open(c.dbPath)
	if err != nil {
		return nil, c.openError(err)
	}
	return s, nil
}

func (c *cli) openExisting() (*store.Store, error) {
	if _, err := os.Stat(c.dbPath); err != nil {
		if os.IsNotExist(err) {
			return nil, storageErr(fmt.Errorf("database does not exist: %s", c.dbPath))
		}
		return nil, storageErr(err)
	}
	s, err := store.OpenExisting(c.dbPath)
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

func (c *cli) closeStore(s *store.Store) {
	c.closeErr = errors.Join(c.closeErr, s.Close())
}

func (c *cli) dataWriteOptions(opts store.WriteOptions) store.WriteOptions {
	if c.onDataWrite != nil {
		c.onDataWrite(opts)
	}
	return opts
}
