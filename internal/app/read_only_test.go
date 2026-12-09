package app

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"
	"github.com/cockroachdb/pebble/v2/vfs/errorfs"
	"github.com/jo-cube/pbl/internal/keyenc"
	"github.com/jo-cube/pbl/internal/store"
)

func readCommands() []struct {
	args  []string
	input string
	want  string
} {
	return []struct {
		args  []string
		input string
		want  string
	}{
		{[]string{"get", "users", "u1"}, "", "{\"name\":\"Ada\"}\n"},
		{[]string{"get-many", "users"}, "u1\n", "{\"name\":\"Ada\"}\n"},
		{[]string{"exists", "users"}, "u1\n", "u1\n"},
		{[]string{"join", "users", "--on", "id", "--as", "user"}, "{\"id\":\"u1\"}\n", "\"user\":{\"name\":\"Ada\"}"},
		{[]string{"scan", "users"}, "", "u1\t{\"name\":\"Ada\"}\n"},
		{[]string{"count", "users"}, "", "1\n"},
		{[]string{"collections"}, "", "users\n"},
		{[]string{"info"}, "", "storage_format_version: 1\ncollections: 1\n"},
		{[]string{"stats"}, "", "disk_used: "},
	}
}

func TestCLIReadsLeaveDatabaseUntouched(t *testing.T) {
	for _, seed := range []string{"wal", "sst"} {
		t.Run(seed, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			args := []string{"put", "users", "u1", `{"name":"Ada"}`, "--sync=false"}
			input := ""
			if seed == "sst" {
				args = []string{"import", "users", "-i", "kv"}
				input = "u1\t{\"name\":\"Ada\"}\n"
			}
			if out, stderr, code := run(t, db, input, args...); out != "" || stderr != "" || code != 0 {
				t.Fatalf("seed out=%q stderr=%q code=%d", out, stderr, code)
			}
			before := databaseSnapshot(t, db)
			var writes atomic.Int64
			originalFS := vfs.Default
			vfs.Default = errorfs.Wrap(originalFS, errorfs.InjectorFunc(func(op errorfs.Op) error {
				if op.Kind.ReadOrWrite() == errorfs.OpIsWrite && op.Kind != errorfs.OpLock && op.Kind != errorfs.OpFileClose {
					writes.Add(1)
				}
				return nil
			}))
			t.Cleanup(func() { vfs.Default = originalFS })
			for _, command := range readCommands() {
				t.Run(command.args[0], func(t *testing.T) {
					for range 2 {
						out, stderr, code := run(t, db, command.input, command.args...)
						if !strings.Contains(out, command.want) || stderr != "" || code != 0 {
							t.Fatalf("out=%q stderr=%q code=%d", out, stderr, code)
						}
						if after := databaseSnapshot(t, db); !reflect.DeepEqual(before, after) {
							t.Fatal("database file names, contents or metadata changed")
						}
						if n := writes.Load(); n != 0 {
							t.Fatalf("read commands performed %d write operations", n)
						}
					}
				})
			}
		})
	}
}

func databaseSnapshot(t *testing.T, path string) map[string]any {
	t.Helper()
	files := make(map[string]any)
	err := filepath.WalkDir(path, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		mtime := info.ModTime()
		// Pebble's Unix lock truncates the empty LOCK file on every open.
		if entry.Name() == "LOCK" {
			mtime = time.Time{}
		}
		rel, err := filepath.Rel(path, name)
		if err != nil {
			return err
		}
		var contents []byte
		if !entry.IsDir() {
			contents, err = os.ReadFile(name)
			if err != nil {
				return err
			}
		}
		files[rel] = struct {
			size    int64
			mtime   time.Time
			mode    fs.FileMode
			content [32]byte
		}{info.Size(), mtime, info.Mode(), sha256.Sum256(contents)}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestCLIReadOpenErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		want string
	}{
		{"missing", "database does not exist: db"},
		{"empty-directory", fmt.Sprintf("%v: db", pebble.ErrDBDoesNotExist)},
		{"foreign-directory", fmt.Sprintf("%v: db", pebble.ErrDBDoesNotExist)},
		{"uninitialized", store.ErrUninitialized.Error()},
		{"unmarked", store.ErrUnmarkedDatabase.Error()},
		{"unsupported", `unsupported storage format version "2"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			switch tc.name {
			case "missing":
			case "empty-directory", "foreign-directory":
				if err := os.Mkdir("db", 0o755); err != nil {
					t.Fatal(err)
				}
				if tc.name == "foreign-directory" {
					if err := os.WriteFile("db/foreign", []byte("data"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			default:
				db, err := pebble.Open("db", &pebble.Options{})
				if err != nil {
					t.Fatal(err)
				}
				switch tc.name {
				case "unmarked":
					err = db.Set(keyenc.DataKey("users", []byte("u1")), []byte("value"), pebble.Sync)
				case "unsupported":
					err = db.Set(keyenc.MetadataKey("format-version"), []byte("2"), pebble.Sync)
				}
				closeErr := db.Close()
				if err != nil || closeErr != nil {
					t.Fatalf("seed err=%v close=%v", err, closeErr)
				}
			}
			for _, command := range readCommands() {
				t.Run(command.args[0], func(t *testing.T) {
					out, stderr, code := run(t, "db", command.input, command.args...)
					if want := "pbl: " + tc.want + "\n"; out != "" || stderr != want || code != 5 {
						t.Fatalf("out=%q stderr=%q code=%d; want stderr=%q code=5", out, stderr, code, want)
					}
				})
			}
		})
	}
}
