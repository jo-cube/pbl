package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jo-cube/pbl/internal/codec"
	"github.com/jo-cube/pbl/internal/store"
)

func TestImportFrameBinaryRoundTrip(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	var input bytes.Buffer
	for _, rec := range []struct{ key, value string }{
		{"tab\tlf\ncr\rnul\x00", "\x00\t\n\r\xff"},
		{"\x00\r\n\t", ""},
		{"large", strings.Repeat("x", 70*1024) + "\t\n\r\x00"},
	} {
		if err := codec.WriteFramePut(&input, []byte(rec.key), []byte(rec.value)); err != nil {
			t.Fatal(err)
		}
	}
	if out, stderr, code := run(t, db, input.String(), "apply", "src", "-i", "frame"); code != 0 || out != "" || stderr != "" {
		t.Fatalf("setup code=%d out=%q stderr=%q", code, out, stderr)
	}
	exported, stderr, code := run(t, db, "", "scan", "src", "-o", "frame")
	if code != 0 || stderr != "" {
		t.Fatalf("export code=%d stderr=%q", code, stderr)
	}
	if out, stderr, code := run(t, db, "old", "import", "dst", "-i", "raw", "--key", "large"); code != 0 || out != "" || stderr != "" {
		t.Fatalf("seed code=%d out=%q stderr=%q", code, out, stderr)
	}
	if out, stderr, code := run(t, db, exported, "import", "dst", "-i", "frame"); code != 0 || out != "" || stderr != "" {
		t.Fatalf("restore code=%d out=%q stderr=%q", code, out, stderr)
	}
	if restored, stderr, code := run(t, db, "", "scan", "dst", "-o", "frame"); code != 0 || stderr != "" || !bytes.Equal([]byte(exported), []byte(restored)) {
		t.Fatalf("restore differs: code=%d stderr=%q exported bytes=%d restored bytes=%d", code, stderr, len(exported), len(restored))
	}
	if out, stderr, code := run(t, db, "P 4 0\n\x00\r\n\t", "import", "dst", "-i", "frame"); code != 0 || out != "" || stderr != "" {
		t.Fatalf("merge code=%d out=%q stderr=%q", code, out, stderr)
	}
	if merged, stderr, code := run(t, db, "", "scan", "dst", "-o", "frame"); code != 0 || stderr != "" || merged != exported {
		t.Fatalf("merge changed other records: code=%d stderr=%q", code, stderr)
	}
}

func TestImportFrameDuplicatePolicies(t *testing.T) {
	for _, batch := range []struct {
		name, size, bytes string
		commits           bool
	}{
		{"same batch", "1000", "4MB", false},
		{"record boundary", "1", "4MB", true},
		{"byte boundary", "1000", "1", true},
	} {
		for _, stored := range []bool{false, true} {
			seed := "z\tunchanged\n"
			name := "new"
			if stored {
				seed = "a\tstored\n" + seed
				name = "stored"
			}
			for _, policy := range []string{"", "replace", "keep", "error"} {
				t.Run(batch.name+"/"+name+"/"+policy, func(t *testing.T) {
					wantState, wantCode, wantError := "a\tlast\nz\tunchanged\n", 0, ""
					if policy == "keep" {
						wantState = "a\tfirst\nz\tunchanged\n"
						if stored {
							wantState = seed
						}
					}
					if policy == "error" {
						wantState, wantCode = seed, 4
						wantError = "pbl: import \"users\": line 2: duplicate key"
						if stored {
							wantError = "pbl: import \"users\": line 1: duplicate key"
						} else if batch.commits {
							wantState = "a\tfirst\nz\tunchanged\n"
							wantError += "; 1 batch already committed"
						}
						wantError += "\n"
					}
					for _, format := range []string{"kv", "frame"} {
						t.Run(format, func(t *testing.T) {
							db := filepath.Join(t.TempDir(), "db")
							if out, stderr, code := run(t, db, seed, "import", "users", "-i", "kv"); code != 0 || out != "" || stderr != "" {
								t.Fatalf("seed code=%d out=%q stderr=%q", code, out, stderr)
							}
							input := "a\tfirst\na\tlast\n"
							if format == "frame" {
								input = "P 1 5\nafirstP 1 4\nalast"
							}
							args := []string{"import", "users", "-i", format, "--batch-size", batch.size, "--batch-bytes", batch.bytes}
							if policy != "" {
								args = append(args, "--duplicates", policy)
							}
							if out, stderr, code := run(t, db, input, args...); code != wantCode || out != "" || stderr != wantError {
								t.Fatalf("code=%d out=%q stderr=%q; want code=%d stderr=%q", code, out, stderr, wantCode, wantError)
							}
							if state, stderr, code := run(t, db, "", "scan", "users"); code != 0 || stderr != "" || state != wantState {
								t.Errorf("state=%q code=%d stderr=%q; want %q", state, code, stderr, wantState)
							}
						})
					}
				})
			}
		}
	}
}

