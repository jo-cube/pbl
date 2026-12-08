package store

import (
	"errors"
	"fmt"
	"io"
	"syscall"

	"github.com/cockroachdb/pebble/v2/vfs"
)

type lockFS struct{ vfs.FS }

func (fs lockFS) Lock(name string) (io.Closer, error) {
	closer, err := fs.FS.Lock(name)
	// Unix VFS returns raw errno from F_SETLK; file-open errors are PathErrors.
	if _, rawErrno := err.(syscall.Errno); rawErrno &&
		(errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES)) {
		return nil, fmt.Errorf("%w: %w", ErrBusy, err)
	}
	return closer, err
}
