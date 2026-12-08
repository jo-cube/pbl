package app

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/jo-cube/pbl/internal/codec"
)

func TestCLIContextualErrors(t *testing.T) {
	cases := []struct {
		name, input string
		args        []string
		out, stderr string
		code        int
	}{
		{
			name:   "missing key",
			args:   []string{"get", "users", "absent"},
			stderr: "pbl: get \"users\": key \"absent\" not found\n", code: 2,
		},
		{
			name:   "quoted key",
			args:   []string{"get", "users", "a\"\n"},
			stderr: "pbl: get \"users\": key \"a\\\"\\n\" not found\n", code: 2,
		},
		{
			name:   "long key",
			args:   []string{"get", "users", strings.Repeat("x", 65)},
			stderr: "pbl: get \"users\": key \"" + strings.Repeat("x", 64) + "...\" not found\n", code: 2,
		},
		{
			name: "partial lookup", input: "present\nabsent\n",
			args: []string{"get-many", "users", "--missing", "error"}, out: "Ada\n",
			stderr: "pbl: get-many \"users\": line 2: key \"absent\" not found; stdout is incomplete\n", code: 6,
		},
		{
			name: "membership", input: "absent\n",
			args:   []string{"get-many", "users", "--missing", "error"},
			stderr: "pbl: get-many \"users\": line 1: key \"absent\" not found\n", code: 2,
		},
		{
			name: "missing join", input: "{\"id\":\"absent\"}\n",
			args:   []string{"join", "users", "--on", "id", "--as", "user", "--missing", "error"},
			stderr: "pbl: join \"users\": line 1: key \"absent\" not found\n", code: 2,
		},
		{
			name: "invalid stored JSON", input: "{\"id\":\"absent\"}\n{\"id\":\"present\"}\n",
			args:   []string{"join", "users", "--on", "id", "--as", "user", "--missing", "skip"},
			stderr: "pbl: join \"users\": line 2: stored value for key \"present\" is not valid JSON\n", code: 4,
		},
		{
			name: "uncommitted import", input: "a\tA\nbroken\n",
			args:   []string{"import", "users", "--input-format", "kv"},
			stderr: "pbl: import \"users\": line 2: missing tab\n", code: 4,
		},
		{
			name: "one committed batch", input: "a\tA\nbroken\n",
			args:   []string{"import", "users", "--input-format", "kv", "--batch-size", "1"},
			stderr: "pbl: import \"users\": line 2: missing tab; 1 batch already committed\n", code: 4,
		},
		{
			name: "two committed batches", input: "a\tA\nb\tB\nbroken\n",
			args:   []string{"import", "users", "--input-format", "kv", "--batch-size", "1"},
			stderr: "pbl: import \"users\": line 3: missing tab; 2 batches already committed\n", code: 4,
		},
		{
			name: "committed deletes", input: "present\n\n",
			args:   []string{"del-many", "users", "--batch-size", "1"},
			stderr: "pbl: del-many \"users\": line 2: empty key; 1 batch already committed\n", code: 4,
		},
		{
			name: "committed apply", input: "P 1 1\naAbroken\n",
			args:   []string{"apply", "users", "--input-format", "frame", "--batch-size", "1"},
			stderr: "pbl: apply \"users\": record 2: unknown operation; 1 batch already committed\n", code: 4,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			if _, stderr, code := run(t, db, "", "put", "users", "present", "Ada"); code != 0 {
				t.Fatalf("setup code=%d stderr=%q", code, stderr)
			}
			out, stderr, code := run(t, db, tc.input, tc.args...)
			if out != tc.out || stderr != tc.stderr || code != tc.code {
				t.Errorf("out=%q stderr=%q code=%d; want out=%q stderr=%q code=%d", out, stderr, code, tc.out, tc.stderr, tc.code)
			}
		})
	}
}

func TestCLIInputReadErrorContext(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	if _, stderr, code := run(t, db, "", "put", "users", "present", "Ada"); code != 0 {
		t.Fatalf("setup code=%d stderr=%q", code, stderr)
	}
	cases := []struct {
		input, command string
		args           []string
	}{
		{"a\tA\n", "import", []string{"import", "users", "--input-format", "kv", "--batch-size", "1"}},
		{"{\"id\":\"a\"}\n", "import", []string{"import", "users", "--input-format", "ndjson", "--key-field", "id", "--batch-size", "1"}},
		{"a\n", "import", []string{"import", "users", "--input-format", "line", "--batch-size", "1"}},
		{"absent\n", "get-many", []string{"get-many", "users"}},
	}
	for _, tc := range cases {
		var out, stderr bytes.Buffer
		input := io.MultiReader(strings.NewReader(tc.input), iotest.ErrReader(codec.ErrRecordTooLarge))
		args := append([]string{"--db", db}, tc.args...)
		code := Main(args, input, &out, &stderr)
		want := "pbl: " + tc.command + " \"users\": line 2: " + codec.ErrRecordTooLarge.Error()
		if tc.command == "import" {
			want += "; 1 batch already committed"
		}
		if code != 4 || out.Len() != 0 || stderr.String() != want+"\n" {
			t.Errorf("%v out=%q stderr=%q code=%d; want %q", tc.args, &out, &stderr, code, want)
		}
	}
}