func TestImportFrameRejectsDelete(t *testing.T) {
	for _, tc := range []struct{ name, input, size, state, errorText string }{
		{"empty delete", "D 0\n", "2", "", "record 1: delete record; use apply for put/delete streams"},
		{"committed prefix", "P 1 1\naAP 1 1\nbBP 1 1\ncCD 1\naP 1 1\ndD", "2", "a\tA\nb\tB\n", "record 4: delete record; use apply for put/delete streams; 1 batch already committed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			wantError := "pbl: import \"users\": " + tc.errorText + "\n"
			if out, stderr, code := run(t, db, tc.input, "import", "users", "-i", "frame", "--batch-size", tc.size); code != 4 || out != "" || stderr != wantError {
				t.Fatalf("code=%d out=%q stderr=%q; want %q", code, out, stderr, wantError)
			}
			if state, stderr, code := run(t, db, "", "scan", "users"); code != 0 || stderr != "" || state != tc.state {
				t.Errorf("state=%q code=%d stderr=%q; want %q", state, code, stderr, tc.state)
			}
		})
	}
}

func TestImportFrameRejectsInvalidRecords(t *testing.T) {
	for _, tc := range []struct{ name, input, errorText string }{
		{"truncated body", "P 2 3\nabx", "record 2: truncated body"},
		{"truncated header", "P 1 1", "record 2: truncated header"},
		{"bad header", "P 1\n", "record 2: invalid put header"},
		{"unknown operation", "X 1\na", "record 2: unknown operation"},
		{"negative length", "P -1 0\n", "record 2: invalid length"},
		{"overflow length", "P 1 999999999999999999999999999999\n", "record 2: invalid length"},
		{"oversized key", "P 67108865 0\n", "record 2: record exceeds 64 MiB"},
		{"oversized value", "P 1 67108865\n", "record 2: record exceeds 64 MiB"},
		{"empty key", "P 0 1\nv", "line 2: empty key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			if out, stderr, code := run(t, db, "z\tstored\n", "import", "users", "-i", "kv"); code != 0 || out != "" || stderr != "" {
				t.Fatalf("seed code=%d out=%q stderr=%q", code, out, stderr)
			}
			wantError := "pbl: import \"users\": " + tc.errorText + "\n"
			if out, stderr, code := run(t, db, "P 1 1\naA"+tc.input, "import", "users", "-i", "frame"); code != 4 || out != "" || stderr != wantError {
				t.Fatalf("code=%d out=%q stderr=%q; want %q", code, out, stderr, wantError)
			}
			if state, stderr, code := run(t, db, "", "scan", "users"); code != 0 || stderr != "" || state != "z\tstored\n" {
				t.Errorf("state=%q code=%d stderr=%q", state, code, stderr)
			}
		})
	}
}

func TestImportFrameRejectsInapplicableFlags(t *testing.T) {
	for _, tc := range []struct{ flag, value, needs string }{
		{"key", "", "raw"},
		{"key-mode", "value", "line"},
		{"key-field", "id", "ndjson"},
		{"key-sep", ":", "ndjson"},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			wantError := "pbl: import: --" + tc.flag + " requires --input-format " + tc.needs + "\n"
			if out, stderr, code := run(t, db, "", "import", "users", "-i", "frame", "--"+tc.flag, tc.value); code != 3 || out != "" || stderr != wantError {
				t.Fatalf("code=%d out=%q stderr=%q; want %q", code, out, stderr, wantError)
			}
			if _, err := os.Stat(db); !os.IsNotExist(err) {
				t.Errorf("invalid flags created database: %v", err)
			}
		})
	}
}

func TestImportFrameSync(t *testing.T) {
	for _, flag := range []string{"", "--sync", "--sync=true", "--sync=false"} {
		t.Run(flag, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			var writes []store.WriteOptions
			var stdout, stderr bytes.Buffer
			c := &cli{stdin: strings.NewReader("P 1 1\naAP 1 1\nbB"), stdout: &stdout, stderr: &stderr,
				onDataWrite: func(opts store.WriteOptions) { writes = append(writes, opts) }}
			cmd := c.command()
			args := []string{"--db", db, "import", "users", "-i", "frame", "--batch-size", "1"}
			if flag != "" {
				args = append(args, flag)
			}
			cmd.SetArgs(args)
			if err := cmd.Execute(); err != nil || c.closeErr != nil || stdout.Len() != 0 || stderr.Len() != 0 {
				t.Fatalf("err=%v close=%v out=%q stderr=%q", err, c.closeErr, &stdout, &stderr)
			}
			if len(writes) != 2 {
				t.Fatalf("data commits=%d; want 2", len(writes))
			}
			wantSync := flag == "--sync" || flag == "--sync=true"
			for i, opts := range writes {
				if opts.Sync != wantSync {
					t.Errorf("commit %d Sync=%v; want %v", i, opts.Sync, wantSync)
				}
			}
		})
	}
}
