package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeleteMissingPolicy(t *testing.T) {
	for _, collection := range []string{"users", "absent"} {
		for _, key := range []string{"hit", "miss"} {
			for _, policy := range []string{"", "skip", "error"} {
				t.Run(collection+"/"+key+"/"+policy, func(t *testing.T) {
					db := filepath.Join(t.TempDir(), "db")
					if _, stderr, code := run(t, db, "hit\tvalue\nother\tretained\n", "import", "users", "-i", "kv"); code != 0 {
						t.Fatalf("setup code=%d stderr=%q", code, stderr)
					}
					args := []string{"del", collection, key}
					if policy != "" {
						args = append(args, "--missing", policy)
					}
					wantCode, wantError := 0, ""
					found := collection == "users" && key == "hit"
					if !found && policy == "error" {
						wantCode, wantError = 2, "pbl: del \""+collection+"\": not found\n"
					}
					if out, stderr, code := run(t, db, "", args...); code != wantCode || out != "" || stderr != wantError {
						t.Errorf("code=%d out=%q stderr=%q; want code=%d stderr=%q", code, out, stderr, wantCode, wantError)
					}
					wantState := "hit\tvalue\nother\tretained\n"
					if found {
						wantState = "other\tretained\n"
					}
					if out, stderr, code := run(t, db, "", "scan", "users"); code != 0 || stderr != "" || out != wantState {
						t.Errorf("state=%q stderr=%q code=%d; want %q", out, stderr, code, wantState)
					}
					if out, stderr, code := run(t, db, "", "collections"); code != 0 || stderr != "" || out != "users\n" {
						t.Errorf("collections=%q stderr=%q code=%d", out, stderr, code)
					}
				})
			}
		}
	}
}

func TestExistsFilter(t *testing.T) {
	c := &cli{}
	if c.existsCommand().Flags().Lookup("missing") != nil {
		t.Error("unexpected --missing flag")
	}
	db := filepath.Join(t.TempDir(), "db")
	if _, stderr, code := run(t, db, "hit\tvalue\nempty\t\n", "import", "users", "-i", "kv"); code != 0 {
		t.Fatalf("setup code=%d stderr=%q", code, stderr)
	}
	for _, tc := range []struct {
		name, input, matches, inverted string
		args                           []string
	}{
		{"mixed", "hit\r\nmiss\nhit\nempty", "hit\nhit\nempty\n", "miss\n", nil},
		{"all missing", "miss\nabsent", "", "miss\nabsent\n", nil},
		{"all present", "hit\nempty\n", "hit\nempty\n", "", nil},
		{"empty", "", "", "", nil},
		{"ndjson", "{\"id\":\"hit\", \"n\":1}\r\n{\"id\":\"miss\"}", "{\"id\":\"hit\", \"n\":1}\n", "{\"id\":\"miss\"}\n", []string{"-i", "ndjson", "--key-field", "id"}},
	} {
		for _, invert := range []bool{false, true} {
			t.Run(tc.name+"/"+map[bool]string{false: "present", true: "absent"}[invert], func(t *testing.T) {
				args := append([]string{"exists", "users"}, tc.args...)
				want := tc.matches
				if invert {
					args = append(args, "--invert")
					want = tc.inverted
				}
				if out, stderr, code := run(t, db, tc.input, args...); code != 0 || stderr != "" || out != want {
					t.Errorf("out=%q stderr=%q code=%d; want %q", out, stderr, code, want)
				}
			})
		}
	}
}

func TestStrictMembership(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	if _, stderr, code := run(t, db, "hit\tvalue\nempty\t\n", "import", "users", "-i", "kv"); code != 0 {
		t.Fatalf("setup code=%d stderr=%q", code, stderr)
	}
	if out, stderr, code := run(t, db, "miss\n", "exists", "users", "--missing", "error"); code != 3 || out != "" || stderr != "pbl: unknown flag: --missing\n" {
		t.Errorf("exists code=%d out=%q stderr=%q", code, out, stderr)
	}
	for _, tc := range []struct {
		input string
		code  int
	}{
		{"miss\nhit\n", 2}, {"hit\nmiss\n", 6}, {"empty\nmiss\n", 6}, {"hit\nempty\n", 0}, {"", 0},
	} {
		var stderr bytes.Buffer
		code := Main([]string{"--db", db, "get-many", "users", "--missing", "error"}, strings.NewReader(tc.input), io.Discard, &stderr)
		if code != tc.code || (code == 0 && stderr.Len() != 0) || (code != 0 && !strings.Contains(stderr.String(), "not found")) {
			t.Errorf("input=%q code=%d stderr=%q; want code=%d", tc.input, code, &stderr, tc.code)
		}
	}
}

func TestMissingDefaults(t *testing.T) {
	c := &cli{}
	root := c.command()
	for command, want := range map[string]string{"del": "skip", "get": "error", "get-many": "skip", "join": "null"} {
		cmd, _, err := root.Find([]string{command})
		if err != nil {
			t.Fatal(err)
		}
		if flag := cmd.Flags().Lookup("missing"); flag == nil || flag.DefValue != want {
			t.Errorf("%s missing flag=%+v; want default %s", command, flag, want)
		}
	}
	if c.delManyCommand().Flags().Lookup("missing") != nil {
		t.Error("unexpected del-many --missing flag")
	}
	db := filepath.Join(t.TempDir(), "db")
	if _, stderr, code := run(t, db, "", "init"); code != 0 {
		t.Fatalf("setup code=%d stderr=%q", code, stderr)
	}
	for _, tc := range []struct {
		args       []string
		input, out string
		code       int
	}{
		{[]string{"get", "users", "miss"}, "", "", 2},
		{[]string{"get-many", "users"}, "miss\n", "", 0},
		{[]string{"join", "users", "--on", "id", "--as", "user"}, "{\"id\":\"miss\"}\n", "{\"id\":\"miss\",\"user\":null}\n", 0},
	} {
		if out, stderr, code := run(t, db, tc.input, tc.args...); code != tc.code || out != tc.out || (code == 0 && stderr != "") {
			t.Errorf("%v out=%q stderr=%q code=%d; want out=%q code=%d", tc.args, out, stderr, code, tc.out, tc.code)
		}
	}
}

func TestMissingPolicyFlags(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		stderr string
	}{
		{[]string{"del", "users", "miss", "--missing", "x"}, "pbl: del: invalid --missing \"x\"; choose skip or error\n"},
		{[]string{"del", "users", "miss", "--fail-missing"}, "pbl: unknown flag: --fail-missing\n"},
		{[]string{"exists", "users", "--missing", "skip"}, "pbl: unknown flag: --missing\n"},
		{[]string{"exists", "users", "--invert", "--missing", "error"}, "pbl: unknown flag: --missing\n"},
		{[]string{"del-many", "users", "--missing", "error"}, "pbl: unknown flag: --missing\n"},
	} {
		db := filepath.Join(t.TempDir(), "db")
		if out, stderr, code := run(t, db, "", tc.args...); code != 3 || out != "" || stderr != tc.stderr {
			t.Errorf("%v code=%d out=%q stderr=%q; want %q", tc.args, code, out, stderr, tc.stderr)
		}
		if _, err := os.Stat(db); !os.IsNotExist(err) {
			t.Errorf("invalid flags created database: %v", err)
		}
	}
}
