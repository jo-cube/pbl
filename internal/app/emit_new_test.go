package app

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportEmitNewPolicies(t *testing.T) {
	for _, batch := range []string{"1000", "2"} {
		for _, policy := range []string{"keep", "replace", "error"} {
			t.Run(batch+"/"+policy, func(t *testing.T) {
				db := filepath.Join(t.TempDir(), "db")
				input := "b\tfirst\na\tA\nb\tlast\nc\tC\n"
				wantOut, wantState, wantCode := "b\tfirst\na\tA\nc\tC\n", "a\tA\nb\tfirst\nc\tC\n", 0
				if policy == "replace" {
					wantState = "a\tA\nb\tlast\nc\tC\n"
				}
				if policy == "error" {
					wantOut, wantState, wantCode = "b\tfirst\na\tA\n", "", 6
					if batch == "2" {
						wantState = "a\tA\nb\tfirst\n"
					}
				}
				out, stderr, code := run(t, db, input, "import", "c", "-i", "kv", "--duplicates", policy, "--batch-size", batch, "--emit-new")
				if out != wantOut || code != wantCode || (wantCode == 0 && stderr != "") || (wantCode == 6 && !strings.Contains(stderr, "duplicate key")) {
					t.Fatalf("code=%d out=%q stderr=%q; want %d %q", code, out, stderr, wantCode, wantOut)
				}
				assertEmitState(t, db, wantState)
			})
		}
	}
}

func TestImportEmitNewStored(t *testing.T) {
	for _, policy := range []string{"keep", "replace", "error"} {
		t.Run(policy, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			if _, stderr, code := run(t, db, "a\tstored\n", "import", "c", "-i", "kv"); code != 0 {
				t.Fatalf("seed code=%d stderr=%q", code, stderr)
			}
			wantOut, wantState, wantCode := "b\tB\n", "a\tstored\nb\tB\n", 0
			if policy == "replace" {
				wantState = "a\tlast\nb\tB\n"
			}
			if policy == "error" {
				wantOut, wantState, wantCode = "", "a\tstored\n", 4
			}
			out, stderr, code := run(t, db, "a\tfirst\nb\tB\na\tlast\n", "import", "c", "-i", "kv", "--duplicates", policy, "--emit-new")
			if code != wantCode || out != wantOut || (wantCode == 0 && stderr != "") {
				t.Fatalf("code=%d out=%q stderr=%q; want %d %q", code, out, stderr, wantCode, wantOut)
			}
			assertEmitState(t, db, wantState)
		})
	}
}

func TestImportEmitNewFormats(t *testing.T) {
	for _, tc := range []struct {
		name, input, output, state string
		args                       []string
	}{
		{"kv", "z\t\x00\tV\r\na\tA", "z\t\x00\tV\na\tA\n", "a\tA\nz\t\x00\tV\n", nil},
		{"line", "z\r\na", "z\na\n", "a\ta\nz\tz\n", nil},
		{"line numbers", "same\nsame", "same\nsame\n", "1\tsame\n2\tsame\n", []string{"--key-mode", "line-number"}},
		{"ndjson", " {\"id\":\"z\", \"n\":1} \r\n{\"id\":\"a\"}", " {\"id\":\"z\", \"n\":1} \n{\"id\":\"a\"}\n", "a\t{\"id\":\"a\"}\nz\t {\"id\":\"z\", \"n\":1} \n", []string{"--key-field", "id"}},
		{"frame", "P 03 03\nz\x00\n\xff\t\nP 1 0\na", "P 3 3\nz\x00\n\xff\t\nP 1 0\na", "a\t\nz\x00\n\t\xff\t\n\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			format := strings.Fields(tc.name)[0]
			db := filepath.Join(t.TempDir(), "db")
			args := append([]string{"import", "c", "-i", format, "--emit-new"}, tc.args...)
			out, stderr, code := run(t, db, tc.input, args...)
			if code != 0 || out != tc.output || stderr != "" {
				t.Fatalf("code=%d out=%q stderr=%q; want %q", code, out, stderr, tc.output)
			}
			assertEmitState(t, db, tc.state)
		})
	}
}

