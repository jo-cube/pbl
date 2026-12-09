package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jo-cube/pbl/internal/store"
)

func TestCompactSuccess(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	for _, args := range [][]string{
		{"put", "users", "key", "value"},
		{"del", "users", "key"},
		{"compact", "users"},
		{"compact", "absent"},
		{"drop", "users"},
		{"compact", "users"},
	} {
		if out, stderr, code := run(t, db, "", args...); out != "" || stderr != "" || code != 0 {
			t.Fatalf("%v: out=%q stderr=%q code=%d", args, out, stderr, code)
		}
	}
	t.Setenv("PBL_DB", db)
	var out, stderr bytes.Buffer
	if code := Main([]string{"compact", "users"}, strings.NewReader(""), &out, &stderr); out.Len() != 0 || stderr.Len() != 0 || code != 0 {
		t.Fatalf("compact: out=%q stderr=%q code=%d", &out, &stderr, code)
	}
	if got, stderr, code := run(t, db, "", "collections"); got != "" || stderr != "" || code != 0 {
		t.Fatalf("collections: out=%q stderr=%q code=%d", got, stderr, code)
	}
}

func TestCompactUsageErrorsBeforeOpen(t *testing.T) {
	db := filepath.Join(t.TempDir(), "missing")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "expected 1 argument(s), got 0"},
		{[]string{"one", "two"}, "expected 1 argument(s), got 2"},
		{[]string{""}, "collection name is required"},
		{[]string{"bad/name"}, "invalid collection name"},
		{[]string{"\xff"}, "collection name must be UTF-8"},
		{[]string{"users", "--sync"}, "unknown flag: --sync"},
	} {
		if out, stderr, code := run(t, db, "", append([]string{"compact"}, tc.args...)...); out != "" || code != 3 || !strings.Contains(stderr, tc.want) {
			t.Fatalf("%v: out=%q stderr=%q code=%d; want %q", tc.args, out, stderr, code, tc.want)
		}
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("database created by invalid command: %v", err)
	}
}

func TestCompactOpenErrors(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	if out, stderr, code := run(t, db, "", "compact", "users"); out != "" || code != 5 || !strings.Contains(stderr, "database does not exist") {
		t.Fatalf("missing: out=%q stderr=%q code=%d", out, stderr, code)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("missing database created: %v", err)
	}
	s, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if out, stderr, code := run(t, db, "", "compact", "users"); out != "" || code != 5 || !strings.Contains(stderr, "lock held") {
		t.Fatalf("busy: out=%q stderr=%q code=%d", out, stderr, code)
	}
}
