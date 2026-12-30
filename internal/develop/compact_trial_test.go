package develop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/workspace"
)

// This trial substitutes one exact span in one complete file shown to the
// writer. Neither a new model schema nor a new task contract is registered.
type compactEdit struct{ Commit, Path, Before, After string }

func (e compactEdit) expand(head string, shown map[string]string) (map[string]string, error) {
	old, ok := shown[e.Path]
	if !ok || e.Commit != head || e.Before == "" || strings.HasPrefix(e.Path, "gen/") {
		return nil, errors.New("wrong base for substitution")
	}
	start := strings.Index(old, e.Before)
	// Look again one byte later to include overlapping matches.
	if start < 0 || strings.Contains(old[start+1:], e.Before) {
		return nil, errors.New("substitution needs exactly one match")
	}
	next := old[:start] + e.After + old[start+len(e.Before):]
	if publish.HoldsSecret(e.Path) || publish.HoldsSecret(next) {
		return nil, errors.New("unsafe substitution")
	}
	return map[string]string{e.Path: next}, nil
}

func TestCompactEditRequiresOneMatchAtThePinnedCommit(t *testing.T) {
	t.Parallel()
	shown := map[string]string{"file": "aaa old old ghp_X"}
	for name, edit := range map[string]compactEdit{
		"wrong revision":     {"other", "file", "aaa", "new"},
		"not shown":          {"head", "other", "aaa", "new"},
		"empty":              {"head", "file", "", "new"},
		"missing":            {"head", "file", "gone", "new"},
		"ambiguous":          {"head", "file", "old", "new"},
		"overlapping":        {"head", "file", "aa", "new"},
		"secret across join": {"head", "file", "X", "abcdefghijklmnopqrstuvwx"},
	} {
		if _, err := edit.expand("head", shown); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestCompactEditFitsWhenCompleteContentsDoNot(t *testing.T) {
	t.Parallel()
	const path = "docs/page.md"
	unchanged := strings.Repeat("A line that does not change.\n", 15500)
	addition := strings.Repeat("A new line.\n", 6000)
	hub := githubtest.New(t, map[string]string{path: unchanged + "old\n", "docs/v2.md": "old\n"})
	pin := workspace.Source{Repository: githubtest.Name, Base: hub.Base, Head: hub.Base, LocalRepositories: hub.Repositories}
	open := func() *workspace.Workspace {
		files, err := workspace.Open(t.Context(), pin)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := files.Close(); err != nil {
				t.Error(err)
			}
		})
		return files
	}
	files := open()
	request := &changev1.ChangeRequest{
		Repository: &changev1.Repository{Name: pin.Repository, Commit: pin.Base},
		Text:       "Expand docs/page.md with reference to docs/v2.md.",
	}
	facts := asked(request)
	shown, tree, err := material(t.Context(), files, pin.Head, request, facts)
	if err != nil {
		t.Fatal(err)
	}
	facts["files"], facts["commit"] = shown, pin.Head
	if len(question(answerInstructions+writePrompt, facts)) > materialLimit {
		t.Fatal("the question itself must fit")
	}
	want := unchanged + addition
	reply := map[string]any{"title": "Expand the page", "explanation": "Give examples.",
		"edits": []map[string]string{{"path": path, "contents": want}}}
	full := strings.TrimSpace(question("", reply))
	if _, _, err := replacements([]byte(full), shown, tree); len(full) <= materialLimit || err == nil {
		t.Fatalf("expected oversized refusal for %d bytes, got %v", len(full), err)
	}

	edit := compactEdit{pin.Head, path, "old\n", addition}
	reply["edits"] = []compactEdit{edit}
	if len(question("", reply)) > materialLimit {
		t.Fatal("the compact answer must fit")
	}
	edits, err := edit.expand(pin.Head, shown)
	if err != nil {
		t.Fatal(err)
	}
	rules := workspace.Rules{Allow: workspace.Allowed(request.MayChange)}
	diff, err := files.Replace(t.Context(), edits, nil, rules)
	if err != nil {
		t.Fatal(err)
	}
	patch := &changev1.Patch{Request: request, Title: "Expand the page", Explanation: "Give examples.", Diff: string(diff)}
	if err := answering(request, patch); err != nil {
		t.Fatal(err)
	}
	dir, err := open().Apply(t.Context(), diff, rules)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(got) != want {
		t.Fatalf("reapplied patch did not yield the expected file: %v", err)
	}

	// Shown does not mean writable.
	edit.Path = "docs/v2.md"
	edits, err = edit.expand(pin.Head, shown)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open().Replace(t.Context(), edits, nil, rules); err == nil || !strings.Contains(err.Error(), "only be changed") {
		t.Fatalf("guarded edit: %v", err)
	}
}
