package postgres_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/postgres"
)

// owners says which package reads and writes each table. Every other package calls that
// one, so that a part can change its tables, or move to a database of its own, alone.
var owners = map[string]string{
	"acts":               "authority",
	"versions":           "knowledge",
	"links":              "knowledge",
	"views":              "view",
	"trees":              "scheduler",
	"tasks":              "scheduler",
	"transitions":        "scheduler",
	"implementations":    "scheduler",
	"stop":               "scheduler",
	"stop_changes":       "scheduler",
	"plan_readings":      "plans",
	"push_key":           "push",
	"push_subscriptions": "push",
	"push_decisions":     "push",
	"push_deliveries":    "push",
	"troubles":           "trouble",
	"trouble_waits":      "trouble",
	"trouble_looks":      "trouble",
}

var (
	tableChange = regexp.MustCompile(`(CREATE|ALTER|DROP) TABLE (?:IF (?:NOT )?EXISTS )?(\w+)`)
	statement   = regexp.MustCompile(`\b(SELECT|INSERT|UPDATE|DELETE|MERGE|FROM|JOIN|INTO|TABLE|TRUNCATE|COPY)\b`)
	word        = regexp.MustCompile(`\w+`)
)

// tablesIn returns the tables that a text names, if it is SQL.
func tablesIn(text string) []string {
	if !statement.MatchString(text) {
		return nil
	}
	return slices.DeleteFunc(word.FindAllString(text, -1), func(w string) bool { return owners[w] == "" })
}

func TestEachTableHasOneOwner(t *testing.T) {
	t.Parallel()
	defined := map[string]bool{}
	for _, m := range postgres.Migrations() {
		for _, change := range tableChange.FindAllStringSubmatch(m.SQL, -1) {
			switch change[1] {
			case "CREATE":
				defined[change[2]] = true
			case "DROP":
				delete(defined, change[2])
			}
		}
	}
	if got, want := slices.Sorted(maps.Keys(defined)), slices.Sorted(maps.Keys(owners)); !slices.Equal(got, want) {
		t.Errorf("the migrations define %v, but owners are named for %v", got, want)
	}

	used := map[string]bool{}
	root := os.DirFS(filepath.Join("..", ".."))
	for _, top := range []string{"cmd", "internal"} {
		err := fs.WalkDir(root, top, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			source, err := fs.ReadFile(root, path)
			if err != nil {
				return err
			}
			files := token.NewFileSet()
			file, err := parser.ParseFile(files, path, source, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			by := filepath.Base(filepath.Dir(path))
			ast.Inspect(file, func(n ast.Node) bool {
				literal, ok := n.(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					return true
				}
				text, _ := strconv.Unquote(literal.Value) // It has been parsed.
				for _, table := range tablesIn(text) {
					if used[table] = true; owners[table] != by {
						t.Errorf("%s: %s uses the table %s of %s", files.Position(literal.Pos()), by, table, owners[table])
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for table, owner := range owners {
		if !used[table] {
			t.Errorf("%s never uses its table %s", owner, table)
		}
	}
}

// A table that refers to one of another owner could not move without it.
func TestNoTableRefersToAnotherOwners(t *testing.T) {
	t.Parallel()
	for _, m := range postgres.Migrations() {
		for definition := range strings.SplitSeq(m.SQL, ";") {
			change := tableChange.FindStringSubmatch(definition)
			if change == nil || change[1] == "DROP" {
				continue
			}
			for _, other := range tablesIn(definition) {
				if owners[change[2]] != "" && owners[other] != owners[change[2]] {
					t.Errorf("%s: %s of %s names %s of %s", m.Name, change[2], owners[change[2]], other, owners[other])
				}
			}
		}
	}
}
