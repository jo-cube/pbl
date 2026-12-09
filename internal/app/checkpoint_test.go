package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jo-cube/pbl/internal/store"
)

func TestCheckpointArguments(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	alias := filepath.Join(dir, "alias")
	if err := os.MkdirAll(filepath.Join(source, "child"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, alias); err != nil {
		t.Fatal(err)
	}
	childAlias := filepath.Join(dir, "child-alias")
	if err := os.Symlink(filepath.Join(source, "child"), childAlias); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(dir, "dangling")
	if err := os.Symlink(filepath.Join(dir, "absent"), dangling); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"missing", nil, "expected 1 argument(s), got 0"},
		{"extra", []string{"one", "two"}, "expected 1 argument(s), got 2"},
		{"empty", []string{""}, "destination is required"},
		{"same", []string{source}, "already exists"},
		{"directory", []string{dir}, "already exists"},
		{"file", []string{file}, "already exists"},
		{"dangling symlink", []string{dangling}, "already exists"},
		{"source alias", []string{alias}, "already exists"},
		{"child", []string{filepath.Join(source, "new")}, "must be outside"},
		{"missing parents", []string{filepath.Join(source, "new", "nested")}, "must be outside"},
		{"alias child", []string{filepath.Join(alias, "new")}, "must be outside"},
		{"dot dot", []string{source + "/child/../new"}, "must be outside"},
		{"symlink dot dot", []string{alias + "/child/../new"}, "must be outside"},
		{"symlink parent", []string{childAlias + "/../new"}, "must be outside"},
		{"unknown flag", []string{"--sync"}, "unknown flag: --sync"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, code := run(t, source, "", append([]string{"checkpoint"}, tc.args...)...)
			if out != "" || code != 3 || !strings.Contains(stderr, tc.want) {
				t.Fatalf("out=%q stderr=%q code=%d; want usage error %q", out, stderr, code, tc.want)
			}
		})
	}
	// The source is an uninitialized directory: an attempted open would fail
	// with a storage error. Validation must leave its contents untouched.
	entries, err := os.ReadDir(source)
	if err != nil || len(entries) != 1 || entries[0].Name() != "child" {
		t.Fatalf("source entries=%v err=%v", entries, err)
	}
}

func TestCheckpointSourceErrors(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	dest := filepath.Join(dir, "copy")
	if out, stderr, code := run(t, source, "", "checkpoint", dest); out != "" || code != 5 || !strings.Contains(stderr, "database does not exist") {
		t.Fatalf("missing source: out=%q stderr=%q code=%d", out, stderr, code)
	}
	s, err := store.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	if out, stderr, code := run(t, source, "", "checkpoint", dest); out != "" || code != 5 || !strings.Contains(stderr, "lock held") {
		t.Fatalf("busy source: out=%q stderr=%q code=%d", out, stderr, code)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatalf("destination exists after failed open: %v", err)
	}
}

func TestCheckpointReplayedWrites(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	dest := filepath.Join(dir, "snapshots", "copy")
	for _, name := range []string{"a", "bb"} {
		if out, stderr, code := run(t, source, "\xff\x00value\n", "put", name, "key", "--stdin", "--sync=false"); out != "" || stderr != "" || code != 0 {
			t.Fatalf("put: out=%q stderr=%q code=%d", out, stderr, code)
		}
	}
	t.Setenv("PBL_DB", source)
	var out, stderr bytes.Buffer
	if code := Main([]string{"checkpoint", dest}, strings.NewReader(""), &out, &stderr); out.Len() != 0 || stderr.Len() != 0 || code != 0 {
		t.Fatalf("checkpoint: out=%q stderr=%q code=%d", &out, &stderr, code)
	}
	for _, name := range []string{"a", "bb"} {
		want, stderr, code := run(t, source, "", "scan", name, "-o", "frame")
		if stderr != "" || code != 0 {
			t.Fatalf("source scan: stderr=%q code=%d", stderr, code)
		}
		if got, stderr, code := run(t, dest, "", "scan", name, "-o", "frame"); got != want || stderr != "" || code != 0 {
			t.Fatalf("copy scan: out=%q stderr=%q code=%d; want %q", got, stderr, code, want)
		}
	}
	if _, stderr, code := run(t, dest, "", "info"); stderr != "" || code != 0 {
		t.Fatalf("info: stderr=%q code=%d", stderr, code)
	}
	if _, stderr, code := run(t, dest, "", "put", "a", "copy-only", "new"); stderr != "" || code != 0 {
		t.Fatalf("copy put: stderr=%q code=%d", stderr, code)
	}
	if _, stderr, code := run(t, source, "", "get", "a", "copy-only"); code != 2 {
		t.Fatalf("source changed: stderr=%q code=%d", stderr, code)
	}
}

func TestCheckpointFailureCleanup(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	parent := filepath.Join(dir, "backups")
	dest := filepath.Join(parent, "copy")
	if _, stderr, code := run(t, source, "", "put", "a", "key", "value"); code != 0 {
		t.Fatalf("setup: stderr=%q code=%d", stderr, code)
	}
	if err := os.Mkdir(parent, 0755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(parent, "keep")
	if err := os.WriteFile(sentinel, []byte("untouched"), 0644); err != nil {
		t.Fatal(err)
	}
	var options, saved string
	var out, stderr bytes.Buffer
	c := &cli{stdout: &out, stderr: &stderr, beforeCheckpoint: func() {
		matches, err := filepath.Glob(filepath.Join(source, "OPTIONS-*"))
		if err != nil || len(matches) != 1 {
			t.Fatalf("OPTIONS=%v err=%v", matches, err)
		}
		options, saved = matches[0], filepath.Join(dir, "saved-options")
		if err := os.Rename(options, saved); err != nil {
			t.Fatal(err)
		}
	}}
	cmd := c.command()
	cmd.SetArgs([]string{"-d", source, "checkpoint", dest})
	cmd.SetOut(&out)
	cmd.SetErr(&stderr)
	err := cmd.Execute()
	if options != "" {
		if restoreErr := os.Rename(saved, options); restoreErr != nil {
			t.Fatal(restoreErr)
		}
	}
	if err == nil || exitCode(err) != 5 || !errors.Is(err, os.ErrNotExist) || c.closeErr != nil || out.Len() != 0 {
		t.Fatalf("err=%v close=%v out=%q", err, c.closeErr, &out)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatalf("partial destination remains: %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 || entries[0].Name() != "keep" {
		t.Fatalf("parent entries=%v err=%v", entries, err)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "untouched" {
		t.Fatalf("sentinel=%q err=%v", got, err)
	}
	if got, stderr, code := run(t, source, "", "get", "a", "key"); got != "value\n" || stderr != "" || code != 0 {
		t.Fatalf("source after failure: out=%q stderr=%q code=%d", got, stderr, code)
	}
}
