package store

import "github.com/cockroachdb/pebble/v2"

// Checkpoint copies the whole database, including earlier unsynced WAL writes.
func (s *Store) Checkpoint(dest string) error {
	return s.db.Checkpoint(dest, pebble.WithFlushedWAL())
}
