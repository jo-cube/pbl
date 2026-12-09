package store

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"
	"github.com/jo-cube/pbl/internal/codec"
)

func TestCheckpointUnsyncedWrites(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	fs := &checkpointSyncFS{FS: vfs.Default, source: source}
	db, err := pebble.Open(source, &pebble.Options{FS: fs, Logger: discardLogger{}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{path: source, db: db}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, name := range []string{"a", "bb", "empty"} {
		if err := s.EnsureCollection(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Put("a", []byte("old"), []byte("old"), WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("a", []byte("old"), WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "bb"} {
		if err := s.Put(name, []byte("\x00key\n\xff"), []byte("\xffvalue\x00\n"), WriteOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	before := fs.syncs.Load()
	dest := filepath.Join(dir, "snapshot")
	if err := s.Checkpoint(dest); err != nil {
		t.Fatal(err)
	}
	if fs.syncs.Load() <= before {
		t.Fatal("checkpoint did not sync the source WAL")
	}
	copy, err := OpenExistingWith(dest, OpenOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := copy.Close(); err != nil {
			t.Error(err)
		}
	}()
	names, err := s.ListCollections()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := copy.ListCollections(); err != nil || !reflect.DeepEqual(got, names) {
		t.Fatalf("collections=%v err=%v; want %v", got, err, names)
	}
	info, err := s.Info()
	if err != nil {
		t.Fatal(err)
	}
	copyInfo, err := copy.Info()
	if err != nil {
		t.Fatal(err)
	}
	copyInfo.Path = info.Path
	if copyInfo != info {
		t.Fatalf("metadata=%+v; want %+v", copyInfo, info)
	}
	for _, name := range names {
		want := checkpointFrame(t, s, name)
		if got := checkpointFrame(t, copy, name); !bytes.Equal(got, want) {
			t.Fatalf("%s frame=%q; want %q", name, got, want)
		}
		if err := s.Put(name, []byte("later"), []byte("new"), WriteOptions{Sync: true}); err != nil {
			t.Fatal(err)
		}
		if got := checkpointFrame(t, copy, name); !bytes.Equal(got, want) {
			t.Fatalf("%s checkpoint changed: %q; want %q", name, got, want)
		}
	}
}

func checkpointFrame(t *testing.T, s *Store, name string) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := s.Scan(name, ScanOptions{}, func(r Record) error {
		return codec.WriteFramePut(&out, r.Key, r.Value)
	}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// Observe source WAL syncs to make the flush guarantee independent of the
// background WAL writer's scheduling and the checkpoint's own file syncs.
type checkpointSyncFS struct {
	vfs.FS
	source string
	syncs  atomic.Uint64
}

func (fs *checkpointSyncFS) Create(name string, category vfs.DiskWriteCategory) (vfs.File, error) {
	f, err := fs.FS.Create(name, category)
	if err == nil && filepath.Dir(name) == fs.source && strings.HasSuffix(name, ".log") {
		return checkpointSyncFile{File: f, syncs: &fs.syncs}, nil
	}
	return f, err
}

type checkpointSyncFile struct {
	vfs.File
	syncs *atomic.Uint64
}

func (f checkpointSyncFile) Sync() error {
	f.syncs.Add(1)
	return f.File.Sync()
}

func (f checkpointSyncFile) SyncData() error {
	f.syncs.Add(1)
	return f.File.SyncData()
}
