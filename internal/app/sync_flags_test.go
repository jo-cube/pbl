package app

import (
	"bytes"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jo-cube/pbl/internal/store"
)

var dataWriteCases = []struct {
	name, input, state string
	args               []string
	defaultSync        bool
	commits            int
}{
	{"put", "", "a\tnew\nb\tB\n", []string{"put", "users", "a", "new"}, true, 1},
	{"del", "", "b\tB\n", []string{"del", "users", "a"}, true, 1},
	{"drop", "", "", []string{"drop", "users"}, true, 1},
	{"import", "a\tnew\nc\tC\n", "a\tnew\nb\tB\nc\tC\n", []string{"import", "users", "-i", "kv", "--batch-size", "1"}, false, 2},
	{"apply", "P 1 3\nanewD 1\nb", "a\tnew\n", []string{"apply", "users", "-i", "frame", "--batch-size", "1"}, false, 2},
	{"del-many", "a\nb\n", "", []string{"del-many", "users", "--batch-size", "1"}, false, 2},
	{"import raw", "new", "a\tnew\nb\tB\n", []string{"import", "users", "-i", "raw", "--key", "a"}, false, 1},
}

func TestDataCommitSync(t *testing.T) {
	for _, tc := range dataWriteCases {
		for _, flag := range []string{"", "--sync", "--sync=true", "--sync=false"} {
			t.Run(tc.name+"/"+flag, func(t *testing.T) {
				db := filepath.Join(t.TempDir(), "db")
				if _, stderr, code := run(t, db, "a\tA\nb\tB\n", "import", "users", "-i", "kv"); code != 0 {
					t.Fatalf("setup code=%d stderr=%q", code, stderr)
				}
				var writes []store.WriteOptions
				var stdout, stderr bytes.Buffer
				c := &cli{stdin: strings.NewReader(tc.input), stdout: &stdout, stderr: &stderr,
					onDataWrite: func(opts store.WriteOptions) { writes = append(writes, opts) }}
				cmd := c.command()
				args := append([]string{"--db", db}, tc.args...)
				if flag != "" {
					args = append(args, flag)
				}
				cmd.SetArgs(args)
				cmd.SetOut(&stdout)
				cmd.SetErr(&stderr)
				if err := cmd.Execute(); err != nil || c.closeErr != nil || stdout.Len() != 0 || stderr.Len() != 0 {
					t.Fatalf("err=%v close=%v out=%q stderr=%q", err, c.closeErr, &stdout, &stderr)
				}
				want := tc.defaultSync
				if flag != "" {
					want = flag != "--sync=false"
				}
				if len(writes) != tc.commits {
					t.Fatalf("data commits=%d; want %d", len(writes), tc.commits)
				}
				for i, opts := range writes {
					if opts.Sync != want {
						t.Errorf("commit %d Sync=%v; want %v", i, opts.Sync, want)
					}
				}
				if out, stderr, code := run(t, db, "", "scan", "users"); out != tc.state || stderr != "" || code != 0 {
					t.Errorf("stored state=%q stderr=%q code=%d; want %q", out, stderr, code, tc.state)
				}
			})
		}
	}
}

func TestSyncFlagDefaults(t *testing.T) {
	for _, tc := range dataWriteCases[:6] {
		t.Run(tc.name, func(t *testing.T) {
			c := &cli{}
			cmd, _, err := c.command().Find([]string{tc.name})
			if err != nil {
				t.Fatal(err)
			}
			flag := cmd.Flags().Lookup("sync")
			want := strconv.FormatBool(tc.defaultSync)
			if flag == nil || flag.DefValue != want || flag.Value.String() != want || flag.NoOptDefVal != "true" {
				t.Errorf("sync flag=%+v; want default %s, bare flag true", flag, want)
			}
			if cmd.Flags().Lookup("no-sync") != nil {
				t.Error("unexpected --no-sync flag")
			}
			var out bytes.Buffer
			cmd.SetOut(&out)
			wantHelp := "(default false)"
			if tc.defaultSync {
				wantHelp = "--sync=false"
			}
			if err := cmd.Help(); err != nil || !strings.Contains(out.String(), wantHelp) {
				t.Errorf("help err=%v out=%q; want %q", err, &out, wantHelp)
			}
		})
	}
}

func TestWriteSyncSyntax(t *testing.T) {
	for _, tc := range dataWriteCases[:6] {
		for _, flags := range [][]string{{"--no-sync"}, {"--sync", "false"}, {"--sync=x"}} {
			t.Run(tc.name+"/"+strings.Join(flags, " "), func(t *testing.T) {
				args := append(append([]string{}, tc.args...), flags...)
				out, stderr, code := run(t, filepath.Join(t.TempDir(), "db"), "", args...)
				if out != "" || stderr == "" || code != 3 {
					t.Errorf("out=%q stderr=%q code=%d", out, stderr, code)
				}
				if flags[0] == "--no-sync" && !strings.Contains(stderr, "unknown flag: --no-sync") {
					t.Errorf("stderr=%q; want unknown flag", stderr)
				}
			})
		}
	}
}
