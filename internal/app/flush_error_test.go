package app

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

type flushErrorWriter struct{ written int }

func (w flushErrorWriter) Write([]byte) (int, error) {
	return w.written, errors.New("flush failed")
}

func TestFinalFlushPreservesFirstError(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	if _, stderr, code := run(t, db, "", "put", "users", "hit", "value"); code != 0 {
		t.Fatalf("setup code=%d stderr=%q", code, stderr)
	}
	for _, tc := range []struct {
		name, input, diagnostic string
		written, code           int
		quiet                   bool
	}{
		{"missing", "hit\nmiss\n", "pbl: get-many \"users\": line 2: key \"miss\" not found; writing stdout: flush failed\n", 0, 2, false},
		{"bad input", "hit\n\n", "pbl: get-many \"users\": line 2: empty key; writing stdout: flush failed\n", 0, 4, false},
		{"flush only", "hit\n", "pbl: flush failed\n", 0, 1, false},
		{"partial missing", "hit\nmiss\n", "pbl: get-many \"users\": line 2: key \"miss\" not found; writing stdout: flush failed; stdout is incomplete\n", 1, 6, false},
		{"partial flush", "hit\n", "pbl: flush failed; stdout is incomplete\n", 1, 6, false},
		{"quiet", "hit\nmiss\n", "", 0, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"--db", db, "get-many", "users", "--missing", "error"}
			if tc.quiet {
				args = append(args, "--quiet")
			}
			var stderr bytes.Buffer
			code := Main(args, strings.NewReader(tc.input), flushErrorWriter{tc.written}, &stderr)
			if code != tc.code || stderr.String() != tc.diagnostic {
				t.Errorf("code=%d stderr=%q; want code=%d stderr=%q", code, stderr.String(), tc.code, tc.diagnostic)
			}
		})
	}
}
