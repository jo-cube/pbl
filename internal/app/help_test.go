package app

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHelpUnknown(t *testing.T) {
	for _, args := range [][]string{{"help", "unknown"}, {"help", "get", "unknown"}, {"unknown"}} {
		t.Run(strings.Join(args, "/"), func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := Main(args, strings.NewReader(""), &out, &stderr)
			if code != codeUsage || out.Len() != 0 || !strings.Contains(stderr.String(), "unknown command") {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), stderr.String())
			}
		})
	}
}

var updateHelp = flag.Bool("update", false, "rewrite help golden files")

var helpCommands = []string{
	"apply", "checkpoint", "collections", "compact", "count", "del", "del-many", "drop", "exists", "get",
	"get-many", "import", "info", "init", "join", "put", "scan", "stats",
}

func TestHelpGolden(t *testing.T) {
	for _, name := range append([]string{"root"}, helpCommands...) {
		t.Run(name, func(t *testing.T) {
			args := []string{"--help"}
			helpArgs := []string{"help"}
			if name != "root" {
				args = []string{name, "--help"}
				helpArgs = append(helpArgs, name)
			}
			t.Setenv("PBL_DB", "")
			var out, stderr bytes.Buffer
			if code := Main(args, strings.NewReader(""), &out, &stderr); code != 0 || stderr.Len() != 0 {
				t.Fatalf("code=%d stderr=%q", code, stderr.String())
			}
			limit := 45
			if name == "root" {
				limit = 60
			}
			if lines := bytes.Count(out.Bytes(), []byte("\n")); lines > limit {
				t.Fatalf("help has %d lines; limit is %d", lines, limit)
			}
			for i, line := range strings.Split(out.String(), "\n") {
				if width := utf8.RuneCountInString(line); width > 80 {
					t.Errorf("help line %d has %d columns; limit is 80: %q", i+1, width, line)
				}
			}

			path := filepath.Join("testdata", "help", name+".txt")
			if *updateHelp {
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, out.Bytes(), 0644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out.Bytes(), want) {
				t.Fatalf("help differs from %s; run go test ./internal/app -run TestHelpGolden -update to refresh", path)
			}
			t.Setenv("PBL_DB", filepath.Join(t.TempDir(), "unused-db"))
			t.Setenv("COLUMNS", "20")
			t.Setenv("TERM", "dumb")
			for _, call := range [][]string{args, helpArgs} {
				out.Reset()
				stderr.Reset()
				if code := Main(call, strings.NewReader(""), &out, &stderr); code != 0 || stderr.Len() != 0 || !bytes.Equal(out.Bytes(), want) {
					t.Fatalf("%v: code=%d stdout=%q stderr=%q", call, code, out.String(), stderr.String())
				}
			}
		})
	}
}
