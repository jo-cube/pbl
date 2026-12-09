package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func (c *cli) checkpointCommand() *cobra.Command {
	return &cobra.Command{
		GroupID: "database",
		Use:     "checkpoint <dest>",
		Short:   "Copy the whole database at one consistent point",
		Long: `Copy every collection and all metadata, including earlier unsynced writes.
The source must exist. The destination must not exist or be inside the source.
Open the copy with --db <dest>.

stdin: none; stdout: none.
See docs/commands/core.md#checkpoint.`,
		Example: `  pbl --db ./data.pbl checkpoint ./snapshot.pbl`,
		Args:    exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dest, err := c.validateCheckpointDest(args[0])
			if err != nil {
				return err
			}
			s, err := c.openExisting()
			if err != nil {
				return err
			}
			defer c.closeStore(s)
			if c.beforeCheckpoint != nil {
				c.beforeCheckpoint()
			}
			return storageWrap(s.Checkpoint(dest))
		},
	}
}

func (c *cli) validateCheckpointDest(dest string) (string, error) {
	if dest == "" {
		return "", usagef("checkpoint: destination is required")
	}
	if _, err := os.Lstat(dest); err == nil {
		return "", usagef("checkpoint: destination %s already exists", quoteText(dest))
	} else if !os.IsNotExist(err) {
		return "", storageErr(err)
	}
	source, err := checkpointPath(c.dbPath)
	if err != nil {
		return "", storageErr(err)
	}
	target, err := checkpointPath(dest)
	if err != nil {
		return "", storageErr(err)
	}
	rel, err := filepath.Rel(source, target)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", usagef("checkpoint: destination %s must be outside the source database", quoteText(dest))
	}
	return target, nil
}

// Resolve existing ancestors before cleaning missing components, so symlink/..
// follows the filesystem rather than the spelling of the symlink's parent.
func checkpointPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return filepath.Abs(resolved)
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	parent, base := filepath.Split(strings.TrimRight(path, string(filepath.Separator)))
	if parent == "" {
		parent = "."
	}
	resolved, err = checkpointPath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, base), nil
}
