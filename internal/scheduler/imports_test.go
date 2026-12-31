package scheduler_test

import (
	"maps"
	"os/exec"
	"slices"
	"strings"
	"testing"

	// The go command reads the sources unseen by go test, which would repeat an old
	// result after a change. These put them into this test's build.
	_ "github.com/davecarr1024/denden/internal/contract"
	_ "github.com/davecarr1024/denden/internal/scheduler"
	_ "github.com/davecarr1024/denden/internal/task"
	_ "github.com/davecarr1024/denden/internal/work"
)

// What runs the work must not know what an application means, so it imports only these.
func TestTheSchedulerKnowsNoApplication(t *testing.T) {
	t.Parallel()
	const module = "github.com/davecarr1024/denden/"
	allowed := []string{
		"gen/denden/contract/v1",
		"gen/denden/plan/v1",
		"gen/denden/task/v1",
		"gen/denden/task/v1/taskv1connect",
		"gen/denden/view/v1",
		"gen/denden/view/v1/viewv1connect",
		"internal/build",
		"internal/contract",
		"internal/plans",
		"internal/plans/readingage",
		"internal/postgres",
		"internal/rpcerr",
		"internal/task",
		"internal/value",
		"internal/view",
	}

	// -deps follows every import and leaves out those of tests.
	list := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", `{{.ImportPath}} {{join .Imports " "}}`,
		module+"internal/task", module+"internal/scheduler", module+"internal/work", module+"internal/contract")
	var complaint strings.Builder
	list.Stderr = &complaint
	out, err := list.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, complaint.String())
	}

	importers := map[string][]string{}
	for line := range strings.Lines(string(out)) {
		names := strings.Fields(line)
		from, ours := strings.CutPrefix(names[0], module)
		if !ours {
			continue
		}
		for _, name := range names[1:] {
			if imported, ours := strings.CutPrefix(name, module); ours {
				importers[imported] = append(importers[imported], from)
			}
		}
	}
	for _, imported := range slices.Sorted(maps.Keys(importers)) {
		if !slices.Contains(allowed, imported) {
			t.Errorf("%s is imported by %s: the scheduler understands how work runs and not what it is for",
				imported, strings.Join(importers[imported], ", "))
		}
	}
}
