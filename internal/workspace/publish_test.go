package workspace

import (
	"strings"
	"testing"
)

func TestCommitIsTheSameAgainAndPushesOnce(t *testing.T) {
	o := newOrigin(t)
	base := o.commit(map[string]string{"docs/a.md": "a\n"})
	source := Source{Repository: repository, Base: base, Head: base, LocalRepositories: o.root}
	open := func() *Workspace {
		t.Helper()
		w, err := Open(t.Context(), source)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		return w
	}
	w := open()
	first, err := w.Commit(t.Context(), "one")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := open().Commit(t.Context(), "one\n"); err != nil || again != first {
		t.Fatalf("got %s, then %s, %v", first, again, err)
	}
	for range 2 {
		if err := w.Push(t.Context(), source, first, "denden/a", "token"); err != nil {
			t.Fatal(err)
		}
	}
	other, err := w.Commit(t.Context(), "two")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Push(t.Context(), source, other, "denden/a", "token"); err == nil || strings.Contains(err.Error(), "token") {
		t.Fatalf("a branch was moved, or the token shown: %v", err)
	}
	if got := o.run("", "rev-parse", "refs/heads/denden/a"); got != first {
		t.Fatalf("the branch is at %s, not %s", got, first)
	}
	if err := w.Push(t.Context(), Source{}, first, "denden/b", "token"); err == nil {
		t.Error("pushed to no repository")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit(t.Context(), "one"); err == nil {
		t.Error("committed in a closed workspace")
	}
	if err := w.Push(t.Context(), source, first, "denden/b", "token"); err == nil {
		t.Error("pushed from a closed workspace")
	}
}

func TestCommitDateNeedsACommitter(t *testing.T) {
	if date, err := commitDate([]byte("tree x\ncommitter a <b> 12 +0100\n\nm")); err != nil || date != "12" {
		t.Errorf("got %q, %v", date, err)
	}
	if _, err := commitDate([]byte("tree x\n\ncommitter a <b> 12 +0100")); err == nil {
		t.Error("a date was taken from the message")
	}
}
