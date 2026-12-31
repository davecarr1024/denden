package scheduler_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	// core runs, records and pays for work, whatever the work is for.
	core = "core"
	// application is what only the development of software needs.
	application = "application"
)

// parts says of each package whether it is core or application. A new one is core only if
// another application, such as one that plans meals, could use it unchanged.
var parts = map[string]string{
	"gen/denden/change":    application,
	"gen/denden/contract":  core,
	"gen/denden/decision":  core,
	"gen/denden/drift":     application,
	"gen/denden/knowledge": core,
	"gen/denden/plan":      core,
	"gen/denden/planning":  application,
	"gen/denden/proposal":  application,
	"gen/denden/review":    application,
	"gen/denden/task":      core,
	"gen/denden/upkeep":    application,
	"gen/denden/view":      core,
	"internal/app":         application, // It puts the parts together, so it knows them all.
	"internal/approval":    application,
	"internal/ask":         application,
	"internal/authority":   core,
	"internal/build":       core,
	"internal/claude":      core,
	"internal/cli":         application,
	"internal/codex":       core,
	"internal/config":      core,
	"internal/contract":    core,
	"internal/decision":    core,
	"internal/develop":     application,
	"internal/drift":       application,
	"internal/github":      application,
	"internal/heartbeat":   core,
	"internal/httpserver":  core,
	"internal/judge":       application,
	"internal/knowledge":   core,
	"internal/measure":     core,
	"internal/model":       core,
	"internal/pace":        application,
	"internal/pages":       application,
	"internal/passkey":     core,
	"internal/planning":    application,
	"internal/plans":       core,
	"internal/postgres":    core,
	"internal/program":     core,
	"internal/project":     application,
	"internal/propose":     application,
	"internal/publish":     application,
	"internal/push":        core,
	"internal/review":      application,
	"internal/rpcerr":      core,
	"internal/runas":       core,
	"internal/scheduler":   core,
	"internal/show":        application,
	"internal/stop":        core,
	"internal/story":       core,
	"internal/strictjson":  core,
	"internal/task":        core,
	"internal/trouble":     application,
	"internal/upkeep":      application,
	"internal/value":       core,
	"internal/view":        core,
	"internal/work":        core,
	"internal/workspace":   application,
}

// known are the places where the core uses an application today: the frame of the pages,
// with the box for requests, and the alerts about trouble. Take one out once it is gone,
// and add none.
var known = []string{
	"internal/authority uses internal/propose",
	"internal/authority uses internal/show",
	"internal/authority uses internal/trouble",
	"internal/push uses internal/trouble",
	"internal/stop uses internal/propose",
	"internal/stop uses internal/show",
}

// part returns the entry of parts that a package belongs to, which is its folder below
// internal or gen/denden.
func part(name string) string {
	depth := 2
	if strings.HasPrefix(name, "gen/") {
		depth = 3
	}
	names := strings.Split(name, "/")
	return strings.Join(names[:min(depth, len(names))], "/")
}

// What runs the work must not know what an application means, such as a pull request.
func TestTheCoreKnowsNoApplication(t *testing.T) {
	t.Parallel()
	const module = "github.com/davecarr1024/denden/"
	root := filepath.Join("..", "..")
	found := map[string]bool{}  // The parts that there are.
	uses := map[string]string{} // Where the core uses an application, and one file that does.
	for _, top := range []string{"internal", "gen"} {
		err := fs.WalkDir(os.DirFS(root), top, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && (path == "internal/testkit" || path == "gen/denden/testing") {
				return fs.SkipDir
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			from := part(filepath.ToSlash(filepath.Dir(path)))
			found[from] = true
			file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, path), nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, one := range file.Imports {
				name, _ := strconv.Unquote(one.Path.Value)
				name, ours := strings.CutPrefix(name, module)
				if to := part(name); ours && parts[from] == core && parts[to] != core {
					uses[from+" uses "+to] = path
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	for _, one := range slices.Sorted(maps.Keys(found)) {
		if parts[one] == "" {
			t.Errorf("%s is not in parts: say there whether it is core or application", one)
		}
	}
	for _, one := range slices.Sorted(maps.Keys(parts)) {
		if !found[one] {
			t.Errorf("%s is in parts, and there is no such package", one)
		}
	}
	for _, one := range slices.Sorted(maps.Keys(uses)) {
		if !slices.Contains(known, one) {
			t.Errorf("%s, in %s: the core understands how work runs and not what it is for", one, uses[one])
		}
	}
	for _, one := range known {
		if uses[one] == "" {
			t.Errorf("%s no longer: take it out of known", one)
		}
	}
}
