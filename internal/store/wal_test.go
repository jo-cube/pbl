package store

import (
	"fmt"
	"slices"
	"testing"
)

func TestDisableWALWritesNoDataToWAL(t *testing.T) {
	for _, disable := range []bool{false, true} {
		t.Run(fmt.Sprint("disable=", disable), func(t *testing.T) {
			dir := t.TempDir()
			s, err := OpenWith(dir, OpenOptions{DisableWAL: disable})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.EnsureCollection("users"); err != nil {
				t.Fatal(err)
			}
			before := s.db.Metrics().WAL.BytesWritten
			b := s.NewBatch()
			for i := range 100 {
				if err := b.Put("users", fmt.Appendf(nil, "k%03d", i), []byte("value")); err != nil {
					t.Fatal(err)
				}
			}
			if err := b.Commit(WriteOptions{}); err != nil {
				t.Fatal(err)
			}
			if err := b.Close(); err != nil {
				t.Fatal(err)
			}
			written := s.db.Metrics().WAL.BytesWritten - before
			if disable != (written == 0) {
				t.Fatalf("data WAL bytes written=%d with DisableWAL=%v", written, disable)
			}
			if err := s.FlushBulk(); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if got := countRecords(t, dir, "users"); got != 100 {
				t.Fatalf("records after reopen=%d; want 100", got)
			}
		})
	}
}

func TestDisableWALMetadataIsDurableBeforeData(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenWith(dir, OpenOptions{DisableWAL: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureCollection("users"); err != nil {
		t.Fatal(err)
	}
	b := s.NewBatch()
	if err := b.Put("users", []byte("a"), []byte("A")); err != nil {
		t.Fatal(err)
	}
	if err := b.Commit(WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	// Closing without FlushBulk discards the unflushed data, not the metadata.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenExisting(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	collections, err := s.ListCollections()
	if err != nil || !slices.Equal(collections, []string{"users"}) {
		t.Fatalf("collections=%q err=%v", collections, err)
	}
	if _, err := s.Get("users", []byte("a")); err != ErrNotFound {
		t.Fatalf("unflushed record err=%v; want not found", err)
	}
}

func countRecords(t *testing.T, dir, collection string) int {
	t.Helper()
	s, err := OpenExisting(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	n := 0
	if err := s.Scan(collection, ScanOptions{KeysOnly: true}, func(Record) error {
		n++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return n
}
