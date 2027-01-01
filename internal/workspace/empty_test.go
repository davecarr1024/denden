package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// deleted is how a patch begins to delete a file.
func deleted(name string) string {
	return "diff --git a/" + name + " b/" + name + "\ndeleted file mode 100644\n"
}

func TestAFileLeftWithNothingIsDeleted(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{
		"docs/gone": "old\n", "docs/blank": "text\n", "docs/was-empty": "", "gen/a.pb.go": "package a\n",
	})
	rules := Rules{Allow: anything, EmptyDeletes: true}
	answered, err := o.open(base, base).Replace(t.Context(), map[string]string{
		"docs/gone": "", "docs/blank": " \n", "docs/new": "", "gen/a.pb.go": "",
	}, nil, rules)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := o.open(base, base).Edit(t.Context(), shell(": >docs/gone; echo ' ' >docs/blank; : >docs/new; : >gen/a.pb.go"), rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, patch := range []string{string(answered), string(edited)} {
		if !strings.Contains(patch, deleted("docs/gone")) || strings.Count(patch, "\ndeleted file mode ") != 1 {
			t.Errorf("only the emptied file is to be deleted:\n%s", patch)
		}
		if !strings.Contains(patch, "a/docs/blank") || !strings.Contains(patch, "a/gen/a.pb.go") {
			t.Errorf("white space and generated files are changed as ever:\n%s", patch)
		}
		if strings.Contains(patch, "docs/new") || strings.Contains(patch, "docs/was-empty") {
			t.Errorf("a new empty file and an untouched one are left out:\n%s", patch)
		}
	}

	// The patch applies, and a repair of a head with it can bring the file back.
	dir, err := o.open(base, base).Apply(t.Context(), answered, Rules{Allow: anything})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "docs/gone")); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
	head := o.commit(map[string]string{"docs/blank": "text\n", "docs/was-empty": "", "gen/a.pb.go": "package a\n"})
	back, err := o.open(base, head).Replace(t.Context(), map[string]string{"docs/gone": "old\n"}, nil, rules)
	if err != nil || len(back) != 0 {
		t.Errorf("the file did not come back: %v\n%s", err, back)
	}
}

func TestAFileThatMayNotBeChangedCannotBeDeleted(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	const name = "internal/a/a_test.go"
	base := o.commit(map[string]string{name: "package a\n"})
	rules := Rules{Allow: Allowed(nil), EmptyDeletes: true}
	_, err := o.open(base, base).Replace(t.Context(), map[string]string{name: ""}, nil, rules)
	refused(t, err, name, "names it")
	_, err = o.open(base, base).Edit(t.Context(), shell(": >"+name), rules)
	refused(t, err, name, "names it")
}

func TestAnEmptiedFileThatCannotBeRemovedGivesNoPatch(t *testing.T) {
	t.Parallel()
	if err := removeEdited(filepath.Join(t.TempDir(), "none"), "a"); err == nil {
		t.Error("it removed a file of no directory")
	}
	if os.Getuid() == 0 {
		return // Nothing keeps root from removing a file.
	}
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/gone": "old\n"})
	patch, err := o.open(base, base).Edit(t.Context(), shell(": >docs/gone; chmod 500 docs"),
		Rules{Allow: anything, EmptyDeletes: true})
	failed(t, err, "delete an emptied file")
	if patch != nil {
		t.Errorf("patch = %s", patch)
	}
}

// The directory of the files can be replaced after it was looked at.
func TestNothingIsRemovedThroughALinkOutOfTheWorkspace(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	write(t, filepath.Join(outside, "a"), "kept")
	if err := os.Symlink(outside, filepath.Join(root, "files")); err != nil {
		t.Fatal(err)
	}
	if err := removeEdited(root, "files/a"); err == nil {
		t.Error("it went through the link")
	}
	if _, err := os.Stat(filepath.Join(outside, "a")); err != nil {
		t.Error(err)
	}
}

func TestAProgramThatComesBackKeepsItsMode(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{programMode + " docs/run": "run\n", "docs/kept": "old\n"})
	head := o.commit(map[string]string{"docs/kept": "new\n"})
	rules := Rules{Allow: anything, EmptyDeletes: true}
	answered, err := o.open(base, head).Replace(t.Context(), map[string]string{"docs/run": "run\n"}, nil, rules)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := o.open(base, head).Edit(t.Context(), shell("echo run >docs/run"), rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, patch := range []string{string(answered), string(edited)} {
		if strings.Contains(patch, "docs/run") || !strings.Contains(patch, "\n+new\n") {
			t.Errorf("the program is to be as before, and the other change kept:\n%s", patch)
		}
	}
}

func TestDeletionsAreFoundByPath(t *testing.T) {
	t.Parallel()
	// git quotes an unusual name.
	const quoted = "diff --git \"a/docs/\\303\\251\" \"b/docs/\\303\\251\"\ndeleted file mode 100644\n"
	gone := Deletions([]byte(deleted("docs/a") + "diff --git a/docs/b b/docs/b\nindex 1..2\n" + quoted))
	if len(gone) != 2 || gone["docs/a"] != deleted("docs/a") || gone["docs/é"] != quoted {
		t.Errorf("deletions = %q", gone)
	}
	if gone := Deletions([]byte("no patch")); len(gone) != 0 {
		t.Errorf("deletions of no patch = %q", gone)
	}
}

func TestAGeneratorDoesNotReadAnEmptiedFile(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/gone": "old\n", "docs/kept": "kept\n"})
	generator := &Generator{
		Makes: func(name string) bool { return name == "gen/seen" },
		Command: func(to string) *exec.Cmd {
			return exec.Command("sh", "-c", `mkdir "$1/gen" && echo docs/* >"$1/gen/seen"`, "sh", to)
		},
	}
	patch, err := o.open(base, base).Replace(t.Context(), map[string]string{"docs/gone": ""}, generator,
		Rules{Allow: anything, EmptyDeletes: true})
	if err != nil || !strings.Contains(string(patch), deleted("docs/gone")) || !strings.Contains(string(patch), "\n+docs/kept\n") {
		t.Errorf("patch %s, error %v", patch, err)
	}
}
