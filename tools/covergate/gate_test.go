package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGate(t *testing.T) {
	tests := map[string]struct {
		profile string
		code    int
		says    []string
	}{
		"passes when everything ran": {
			profile: "mode: atomic\nex/a/a.go:1.1,2.2 3 7\nex/b/b.go:1.1,2.2 1 1\n",
			code:    0,
			says:    []string{"PASS: 4 of 4"},
		},
		"combines runs of the same block": {
			profile: "mode: atomic\nex/a/a.go:1.1,2.2 3 0\nex/a/a.go:1.1,2.2 3 1\nex/a/a.go:1.1,2.2 3 0\nex/b/b.go:1.1,2.2 1 1\n",
			code:    0,
			says:    []string{"PASS: 4 of 4"},
		},
		"names the block that did not run": {
			profile: "mode: atomic\nex/a/a.go:1.1,2.2 3 1\nex/b/b.go:5.1,6.2 1 0\n",
			code:    1,
			says:    []string{"not covered: ex/b/b.go:5.1,6.2", "FAIL: 3 of 4", "75.00%"},
		},
		"names a package no test loaded": {
			profile: "mode: atomic\nex/a/a.go:1.1,2.2 3 1\n",
			code:    1,
			says:    []string{"no coverage data: ex/b", "FAIL"},
		},
		"ignores packages that are not required": {
			profile: "mode: atomic\nex/a/a.go:1.1,2.2 3 1\nex/b/b.go:1.1,2.2 1 1\nex/gen/g.go:1.1,2.2 9 0\n",
			code:    0,
			says:    []string{"PASS: 4 of 4"},
		},
		"fails on an empty profile": {
			profile: "mode: atomic\n",
			code:    1,
			says:    []string{"no coverage data: ex/a", "FAIL: 0 of 0"},
		},
		"rejects a damaged profile": {
			profile: "mode: atomic\nex/a/a.go:1.1,2.2 three\n",
			code:    2,
			says:    []string{"read profile line"},
		},
		"rejects an unreadable line": {
			profile: strings.Repeat("x", 1<<17),
			code:    2,
			says:    []string{"read profile"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "profile")
			if err := os.WriteFile(path, []byte(test.profile), 0o600); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			if code := run([]string{path, "ex/a", "ex/b"}, &out); code != test.code {
				t.Errorf("exit code %d, want %d", code, test.code)
			}
			for _, want := range test.says {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output %q does not mention %q", out.String(), want)
				}
			}
		})
	}
}

func TestGateNeedsAProfileAndPackages(t *testing.T) {
	for _, args := range [][]string{nil, {"profile"}, {"/does/not/exist", "ex/a"}} {
		var out strings.Builder
		if code := run(args, &out); code != 2 {
			t.Errorf("run(%q) = %d, want 2", args, code)
		}
	}
}

func TestPackagesThatOnlyDeclareNeedNoCoverage(t *testing.T) {
	// The standard library's structs package has one type and no functions.
	for pkg, want := range map[string]bool{"structs": true, "errors": false, "ex/unknown": false} {
		if got := onlyDeclares(pkg); got != want {
			t.Errorf("onlyDeclares(%q) = %t, want %t", pkg, got, want)
		}
	}
}
