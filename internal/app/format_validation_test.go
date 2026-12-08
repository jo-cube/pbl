package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatFlagDirections(t *testing.T) {
	for _, command := range []string{"import", "apply", "get", "get-many", "scan", "collections", "info", "stats", "del-many", "exists", "join"} {
		t.Run(command, func(t *testing.T) {
			args := []string{command}
			if command != "collections" && command != "info" && command != "stats" {
				args = append(args, "users")
			}
			if command == "get" {
				args = append(args, "a")
			}
			args = append(args, "--format", "line")
			out, stderr, code := run(t, filepath.Join(t.TempDir(), "db"), "", args...)
			if code != 3 || out != "" || !strings.Contains(stderr, "unknown flag: --format") {
				t.Fatalf("out=%q stderr=%q code=%d", out, stderr, code)
			}
		})
	}
	root := (&cli{}).command()
	for _, command := range root.Commands() {
		for _, flag := range []struct{ name, short string }{{"input-format", "i"}, {"output-format", "o"}} {
			if f := command.Flags().Lookup(flag.name); f != nil && f.Shorthand != flag.short {
				t.Errorf("%s --%s shorthand=%q want=%q", command.Name(), flag.name, f.Shorthand, flag.short)
			}
		}
	}
}

func TestInvalidFormatChoices(t *testing.T) {
	for _, tc := range []struct {
		args          []string
		flag, choices string
	}{
		{[]string{"import", "users"}, "input-format", "kv, line, ndjson, raw or frame"},
		{[]string{"apply", "users"}, "input-format", "kcat or frame"},
		{[]string{"get", "users", "a"}, "output-format", "line, raw, kv, ndjson or keyed-ndjson"},
		{[]string{"get-many", "users"}, "output-format", "line, raw, kv, ndjson or keyed-ndjson"},
		{[]string{"scan", "users"}, "output-format", "kv, line, keys, raw, ndjson, keyed-ndjson or frame"},
		{[]string{"collections"}, "output-format", "line or ndjson"},
		{[]string{"info"}, "output-format", "text or ndjson"},
		{[]string{"stats"}, "output-format", "text or ndjson"},
		{[]string{"get-many", "users"}, "input-format", "line or ndjson"},
		{[]string{"del-many", "users"}, "input-format", "line or ndjson"},
		{[]string{"exists", "users"}, "input-format", "line or ndjson"},
	} {
		t.Run(tc.args[0]+" "+tc.flag, func(t *testing.T) {
			args := append(append([]string{}, tc.args...), "--"+tc.flag, "bogus")
			out, stderr, code := run(t, filepath.Join(t.TempDir(), "db"), "", args...)
			want := "pbl: " + tc.args[0] + ": invalid --" + tc.flag + " \"bogus\"; choose " + tc.choices + "\n"
			if code != 3 || out != "" || stderr != want {
				t.Fatalf("out=%q stderr=%q code=%d want=%q", out, stderr, code, want)
			}
		})
	}
}

func TestInputFormatFlagRequirements(t *testing.T) {
	var cases []struct {
		args        []string
		flag, needs string
	}
	for _, command := range []string{"import", "get-many", "del-many", "exists"} {
		for _, flag := range []string{"key-field", "key-sep"} {
			args := []string{command, "users", "--input-format", "line", "--" + flag, "id"}
			cases = append(cases, struct {
				args        []string
				flag, needs string
			}{args, flag, "ndjson"})
		}
	}
	for _, tc := range []struct{ format, flag, value, needs string }{
		{"kv", "key-mode", "value", "line"},
		{"kv", "key", "", "raw"},
		{"raw", "batch-size", "1000", "kv, line, ndjson or frame"},
		{"raw", "batch-bytes", "4MB", "kv, line, ndjson or frame"},
	} {
		args := []string{"import", "users", "-i", tc.format, "--" + tc.flag, tc.value}
		if tc.format == "raw" {
			args = append(args, "--key", "a")
		}
		cases = append(cases, struct {
			args        []string
			flag, needs string
		}{args, tc.flag, tc.needs})
	}
	for _, tc := range cases {
		t.Run(tc.args[0]+" "+tc.flag, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			out, stderr, code := run(t, db, "", tc.args...)
			want := "pbl: " + tc.args[0] + ": --" + tc.flag + " requires --input-format " + tc.needs + "\n"
			if code != 3 || out != "" || stderr != want {
				t.Fatalf("out=%q stderr=%q code=%d want=%q", out, stderr, code, want)
			}
		})
	}
}
