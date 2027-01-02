package scripts_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The slow packages cost many machines, so the quick check takes them only for a change
// that they can notice.
func TestQuickTakesTheSlowPackagesNearTheChange(t *testing.T) {
	t.Parallel()
	const importsWords = "package ask\n\nimport _ \"github.com/davecarr1024/denden/internal/words\"\n"
	always := []string{"lint 1/1", "rest 1/2", "rest 2/2"}
	ask := []string{"ask 1/3", "ask 2/3", "ask 3/3"}
	tests := map[string]struct {
		file string
		want []string
	}{
		"a document":                      {"docs/design.md", nil},
		"a package that none of them use": {"internal/other/other.go", nil},
		"one of them":                     {"internal/ask/more.go", ask},
		"a file beside its code":          {"internal/ask/testdata/deep/words.txt", ask},
		"a package that one imports":      {"internal/words/words.go", ask},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			contents, err := os.ReadFile(filepath.Join("..", "..", "scripts", "quick.sh"))
			if err != nil {
				t.Fatal(err)
			}
			r.writeFile("work/scripts/quick.sh", string(contents), 0o755)
			for _, file := range []string{"docs/design.md", "internal/other/other.go", "internal/ask/ask.go", "internal/words/words.go", test.file} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(r.dir, "work", file)), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			r.write("docs/design.md", "design\n")
			r.write("internal/other/other.go", "package other\n")
			r.write("internal/ask/ask.go", importsWords)
			r.write("internal/words/words.go", "package words\n")
			r.git("add", ".")
			r.git("commit", "-q", "-m", "packages")
			r.git("update-ref", "refs/remotes/origin/main", "HEAD")
			r.write(test.file, "// changed\n")
			r.git("add", ".")
			r.git("commit", "-q", "-m", "the change")

			out, err := r.command("scripts/quick.sh", "parts").Output()
			if err != nil {
				t.Fatal(err)
			}

			var got []string
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			if want := slices.Concat(always, test.want); !slices.Equal(got, want) {
				t.Errorf("got the parts %q, want %q", got, want)
			}
		})
	}
}
