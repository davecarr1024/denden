package develop_test

import (
	"errors"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/workspace"
)

// closedFolder is where no request can have a file written.
const closedFolder = "internal/testkit/"

// What the prompts say of closedFolder has to stay true.
func TestNothingInTheClosedFolderMayBeWritten(t *testing.T) {
	t.Parallel()
	for _, change := range []workspace.Changed{
		{Path: closedFolder + "eventually/another.go", Added: true},
		{Path: closedFolder + "eventually/eventually.go"},
	} {
		for _, named := range [][]string{nil, {change.Path}} {
			err := workspace.Allowed(named)(change)
			var refusal *workspace.Refusal
			if !errors.As(err, &refusal) {
				t.Errorf("%s, with %v named: %v, want a refusal", change.Path, named, err)
			}
		}
	}
}

func TestBothPromptsNameTheGuardedAndClosedFolders(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	w := func(e *editor) develop.Writer { return develop.Writer{Editor: e, LocalRepositories: root} }

	writer := &editor{script: "echo broken >docs/new.md", title: "Add a page", explanation: "Because."}
	_, patch, err := run(t, w(writer), develop.WriteChange, &changev1.WriteChangeRequest{Request: asking(base)})
	if err != nil {
		t.Fatal(err)
	}
	fixer := &editor{script: "echo fixed >docs/new.md", title: "Add a page", explanation: "Because."}
	_, _, err = run(t, w(fixer), develop.FixChange, &changev1.FixChangeRequest{Patch: patch, Checked: &changev1.Checked{
		Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed,
	}})
	if err != nil {
		t.Fatal(err)
	}

	folders := workspace.Guarded()
	if len(folders) == 0 {
		t.Fatal("no folder is guarded")
	}
	for name, question := range map[string]string{"write": writer.question, "fix": fixer.question} {
		// Only the prompt counts, not what the JSON after it happens to say.
		prompt, _, found := strings.Cut(question, "\n{")
		if !found {
			t.Fatalf("the %s question has no JSON:\n%s", name, question)
		}
		for _, folder := range append(folders, closedFolder) {
			if !strings.Contains(prompt, folder) {
				t.Errorf("the %s prompt does not name %s:\n%s", name, folder, prompt)
			}
		}
	}
}
