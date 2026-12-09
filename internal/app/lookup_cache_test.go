package app

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jo-cube/pbl/internal/store"
)

func TestLookupCacheResults(t *testing.T) {
	var c lookupCache
	for _, tc := range []struct {
		key, value string
		found      bool
	}{{"hit", "value", true}, {"miss", "", false}, {"empty", "", true}} {
		c.remember([]byte(tc.key), []byte(tc.value), tc.found)
		got, ok := c.lookup([]byte(tc.key))
		if !ok || got.found != tc.found || string(got.value) != tc.value {
			t.Fatalf("%s: got %+v, cached=%v", tc.key, got, ok)
		}
	}
	if _, ok := c.lookup([]byte("unknown")); ok {
		t.Fatal("unknown key was cached")
	}
}

func TestLookupCacheByteOwnership(t *testing.T) {
	var c lookupCache
	key, value := []byte("key"), []byte("value")
	c.remember(key, value, true)
	copy(key, "bad")
	copy(value, "other")
	got, ok := c.lookup([]byte("key"))
	if !ok || !got.found || string(got.value) != "value" {
		t.Fatalf("retained bytes changed: %+v, cached=%v", got, ok)
	}
	if _, ok := c.lookup(key); ok {
		t.Fatal("mutated input key changed the cached key")
	}
}

func TestLookupCacheLimits(t *testing.T) {
	t.Run("oversized", func(t *testing.T) {
		var c lookupCache
		c.remember([]byte("k"), make([]byte, lookupCacheEntry), true)
		c.remember(make([]byte, lookupCacheEntry+1), nil, false)
		if len(c.entries) != 0 || c.bytes != 0 {
			t.Fatal("retained oversized entry")
		}
		c.remember([]byte("k"), make([]byte, lookupCacheEntry-1), true)
		if c.bytes != lookupCacheEntry {
			t.Fatal("entry at limit was rejected")
		}
	})
	t.Run("bytes", func(t *testing.T) {
		var c lookupCache
		value := make([]byte, lookupCacheEntry-8)
		for i := 0; i < lookupCacheBytes/lookupCacheEntry; i++ {
			c.remember([]byte(fmt.Sprintf("%08d", i)), value, true)
		}
		c.remember([]byte("extra"), nil, false)
		if c.bytes != lookupCacheBytes || len(c.entries) != lookupCacheBytes/lookupCacheEntry {
			t.Fatalf("bytes=%d entries=%d", c.bytes, len(c.entries))
		}
		if _, ok := c.lookup([]byte("00000000")); !ok {
			t.Fatal("full cache lost an existing entry")
		}
	})
	t.Run("entries", func(t *testing.T) {
		var c lookupCache
		for i := 0; i <= lookupCacheEntries; i++ {
			c.remember([]byte(fmt.Sprint(i)), nil, false)
		}
		if len(c.entries) != lookupCacheEntries || c.bytes >= lookupCacheBytes {
			t.Fatalf("bytes=%d entries=%d", c.bytes, len(c.entries))
		}
	})
}

func TestLookupCacheBypass(t *testing.T) {
	for _, repeats := range []int{0, lookupCacheRepeats - 1, lookupCacheRepeats, lookupCacheSample - 1} {
		t.Run(fmt.Sprint(repeats), func(t *testing.T) {
			var c lookupCache
			for i := 0; i < lookupCacheSample; i++ {
				key := []byte(fmt.Sprint(i))
				if i > 0 && i <= repeats {
					key = []byte("0")
				}
				if _, ok := c.lookup(key); !ok {
					c.remember(key, nil, false)
				}
			}
			wantDisabled := repeats < lookupCacheRepeats
			if c.disabled != wantDisabled {
				t.Fatalf("disabled=%v; want %v", c.disabled, wantDisabled)
			}
			if wantDisabled {
				c.remember([]byte("later"), []byte("value"), true)
				if c.entries != nil || c.bytes != 0 {
					t.Fatal("disabled cache retained entries")
				}
			} else if got, ok := c.lookup([]byte("0")); !ok || got.found {
				t.Fatal("repeated misses were not retained")
			}
		})
	}
}

