package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestOutputProjectionFlagsRemoved(t *testing.T) {
	for _, tc := range []struct {
		args []string
		flag string
	}{
		{[]string{"get", "users", "a"}, "no-newline"},
		{[]string{"get", "users", "a"}, "with-key"},
		{[]string{"get-many", "users"}, "with-key"},
		{[]string{"scan", "users"}, "with-key"},
		{[]string{"scan", "users"}, "keys-only"},
		{[]string{"scan", "users"}, "values-only"},
	} {
		for _, value := range []string{"true", "false"} {
			t.Run(tc.args[0]+" "+tc.flag+"="+value, func(t *testing.T) {
				args := append(append([]string{}, tc.args...), "--"+tc.flag+"="+value)
				out, stderr, code := run(t, filepath.Join(t.TempDir(), "db"), "", args...)
				if code != 3 || out != "" || !strings.Contains(stderr, "unknown flag: --"+tc.flag) {
					t.Fatalf("out=%q stderr=%q code=%d", out, stderr, code)
				}
			})
		}
	}
}

func TestRawOutputRejectsMissingNull(t *testing.T) {
	for _, args := range [][]string{{"get", "users", "a"}, {"get-many", "users"}} {
		args = append(args, "-o", "raw", "--missing", "null")
		out, stderr, code := run(t, filepath.Join(t.TempDir(), "absent"), "a\n", args...)
		want := "pbl: " + args[0] + ": --missing null requires --output-format line, kv, ndjson or keyed-ndjson\n"
		if code != 3 || out != "" || stderr != want {
			t.Fatalf("out=%q stderr=%q code=%d want=%q", out, stderr, code, want)
		}
	}
}

func TestOutputFormatBytes(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	value := "\x00\xff\t\r\n"
	for _, key := range []string{"a", "b"} {
		if out, stderr, code := run(t, db, value, "put", "binary", key, "--stdin"); code != 0 || out != "" || stderr != "" {
			t.Fatalf("put: out=%q stderr=%q code=%d", out, stderr, code)
		}
	}
	for _, tc := range []struct {
		args        []string
		stdin, want string
	}{
		{[]string{"get", "binary", "a", "-o", "raw"}, "", value},
		{[]string{"get", "binary", "a", "-o", "line"}, "", value + "\n"},
		{[]string{"get", "binary", "a", "-o", "kv"}, "", "a\t" + value + "\n"},
		{[]string{"get-many", "binary", "-o", "raw"}, "b\na\n", value + value},
		{[]string{"get-many", "binary", "-o", "line"}, "b\na\n", value + "\n" + value + "\n"},
		{[]string{"get-many", "binary", "-o", "raw", "--missing", "skip"}, "missing\na\n", value},
		{[]string{"scan", "binary", "-o", "raw"}, "", value + value},
		{[]string{"scan", "binary", "-o", "line"}, "", value + "\n" + value + "\n"},
		{[]string{"scan", "binary", "-o", "keys"}, "", "a\nb\n"},
		{[]string{"scan", "binary", "-o", "frame"}, "", "P 1 5\na" + value + "P 1 5\nb" + value},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, stderr, code := run(t, db, tc.stdin, tc.args...)
			if code != 0 || stderr != "" || out != tc.want {
				t.Fatalf("out=%q stderr=%q code=%d want=%q", out, stderr, code, tc.want)
			}
		})
	}
}
