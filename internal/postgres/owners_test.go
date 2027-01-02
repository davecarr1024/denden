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
// Packages are named by their place under internal.
var owners = map[string]string{
	"acts":               "authority",
	"versions":           "knowledge",
	"links":              "knowledge",
	"knowledge_sent":     "knowledge",
	"views":              "view",
	"pieces":             "scheduler",
	"trees":              "scheduler",
	"tasks":              "scheduler",
	"transitions":        "scheduler",
	"implementations":    "scheduler",
	"stop":               "scheduler",
	"stop_changes":       "scheduler",
	"request_holds":      "scheduler",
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
	tableChange = regexp.MustCompile(`(?i)(CREATE|ALTER|DROP) TABLE (?:IF (?:NOT )?EXISTS )?(\w+)(?: RENAME TO (\w+))?`)
	// In small letters, only what stands before the name of a table tells SQL from prose.
	small     = regexp.MustCompile(`(?i)\b(?:from|join|into|update|table|truncate|copy)\s+(?:only\s+)?"?(\w+)`)
	statement = regexp.MustCompile(`\b(SELECT|INSERT|UPDATE|DELETE|MERGE|FROM|JOIN|INTO|TABLE|TRUNCATE|COPY)\b`)
	word      = regexp.MustCompile(`\w+`)
)

// tablesIn returns the tables that a text names, if it is SQL.
func tablesIn(text string) []string {
	var names []string
	if statement.MatchString(text) {
		names = word.FindAllString(text, -1)
	} else {
		for _, named := range small.FindAllStringSubmatch(text, -1) {
			names = append(names, named[1])
		}
	}
	return slices.DeleteFunc(names, func(w string) bool { return owners[w] == "" })
}

func TestSQLIsToldFromProse(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"SELECT 1 FROM tasks JOIN views USING (id)": {"tasks", "views"},
		"select id from tasks":                      {"tasks"},
		"update only trees set cap = 1":             {"trees"},
		`insert into "links" values (1)`:            {"links"},
		"stop all tasks":                            nil,
	} {
		if got := tablesIn(text); !slices.Equal(got, want) {
			t.Errorf("%q names %v, want %v", text, got, want)
		}
	}
}

func TestEachTableHasOneOwner(t *testing.T) {
	t.Parallel()
	defined := map[string]bool{}
	for _, m := range postgres.Migrations() {
		for _, change := range tableChange.FindAllStringSubmatch(m.SQL, -1) {
			switch strings.ToUpper(change[1]) {
			case "CREATE":
				defined[change[2]] = true
			case "DROP":
				delete(defined, change[2])
			case "ALTER":
				if change[3] != "" {
					delete(defined, change[2])
					defined[change[3]] = true
				}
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
			by := strings.TrimPrefix(filepath.ToSlash(filepath.Dir(path)), "internal/")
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
			if change == nil || strings.EqualFold(change[1], "DROP") {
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
