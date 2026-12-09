package app

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jo-cube/pbl/internal/store"
)

func TestBulkBadInputKeepsCommittedBatches(t *testing.T) {
	for _, tc := range []struct {
		name, input, state string
		args               []string
	}{
		{"import", "c\tC\n\tbad\n", "a\tA\nb\tB\nc\tC\n", []string{"import", "users", "-i", "kv"}},
		{"apply", "c\t1\tC\nbad\n", "a\tA\nb\tB\nc\tC\n", []string{"apply", "users", "-i", "kcat"}},
		{"del-many", "a\n\n", "b\tB\n", []string{"del-many", "users"}},
	} {
		for _, flag := range []string{"--sync=false", "--sync"} {
			t.Run(tc.name+"/"+flag, func(t *testing.T) {
				db := filepath.Join(t.TempDir(), "db")
				if _, stderr, code := run(t, db, "a\tA\nb\tB\n", "import", "users", "-i", "kv"); code != 0 {
					t.Fatalf("setup code=%d stderr=%q", code, stderr)
				}
				args := append(append([]string{}, tc.args...), "--batch-size", "1", flag)
				out, stderr, code := run(t, db, tc.input, args...)
				if out != "" || code != 4 || !strings.HasSuffix(stderr, "; 1 batch already committed\n") {
					t.Fatalf("out=%q stderr=%q code=%d", out, stderr, code)
				}
				if out, stderr, code := run(t, db, "", "scan", "users"); out != tc.state || code != 0 {
					t.Errorf("stored state=%q stderr=%q code=%d; want %q", out, stderr, code, tc.state)
				}
			})
		}
	}
}

func TestBulkKilledImportKeepsInputPrefix(t *testing.T) {
	if db := os.Getenv("PBL_KILL_HELPER_DB"); db != "" {
		os.Exit(Main([]string{"--db", db, "import", "users", "-i", "kv", "--batch-size", "100"}, os.Stdin, os.Stdout, os.Stderr))
	}
	const records = 300_000
	key := func(i int) string { return fmt.Sprintf("k%08d", i*7919%records) }
	value := strings.Repeat("v", 160)
	for _, killAt := range []int{records / 3, records * 2 / 3} {
		t.Run(fmt.Sprint(killAt), func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBulkKilledImportKeepsInputPrefix$")
			cmd.Env = append(os.Environ(), "PBL_KILL_HELPER_DB="+db)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			w := bufio.NewWriter(stdin)
			for i := range killAt {
				if _, err := fmt.Fprintf(w, "%s\t%s\n", key(i), value); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.Flush(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil || !strings.Contains(err.Error(), "killed") {
				t.Fatalf("child err=%v stderr=%q", err, &stderr)
			}
			_ = stdin.Close()

			s, err := store.OpenExisting(db)
			if err != nil {
				t.Fatalf("reopen: %v", err)
			}
			defer s.Close()
			if collections, err := s.ListCollections(); err != nil || !slices.Equal(collections, []string{"users"}) {
				t.Fatalf("collections=%q err=%v", collections, err)
			}
			var stored []string
			if err := s.Scan("users", store.ScanOptions{}, func(rec store.Record) error {
				if string(rec.Value) != value {
					return fmt.Errorf("key %q: wrong value", rec.Key)
				}
				stored = append(stored, string(rec.Key))
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			want := make([]string, len(stored))
			for i := range want {
				want[i] = key(i)
			}
			slices.Sort(want)
			if !slices.Equal(stored, want) {
				t.Fatalf("stored %d records are not the first %d input records", len(stored), len(stored))
			}
			t.Logf("killed after %d input records; %d stored", killAt, len(stored))
		})
	}
}