func TestLookupCacheStore(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := s.Put("c", []byte("empty"), nil, store.WriteOptions{}); err != nil {
		t.Fatal(err)
	}
	var values, membership lookupCache
	for i := 0; i < 2; i++ {
		if value, err := values.get(s, "c", []byte("empty")); err != nil || len(value) != 0 {
			t.Fatalf("empty: value=%q err=%v", value, err)
		}
		if _, err := values.get(s, "c", []byte("absent")); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("absent: %v", err)
		}
		for _, key := range []string{"empty", "absent"} {
			if found, err := membership.has(s, "c", []byte(key)); err != nil || found != (key == "empty") {
				t.Fatalf("membership %s: found=%v err=%v", key, found, err)
			}
		}
	}
	for _, entry := range membership.entries {
		if entry.value != nil {
			t.Fatal("membership retained a value")
		}
	}
	var invalid lookupCache
	if _, err := invalid.get(s, "!", []byte("k")); err == nil || len(invalid.entries) != 0 {
		t.Fatal("storage error was cached")
	}
}

func TestLookupCacheCLIEquivalence(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	var seed strings.Builder
	for i := 0; i < 1600; i++ {
		fmt.Fprintf(&seed, "k%04d\t{\"n\":%d}\n", i, i)
	}
	seed.WriteString("empty\t\ninvalid\tnot-json\n")
	if _, stderr, code := run(t, db, seed.String(), "import", "c", "-i", "kv"); code != 0 {
		t.Fatalf("setup: %d %s", code, stderr)
	}
	for _, stream := range []string{"uniform", "skewed", "missing-heavy", "empty-value", "invalid-value", "missing-first", "invalid-input"} {
		var keys []string
		for i := 0; i < 8000; i++ {
			key := fmt.Sprintf("k%04d", i%1600)
			switch stream {
			case "skewed":
				key = fmt.Sprintf("k%04d", i%8)
			case "missing-heavy":
				if i%10 != 0 {
					key = fmt.Sprintf("absent%d", i%3)
				}
			case "empty-value", "invalid-value":
				key = "k0000"
				if i > 1500 {
					key = "empty"
					if stream == "invalid-value" {
						key = "invalid"
					}
				}
			case "missing-first":
				key = "absent"
			case "invalid-input":
				if i == 2000 {
					key = ""
				}
			}
			keys = append(keys, key)
		}
		for _, command := range []string{"get-many", "exists", "join"} {
			for _, policy := range []string{"skip", "null", "error"} {
				if command == "exists" && policy == "error" {
					continue
				}
				t.Run(stream+"/"+command+"/"+policy, func(t *testing.T) {
					args := []string{"--db", db, command, "c"}
					var input strings.Builder
					for i, key := range keys {
						if command == "join" {
							fmt.Fprintf(&input, "{\"id\":%q,\"row\":%d}\n", key, i)
						} else {
							fmt.Fprintln(&input, key)
						}
					}
					if command == "exists" {
						if policy == "null" {
							args = append(args, "--invert")
						}
					} else {
						args = append(args, "--missing", policy)
					}
					if command == "get-many" {
						args = append(args, "-o", "kv")
					}
					if command == "join" {
						args = append(args, "--on", "id", "--as", "value")
					}
					var wantOut, wantErr, gotOut, gotErr bytes.Buffer
					wantCode := runMain(args, strings.NewReader(input.String()), &wantOut, &wantErr, true)
					gotCode := runMain(args, strings.NewReader(input.String()), &gotOut, &gotErr, false)
					if gotCode != wantCode || !bytes.Equal(gotOut.Bytes(), wantOut.Bytes()) || !bytes.Equal(gotErr.Bytes(), wantErr.Bytes()) {
						t.Fatalf("cached code=%d out bytes=%d stderr=%q; uncached code=%d out bytes=%d stderr=%q", gotCode, gotOut.Len(), &gotErr, wantCode, wantOut.Len(), &wantErr)
					}
				})
			}
		}
	}
}
