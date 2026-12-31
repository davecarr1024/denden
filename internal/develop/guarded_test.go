package develop_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

// committing makes o/r, and returns where it is and how to commit files to it.
func committing(t *testing.T) (root string, commit func(...string) string) {
	t.Helper()
	root = t.TempDir()
	dir := filepath.Join(root, "o", "r")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		command := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	return root, func(names ...string) string {
		for _, name := range names {
			file := filepath.Join(dir, name)
			if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte("package a\n"), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "-A")
		git("commit", "--quiet", "--no-gpg-sign", "-m", "files")
		return git("rev-parse", "HEAD")
	}
}

func TestAnEditorIsToldWhatItMayNotChange(t *testing.T) {
	t.Parallel()
	root, commit := committing(t)
	base := commit(
		"Makefile", "internal/a/code.go", "internal/a/named_test.go", "internal/a/other_test.go",
		closedFolder+"x.go", "internal/workspace/named.go", "internal/workspace/policy.go",
		// Refused too, but no rule can name them.
		"a*b", "a?b", "a[b", "a]b", "a{b", "a}b", "a!b", `a\b`, "a,b", "a(b", "a)b", "a b",
	)
	head := commit("internal/a/new_test.go")
	request := asking(base)
	request.MayChange = []string{"internal/a/named_test.go", "internal/workspace/named.go"}
	e := &editor{script: "true", title: "Add a test", explanation: "Because."}

	_, _, err := run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.FixChange, &changev1.FixChangeRequest{
		Patch: &changev1.Patch{Request: request},
		Checked: &changev1.Checked{
			Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{closedFolder, "Makefile", "internal/a/other_test.go", closedFolder + "x.go", "internal/workspace/policy.go"}
	if !slices.Equal(e.denied, want) {
		t.Errorf("denied = %q, want %q", e.denied, want)
	}
}

func TestAnEditorIsNotAskedAboutFilesThatCannotBeListed(t *testing.T) {
	t.Parallel()
	root, commit := committing(t)
	base := commit("docs/a.md", "docs/A.md")
	e := &editor{script: "true"}

	_, _, err := run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.WriteChange,
		&changev1.WriteChangeRequest{Request: asking(base)})

	var failure *work.Failure
	if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_PERMITTED || e.question != "" {
		t.Errorf("the error is %v, and the model was asked %q", err, e.question)
	}
}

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
