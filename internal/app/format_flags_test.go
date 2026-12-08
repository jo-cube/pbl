package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type formatMapping struct {
	Name        string   `json:"name"`
	Old         []string `json:"old"`
	Directional []string `json:"directional"`
	Args        []string `json:"args"`
	Stdin       string   `json:"stdin"`
	Verify      []string `json:"verify"`
	Want        string   `json:"want"`
	WantStored  string   `json:"want_stored"`
}

func TestFormatMappings(t *testing.T) {
	data, err := os.ReadFile("testdata/format_mappings.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []formatMapping
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for i := range cases {
		tc := &cases[i]
		t.Run(tc.Name, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "db")
			for _, key := range []string{"a", "b"} {
				value := "1"
				if key == "b" {
					value = "2"
				}
				if out, stderr, code := run(t, db, "", "put", "users", key, value); code != 0 || out != "" || stderr != "" {
					t.Fatalf("setup: out=%q stderr=%q code=%d", out, stderr, code)
				}
			}
			args := tc.Directional
			out, stderr, code := run(t, db, tc.Stdin, args...)
			if code != 0 || stderr != "" {
				t.Fatalf("out=%q stderr=%q code=%d", out, stderr, code)
			}
			if out != tc.Want {
				t.Fatalf("out=%q want=%q", out, tc.Want)
			}
			if len(tc.Verify) > 0 {
				out, stderr, code = run(t, db, "", tc.Verify...)
				if code != 0 || stderr != "" {
					t.Fatalf("verify: out=%q stderr=%q code=%d", out, stderr, code)
				}
				if out != tc.WantStored {
					t.Fatalf("stored=%q want=%q", out, tc.WantStored)
				}
			}
		})
	}
}
