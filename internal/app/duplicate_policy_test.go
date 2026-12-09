package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportDuplicatePolicy(t *testing.T) {
	for _, tc := range []struct {
		name, format, seed, input, first, last string
		args                                   []string
		batchSize                              string
	}{
		{"kv same batch", "kv", "", "a\tfirst\na\tlast\n", "a\tfirst\n", "a\tlast\n", nil, "1000"},
		{"kv across batches", "kv", "", "a\tfirst\na\tlast\n", "a\tfirst\n", "a\tlast\n", nil, "1"},
		{"kv stored", "kv", "a\tstored\n", "a\tfirst\na\tlast\n", "a\tfirst\n", "a\tlast\n", nil, "1"},
		{"line same batch", "line", "", "a\na\n", "a\ta\n", "a\ta\n", nil, "1000"},
		{"line across batches", "line", "", "a\na\n", "a\ta\n", "a\ta\n", nil, "1"},
		{"ndjson same batch", "ndjson", "", "{\"id\":\"a\",\"v\":1}\n{\"id\":\"a\",\"v\":2}\n", "a\t{\"id\":\"a\",\"v\":1}\n", "a\t{\"id\":\"a\",\"v\":2}\n", []string{"--key-field", "id"}, "1000"},
		{"ndjson across batches", "ndjson", "", "{\"id\":\"a\",\"v\":1}\n{\"id\":\"a\",\"v\":2}\n", "a\t{\"id\":\"a\",\"v\":1}\n", "a\t{\"id\":\"a\",\"v\":2}\n", []string{"--key-field", "id"}, "1"},
		{"raw new", "raw", "", "new", "a\tnew\n", "a\tnew\n", []string{"--key", "a"}, ""},
		{"raw stored", "raw", "a\tstored\n", "new", "a\tnew\n", "a\tnew\n", []string{"--key", "a"}, ""},
	} {
		for _, policy := range []string{"", "replace", "keep", "error"} {
			t.Run(tc.name+"/"+policy, func(t *testing.T) {
				db := filepath.Join(t.TempDir(), "db")
				if tc.seed != "" {
					if _, stderr, code := run(t, db, tc.seed, "import", "users", "-i", "kv"); code != 0 {
						t.Fatalf("setup code=%d stderr=%q", code, stderr)
					}
				}
				args := append([]string{"--db", db, "import", "users", "-i", tc.format}, tc.args...)
				if tc.batchSize != "" {
					args = append(args, "--batch-size", tc.batchSize)
				}
				if policy != "" {
					args = append(args, "--duplicates", policy)
				}
				input := strings.NewReader(tc.input)
				var stdout, stderr bytes.Buffer
				code := Main(args, input, &stdout, &stderr)
				wantState, wantCode, wantError := tc.last, 0, ""
				if policy == "keep" {
					wantState = tc.first
					if tc.seed != "" {
						wantState = tc.seed
					}
				}
				if policy == "error" && (tc.format != "raw" || tc.seed != "") {
					wantState, wantCode = tc.seed, 4
					wantError = "pbl: import \"users\": "
					if tc.format == "raw" {
						wantError += "duplicate key\n"
					} else if tc.seed != "" {
						wantError += "line 1: duplicate key\n"
					} else {
						wantError += "line 2: duplicate key"
						if tc.batchSize == "1" {
							wantState = tc.first
							wantError += "; 1 batch already committed"
						}
						wantError += "\n"
					}
				}
				if code != wantCode || stdout.Len() != 0 || stderr.String() != wantError {
					t.Errorf("code=%d out=%q stderr=%q; want code=%d stderr=%q", code, &stdout, &stderr, wantCode, wantError)
				}
				if tc.format == "raw" {
					wantUnread := 0
					if tc.seed != "" && (policy == "keep" || policy == "error") {
						wantUnread = len(tc.input)
					}
					if input.Len() != wantUnread {
						t.Errorf("unread stdin bytes=%d; want %d", input.Len(), wantUnread)
					}
				}
				if out, stderr, code := run(t, db, "", "scan", "users"); code != 0 || stderr != "" || out != wantState {
					t.Errorf("state=%q stderr=%q code=%d; want %q", out, stderr, code, wantState)
				}
			})
		}
	}
}

func TestImportDuplicatePolicyFlags(t *testing.T) {
	c := &cli{}
	cmd := c.importCommand()
	if flag := cmd.Flags().Lookup("duplicates"); flag == nil || flag.DefValue != "replace" {
		t.Errorf("duplicates flag=%+v; want default replace", flag)
	}
	for _, tc := range []struct {
		args   []string
		stderr string
	}{
		{[]string{"--duplicates", "x"}, "pbl: import: invalid --duplicates \"x\"; choose replace, keep or error\n"},
		{[]string{"--duplicates="}, "pbl: import: invalid --duplicates \"\"; choose replace, keep or error\n"},
		{[]string{"--ignore-duplicates"}, "pbl: unknown flag: --ignore-duplicates\n"},
		{[]string{"--fail-on-duplicate"}, "pbl: unknown flag: --fail-on-duplicate\n"},
	} {
		db := filepath.Join(t.TempDir(), "db")
		args := append([]string{"import", "users", "-i", "kv"}, tc.args...)
		if out, stderr, code := run(t, db, "", args...); code != 3 || out != "" || stderr != tc.stderr {
			t.Errorf("%v code=%d out=%q stderr=%q; want %q", args, code, out, stderr, tc.stderr)
		}
		if _, err := os.Stat(db); !os.IsNotExist(err) {
			t.Errorf("invalid flags created database: %v", err)
		}
	}
}
