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

// A process can replace the workspace's directory while the editor runs.
func TestNothingIsRemovedFromADirectoryPutInPlaceOfTheWorkspace(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/gone": "old\n"})
	w := o.open(base, base)
	away := filepath.Join(t.TempDir(), "away")
	// The new directory has the repository, so that the patch gets as far as before.
	script := `: >docs/gone; r=$(dirname "$PWD"); mv "$r" '` + away + `'; mkdir -p "$r/files/docs"; ` +
		`cp -R '` + away + `/repo.git' "$r/"; : >"$r/files/docs/gone"`
	patch, err := w.Edit(t.Context(), shell(script), Rules{Allow: anything, EmptyDeletes: true})
	if err != nil || !strings.Contains(string(patch), deleted("docs/gone")) {
		t.Errorf("patch %s, error %v", patch, err)
	}
	if _, err := os.Stat(filepath.Join(w.files(), "docs/gone")); err != nil {
		t.Errorf("it removed a file of the other directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(away, "files/docs/gone")); !os.IsNotExist(err) {
		t.Errorf("the emptied file is still there: %v", err)
	}
}

func TestAnEmptyFileOfTheBaseComesBack(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/was-empty": "", "docs/kept": "old\n"})
	head := o.commit(map[string]string{"docs/kept": "new\n"})
	rules := Rules{Allow: anything, EmptyDeletes: true}
	answered, err := o.open(base, head).Replace(t.Context(), map[string]string{"docs/was-empty": ""}, nil, rules)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := o.open(base, head).Edit(t.Context(), shell(": >docs/was-empty"), rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, patch := range []string{string(answered), string(edited)} {
		if strings.Contains(patch, "docs/was-empty") || !strings.Contains(patch, "\n+new\n") {
			t.Errorf("the empty file is to be as before, and the other change kept:\n%s", patch)
		}
	}
}

func TestAnAnswerRenamesAFileByCase(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/name": "text\n"})
	rules := Rules{Allow: anything, EmptyDeletes: true}
	patch, err := o.open(base, base).Replace(t.Context(), map[string]string{"docs/name": "", "docs/Name": "text\n"}, nil, rules)
	if err != nil || !strings.Contains(string(patch), deleted("docs/name")) || !strings.Contains(string(patch), "b/docs/Name\nnew file mode ") {
		t.Errorf("patch %s, error %v", patch, err)
	}
	// One that keeps its contents is still in the way.
	_, err = o.open(base, base).Replace(t.Context(), map[string]string{"docs/Name": "text\n"}, nil, rules)
	refused(t, err, "docs/name", "but for case")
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

func TestTheLimitOfFilesIsCountedAfterDeletions(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/gone": "old\n"})
	rules := Rules{Allow: anything, EmptyDeletes: true}
	full := func() *Workspace {
		w := o.open(base, base)
		w.limits.files = 1
		return w
	}
	answered, err := full().Replace(t.Context(), map[string]string{"docs/gone": "", "docs/new": "new\n"}, nil, rules)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := full().Edit(t.Context(), shell(": >docs/gone; echo new >docs/new"), rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, patch := range []string{string(answered), string(edited)} {
		if !strings.Contains(patch, deleted("docs/gone")) || !strings.Contains(patch, "\n+new\n") {
			t.Errorf("one file is to take the place of the other:\n%s", patch)
		}
	}
	// Empty files are not without end.
	_, err = full().Edit(t.Context(), shell(": >docs/a; : >docs/b"), rules)
	refused(t, err, "", "too many")
	_, err = full().Replace(t.Context(), map[string]string{"docs/a": "", "docs/b": ""}, nil, rules)
	refused(t, err, "", "too many")
}

func TestARepairMayEmptyAFileThatTheBaseHasEmpty(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/was-empty": "", "docs/kept": "old\n"})
	head := o.commit(map[string]string{"docs/was-empty": "filled\n", "docs/kept": "new\n"})
	rules := Rules{Allow: anything, EmptyDeletes: true}
	answered, err := o.open(base, head).Replace(t.Context(), map[string]string{"docs/was-empty": ""}, nil, rules)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := o.open(base, head).Edit(t.Context(), shell(": >docs/was-empty"), rules)
	if err != nil {
		t.Fatal(err)
	}
	for _, patch := range []string{string(answered), string(edited)} {
		if strings.Contains(patch, "docs/was-empty") || !strings.Contains(patch, "\n+new\n") {
			t.Errorf("the file is to be empty as in the base, and the other change kept:\n%s", patch)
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
