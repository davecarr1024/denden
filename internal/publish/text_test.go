package publish

import (
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/github"
)

func TestTextFromOutsideIsMadeSafe(t *testing.T) {
	if got := quiet("a\x00b\u202e\n\t@c"); got != "ab\n\t@\u200bc" {
		t.Errorf("got %q", got)
	}
	for given, want := range map[string]string{
		"  One\ntwo":             "One",
		"":                       "A change by Denden",
		strings.Repeat("é", 200): strings.Repeat("é", 100),
	} {
		if got := title(&changev1.Patch{Title: given}); got != want {
			t.Errorf("title of %q is %q", given, got)
		}
	}
	if got := end(strings.Repeat("é", 10), 5); got != "éé" {
		t.Errorf("got %q", got)
	}
}

func TestAKeyThatIsWholeOnlyOncePublishedIsRefused(t *testing.T) {
	// The control character hides the key until quiet removes it.
	const key = "ghp_abcdefgh\x00ijklmnopqrstuvwx"
	p := Publisher{Hub: github.Client{Repository: "o/r"}, LocalRepositories: t.TempDir()}
	for where, c := range map[string]struct{ title, explanation, request string }{
		"title":       {title: key},
		"explanation": {explanation: key},
		"request":     {request: key},
		// quiet keeps the end of a long text, and the title is cut from its start.
		"long title": {title: key + " " + strings.Repeat("a", maxText)},
	} {
		_, err := p.make(t.Context(), &changev1.Patch{
			Request: &changev1.ChangeRequest{Repository: &changev1.Repository{Name: "o/r"}, Text: c.request},
			Diff:    "+a\n", Title: c.title, Explanation: c.explanation,
		})
		if err == nil || !strings.Contains(err.Error(), "key or token") {
			t.Errorf("%s: got %v", where, err)
		}
	}
}

func TestAVerdictIsAboutItsHead(t *testing.T) {
	head := func(commit string) *changev1.Head {
		return &changev1.Head{Repository: &changev1.Repository{Commit: commit}}
	}
	in := &changev1.CheckChangeRequest{Head: head("a")}
	for out, fine := range map[*changev1.Checked]bool{
		{Head: head("a"), Result: changev1.Checked_RESULT_FAILED}: true,
		{Head: head("b"), Result: changev1.Checked_RESULT_PASSED}: false,
		{Head: head("a")}: false,
	} {
		if err := aboutItsHead(in, out); (err == nil) != fine {
			t.Errorf("%v: got %v", out, err)
		}
	}
}

func TestAHeadAndAPullRequestMatchTheirInputs(t *testing.T) {
	commit := strings.Repeat("a", 40)
	head := func(name, commit, base string) *changev1.Head {
		return &changev1.Head{Repository: &changev1.Repository{Name: name, Commit: commit}, Base: base}
	}
	in := &changev1.PublishChangeRequest{Patch: &changev1.Patch{Request: &changev1.ChangeRequest{
		Repository: &changev1.Repository{Name: "o/r", Commit: "base"},
	}}}
	if err := madeFromItsPatch(in, head("o/r", commit, "base")); err != nil {
		t.Error(err)
	}
	for _, wrong := range []*changev1.Head{head("o/r", "short", "base"), head("o/x", commit, "base"), head("o/r", commit, "other")} {
		if madeFromItsPatch(in, wrong) == nil {
			t.Errorf("accepted %v", wrong)
		}
	}
	checked := &changev1.OpenChangeRequest{Checked: &changev1.Checked{Head: head("o/r", commit, "base")}}
	if err := forTheCheckedHead(checked, &changev1.PullRequest{Head: head("o/r", commit, "base")}); err != nil {
		t.Error(err)
	}
	if forTheCheckedHead(checked, &changev1.PullRequest{}) == nil {
		t.Error("accepted no head")
	}
}
