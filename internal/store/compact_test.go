package store

import (
	"bytes"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/cockroachdb/pebble/v2"
	"github.com/jo-cube/pbl/internal/codec"
	"github.com/jo-cube/pbl/internal/keyenc"
)

func TestCompactPreservesOtherCollections(t *testing.T) {
	var mu sync.Mutex
	var inputs []string
	db, err := pebble.Open(t.TempDir(), &pebble.Options{
		Logger:                      discardLogger{},
		DisableAutomaticCompactions: true,
		EventListener: &pebble.EventListener{CompactionBegin: func(info pebble.CompactionInfo) {
			mu.Lock()
			defer mu.Unlock()
			for _, level := range info.Input {
				for _, table := range level.Tables {
					name, _, ok := keyenc.DecodeDataKey(table.Smallest.UserKey)
					if !ok {
						name = "metadata"
					}
					inputs = append(inputs, name)
				}
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	names := []string{"u", "usera", "users", "userz", "longer-name"}
	for _, name := range names {
		if err := s.EnsureCollection(name); err != nil {
			t.Fatal(err)
		}
	}
	// Separate tables make unnecessary compaction of another collection visible.
	if err := db.Flush(); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		for i := 0; i < 100; i++ {
			key := []byte(fmt.Sprintf("k%03d\x00\n\xff", i))
			if err := s.Put(name, key, []byte("\xff\x00value\n"), WriteOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 100; i++ {
		if i%10 != 0 {
			if err := s.Delete("users", []byte(fmt.Sprintf("k%03d\x00\n\xff", i)), WriteOptions{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := make(map[string][]byte)
	for _, name := range names {
		want[name] = compactFrame(t, s, name)
	}
	metadata := compactMetadata(t, s)
	if err := s.Compact("users"); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if got := compactFrame(t, s, name); !bytes.Equal(got, want[name]) {
			t.Errorf("%s scan changed after compaction", name)
		}
	}
	if got := compactMetadata(t, s); !reflect.DeepEqual(got, metadata) {
		t.Errorf("metadata changed: %v; want %v", got, metadata)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(inputs) == 0 {
		t.Fatal("no compaction observed")
	}
	for _, name := range inputs {
		if name != "users" {
			t.Errorf("compacted unrelated collection %q", name)
		}
	}
}

func TestCompactAbsentAndDroppedCollections(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := s.Put("dropped", []byte("key"), []byte("value"), WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := s.Drop("dropped", WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	metadata := compactMetadata(t, s)
	for _, name := range []string{"absent", "dropped"} {
		if err := s.Compact(name); err != nil {
			t.Fatalf("Compact(%q): %v", name, err)
		}
		if got := compactFrame(t, s, name); len(got) != 0 {
			t.Errorf("%s scan = %q; want empty", name, got)
		}
	}
	if got := compactMetadata(t, s); !reflect.DeepEqual(got, metadata) {
		t.Errorf("metadata changed: %v; want %v", got, metadata)
	}
	for _, name := range []string{"", "bad/name", "\xff"} {
		if err := s.Compact(name); err == nil {
			t.Errorf("Compact(%q) accepted invalid name", name)
		}
	}
}

func compactFrame(t *testing.T, s *Store, name string) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := s.Scan(name, ScanOptions{}, func(r Record) error {
		return codec.WriteFramePut(&out, r.Key, r.Value)
	}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func compactMetadata(t *testing.T, s *Store) map[string]string {
	t.Helper()
	lower := keyenc.MetadataKey("")
	upper, _ := keyenc.NextPrefix(lower)
	iter, err := s.db.NewIter(&pebble.IterOptions{LowerBound: lower, UpperBound: upper})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := iter.Close(); err != nil {
			t.Error(err)
		}
	}()
	out := make(map[string]string)
	for valid := iter.First(); valid; valid = iter.Next() {
		value, err := iter.ValueAndErr()
		if err != nil {
			t.Fatal(err)
		}
		out[string(iter.Key())] = string(value)
	}
	if err := iter.Error(); err != nil {
		t.Fatal(err)
	}
	return out
}
