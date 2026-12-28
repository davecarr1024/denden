package workspace

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// after stores a commit of the files that follows the parents.
func (o *origin) after(message string, files map[string]string, parents ...string) string {
	args := []string{"commit-tree", o.tree(files), "-m", message}
	for _, parent := range parents {
		args = append(args, "-p", parent)
	}
	id := o.run("", args...)
	o.run("", "update-ref", "refs/heads/"+id, id)
	return id
}

func (o *origin) history(base, head string) *Workspace {
	o.t.Helper()
	source := o.source(base, head)
	source.History = true
	w, err := Open(o.t.Context(), source)
	if err != nil {
		o.t.Fatal(err)
	}
	o.t.Cleanup(func() { _ = w.Close() })
	return w
}

func TestEveryCommitSinceTheBaseIsShown(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	root := o.after("root", map[string]string{"a": "1\n"})
	base := o.after("base", map[string]string{"a": "2\n"}, root)
	added := o.after("add private text", map[string]string{"a": "2\n", "b": "private\n"}, base)
	other := o.after("another line", map[string]string{"a": "2\n", "c": "3\n"}, base)
	merge := o.after("merge", map[string]string{"a": "2\n", "c": "3\n"}, added, other)
	w := o.history(base, merge)

	commits, err := w.Commits(t.Context(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}

	var messages []string
	for _, c := range commits {
		messages = append(messages, strings.TrimSpace(c.Message))
	}
	if len(commits) != 3 || messages[2] != "merge" || commits[2].ID != merge || !slices.Contains(messages, "add private text") {
		t.Fatalf("commits = %q", messages)
	}
	// What two commits cancel out is still shown, though no difference has it.
	if patches := commits[0].Patch + commits[1].Patch; !strings.Contains(patches, "+private") {
		t.Errorf("patches = %s", patches)
	}
	difference, err := w.Difference(t.Context(), 1<<20)
	if err != nil || !strings.Contains(difference, "+3") || strings.Contains(difference, "private") {
		t.Errorf("difference = %s, %v", difference, err)
	}
	paths, err := w.ChangedPaths(t.Context())
	if err != nil || !slices.Equal(paths, []string{"b", "c"}) {
		t.Errorf("paths = %q, %v", paths, err)
	}
}

func TestARootCommitThatIsMergedInIsShown(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.after("base", map[string]string{"a": "1\n"})
	unrelated := o.after("unrelated", map[string]string{"dir/b": "from elsewhere\n"})
	merge := o.after("merge", map[string]string{"a": "1\n", "dir/b": "from elsewhere\n"}, base, unrelated)
	head := o.after("remove", map[string]string{"a": "1\n"}, merge)
	w := o.history(base, head)

	commits, err := w.Commits(t.Context(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}

	i := slices.IndexFunc(commits, func(c Commit) bool { return c.ID == unrelated })
	if i < 0 || !strings.Contains(commits[i].Patch, "+from elsewhere") {
		t.Errorf("commits = %+v", commits)
	}
	paths, err := w.ChangedPaths(t.Context())
	if err != nil || !slices.Equal(paths, []string{"dir/b"}) {
		t.Errorf("paths = %q, %v", paths, err)
	}
}

func TestTheLimitCountsForAllCommitsTogether(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	lines := strings.Repeat("x\n", 100)
	base := o.after("base", map[string]string{"a": "1\n"})
	one := o.after("one", map[string]string{"a": "1\n", "b": lines}, base)
	two := o.after("two", map[string]string{"a": "1\n", "b": lines, "c": lines}, one)

	// Each message and patch fits alone.
	if _, err := o.history(base, one).Commits(t.Context(), 600); err != nil {
		t.Fatal(err)
	}
	_, err := o.history(base, two).Commits(t.Context(), 600)
	refused(t, err, "", "more than 600 bytes to show")
}

func TestTooManyTouchedFilesAreRefused(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.after("base", map[string]string{"a": "1\n"})
	added := o.after("add", map[string]string{"a": "1\n", "b": "2\n", "c": "3\n"}, base)
	head := o.after("remove", map[string]string{"a": "1\n"}, added)
	w := o.history(base, head)
	w.limits.changes = 1

	_, err := w.ChangedPaths(t.Context())

	refused(t, err, "", "more than 1 files changed")
}

func TestAFileIsReadOnlyAsText(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.after("base", map[string]string{
		"text": "hello\n", "dir/inside": "x", "binary": "a\x00b", linkMode + " link": "text",
	})
	w := o.history(base, base)

	for path, want := range map[string]string{"text": "hello\n", "dir": "", "binary": "", "link": "", "absent": ""} {
		text, ok, err := w.File(t.Context(), base, path, 100)
		if err != nil || text != want || ok != (want != "") {
			t.Errorf("%s = %q, %t, %v", path, text, ok, err)
		}
	}
	_, _, err := w.File(t.Context(), base, "text", 3)
	refused(t, err, "text", "is over 3 bytes")
}

func TestWhatCannotBeShownWholeIsRefused(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.after("base", map[string]string{"a": "1\n"})
	head := o.after("a longer message than the limit", map[string]string{"a": strings.Repeat("line\n", 100)}, base)
	odd := o.after("odd", map[string]string{"a": "caf\xe9\n"}, base)
	apart := o.after("apart", map[string]string{"a": "1\n"})

	w := o.history(base, head)
	_, err := w.Commits(t.Context(), 10)
	refused(t, err, "", "more than 10 bytes to show")
	_, err = w.Commits(t.Context(), 100)
	refused(t, err, "", "more than 100 bytes to show")
	_, err = w.Difference(t.Context(), 10)
	refused(t, err, "", "more than 10 bytes to show")

	_, err = o.history(base, odd).Commits(t.Context(), 1<<20)
	refused(t, err, "", "text that is not UTF-8")

	_, err = o.history(base, apart).Commits(t.Context(), 1<<20)
	refused(t, err, "", "the base is not an ancestor of the head")

	long := base
	for range maxCommits + 1 {
		long = o.after("again", map[string]string{"a": "1\n"}, long)
	}
	w = o.history(base, long)
	_, err = w.Commits(t.Context(), 1<<20)
	refused(t, err, "", "more than 200 commits")
	_, err = w.ChangedPaths(t.Context())
	refused(t, err, "", "more than 200 commits")
}

func TestAnEndedContextIsNotARefusal(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.after("base", map[string]string{"a": "1"})
	w := o.history(base, base)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var refusal *Refusal
	_, commits := w.Commits(ctx, 100)
	_, difference := w.Difference(ctx, 100)
	_, paths := w.ChangedPaths(ctx)
	_, _, file := w.File(ctx, base, "a", 100)
	for _, err := range []error{commits, difference, paths, file} {
		if !errors.Is(err, context.Canceled) || errors.As(err, &refusal) {
			t.Errorf("error = %v", err)
		}
	}
}