func TestImportEmitNewRaw(t *testing.T) {
	for _, policy := range []string{"keep", "replace", "error"} {
		for _, stored := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stored=%v", policy, stored), func(t *testing.T) {
				db := filepath.Join(t.TempDir(), "db")
				if stored {
					if _, stderr, code := run(t, db, "a\told\n", "import", "c", "-i", "kv"); code != 0 {
						t.Fatalf("seed code=%d stderr=%q", code, stderr)
					}
				}
				payload := "\x00\xff\r\nraw\n"
				input := strings.NewReader(payload)
				var out, stderr bytes.Buffer
				code := Main([]string{"--db", db, "import", "c", "-i", "raw", "--key", "a", "--duplicates", policy, "--emit-new"}, input, &out, &stderr)
				wantOut, wantValue, wantCode, unread := payload, payload, 0, 0
				if stored {
					wantOut = ""
					if policy != "replace" {
						wantValue, unread = "old", len(payload)
					}
					if policy == "error" {
						wantCode = 4
					}
				}
				if code != wantCode || out.String() != wantOut || input.Len() != unread || (code == 0 && stderr.Len() != 0) {
					t.Fatalf("code=%d out=%q unread=%d stderr=%q", code, &out, input.Len(), &stderr)
				}
				if value, stderr, code := run(t, db, "", "get", "c", "a", "-o", "raw"); code != 0 || stderr != "" || value != wantValue {
					t.Fatalf("value=%q code=%d stderr=%q; want %q", value, code, stderr, wantValue)
				}
			})
		}
	}
}

type emitFailWriter struct {
	bytes.Buffer
	writes, failAt int
}

func (w *emitFailWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.failAt {
		n, _ := w.Buffer.Write(p[:1])
		return n, errors.New("output closed")
	}
	return w.Buffer.Write(p)
}

func TestImportEmitNewOutputFailure(t *testing.T) {
	for _, sync := range []string{"--sync=false", "--sync"} {
		for _, tc := range []struct {
			name, input, state string
			args               []string
			failAt             int
		}{
			{"first flush", "a\tA\nb\tB\n", "", []string{"-i", "kv", "--batch-size", "2"}, 1},
			{"second flush", "a\tA\nb\tB\nc\tC\nd\tD\n", "a\tA\nb\tB\n", []string{"-i", "kv", "--batch-size", "2"}, 2},
			{"mid batch write", "a\tA\nb\tB\nc\t" + strings.Repeat("x", 128*1024) + "\n", "a\tA\nb\tB\n", []string{"-i", "kv", "--batch-size", "2"}, 2},
			{"raw flush", "raw", "", []string{"-i", "raw", "--key", "a"}, 1},
			{"raw write", strings.Repeat("x", 128*1024), "", []string{"-i", "raw", "--key", "a"}, 1},
		} {
			t.Run(tc.name+"/"+sync, func(t *testing.T) {
				db := filepath.Join(t.TempDir(), "db")
				out := &emitFailWriter{failAt: tc.failAt}
				var stderr bytes.Buffer
				args := append([]string{"--db", db, "import", "c", "--emit-new", sync}, tc.args...)
				code := Main(args, strings.NewReader(tc.input), out, &stderr)
				if code != 6 || !strings.Contains(stderr.String(), "output closed") || !strings.Contains(stderr.String(), "stdout is incomplete") {
					t.Errorf("code=%d stderr=%q; want 6 and output failure", code, &stderr)
				}
				assertEmitState(t, db, tc.state)
			})
		}
	}
}

func TestImportEmitNewBadInput(t *testing.T) {
	for _, sync := range []string{"--sync=false", "--sync"} {
		for _, prefix := range []string{"", "a\tA\nb\tB\n"} {
			t.Run(sync+fmt.Sprint(len(prefix)), func(t *testing.T) {
				db := filepath.Join(t.TempDir(), "db")
				out, stderr, code := run(t, db, prefix+"c\tC\nbad\n", "import", "c", "-i", "kv", "--emit-new", "--batch-size", "2", sync)
				if code != 6 || out != prefix+"c\tC\n" || !strings.Contains(stderr, "missing tab") {
					t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
				}
				assertEmitState(t, db, prefix)
			})
		}
	}
}

func TestImportEmitNewDisabled(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	for _, flag := range []string{"", "--emit-new=false"} {
		args := []string{"import", "c", "-i", "kv"}
		if flag != "" {
			args = append(args, flag)
		}
		if out, stderr, code := run(t, db, "b\tB\na\tA\nb\tlast\n", args...); code != 0 || out != "" || stderr != "" {
			t.Fatalf("code=%d out=%q stderr=%q", code, out, stderr)
		}
		assertEmitState(t, db, "a\tA\nb\tlast\n")
	}
}

func assertEmitState(t *testing.T, db, want string) {
	t.Helper()
	if state, stderr, code := run(t, db, "", "scan", "c"); code != 0 || stderr != "" || state != want {
		t.Errorf("state=%q code=%d stderr=%q; want %q", state, code, stderr, want)
	}
}
