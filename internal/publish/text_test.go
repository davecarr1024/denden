package publish

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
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

func TestWhatReviewersFoundIsMadeSafe(t *testing.T) {
	const heading = "\n## What the reviewers found\n\n"
	in := &changev1.OpenChangeRequest{Review: "a/review", SecondOpinion: "a/second@"}
	long := slices.Repeat([]*reviewv1.Finding{{Problem: strings.Repeat("a", maxText)}}, 3)
	found := []*reviewv1.Finding{
		{Rank: reviewv1.Rank_RANK_SHOULD_FIX, File: "a.go", Problem: "ask @owner\n## about ghp_abcdefgh\x00ijklmnopqrstuvwx"},
		{Rank: reviewv1.Rank_RANK_MINOR, File: "b.go", Problem: "long"},
	}
	for want, got := range map[string]string{
		heading + "It was opened without a review.\n": reviews(&changev1.OpenChangeRequest{}, opinion{}, opinion{}),
		heading + "**One of two reviews.**\n\ncodex, in task a/review, found:\n\n- **should fix**, a.go: ask @\u200bowner ## about [removed]\n- **minor**, b.go: long\n" +
			"\nTask a/second@\u200b gave no review of this head.\n": reviews(in, opinion{provider: "codex", findings: found}, opinion{}),
		heading + "**One of two reviews.** Codex was out or being spared\n\n**" + ReadAgain + ":** only claude-code has seen this change, because codex-plan was used up or heading to run out.\n" +
			"\nThe next one stood in for codex-plan, which was used up or heading to run out.\n\nclaude-code, in task a/review, found nothing.\n": reviews(
			&changev1.OpenChangeRequest{Review: "a/review"}, opinion{provider: "claude-code", standsFor: "codex-plan"}, opinion{}),
		heading + "codex, in task a/review, found nothing.\n\nclaude-code, in task a/second@\u200b, found nothing.\n": reviews(in, opinion{provider: "codex"}, opinion{provider: "claude-code"}),
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := reviews(in, opinion{provider: "codex", findings: long}, opinion{}); !strings.Contains(got, "a\n- and 2 more\n") {
		t.Errorf("a long review ends with %q", got[max(0, len(got)-200):])
	}
	task := &taskv1.Task{Attempts: []*taskv1.Attempt{{Implementation: "codex/a"}}}
	if got := opinionOf(task, task); got.provider != "" {
		t.Errorf("a review without a value counts as one of %s", got.provider)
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

func TestAnUpdateChangesOnlyTheBaseAndTheDiff(t *testing.T) {
	old := &changev1.Patch{
		Request: &changev1.ChangeRequest{Repository: &changev1.Repository{Name: "o/r", Commit: "a"}, Text: "do it"},
		Diff:    "+a\n", Title: "Do it",
	}
	for name, test := range map[string]struct {
		change func(*changev1.Patch)
		fine   bool
	}{
		"both":           {func(*changev1.Patch) {}, true},
		"the same base":  {func(p *changev1.Patch) { p.Request.Repository.Commit = "a" }, false},
		"no diff":        {func(p *changev1.Patch) { p.Diff = "" }, false},
		"no commit":      {func(p *changev1.Patch) { p.Request.Repository.Commit = "b" }, false},
		"another title":  {func(p *changev1.Patch) { p.Title = "Do that" }, false},
		"another wish":   {func(p *changev1.Patch) { p.Request.Text = "do that" }, false},
		"more to change": {func(p *changev1.Patch) { p.Request.MayChange = []string{"a_test.go"} }, false},
	} {
		moved := proto.CloneOf(old)
		moved.Request.Repository.Commit, moved.Diff = strings.Repeat("b", 40), "+b\n"
		test.change(moved)
		if err := sameChange(&changev1.UpdateChangeRequest{Patch: old}, moved); (err == nil) != test.fine {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := sameChange(&changev1.UpdateChangeRequest{Patch: old}, old); err != nil {
		t.Errorf("a patch that stays as it is: %v", err)
	}
	if err := sameChange(&changev1.UpdateChangeRequest{}, old); err == nil {
		t.Error("a patch came from nothing")
	}
}

func TestOnlyWhatAWorkspaceRefusesIsFinal(t *testing.T) {
	broken, final := errors.New("no space"), new(*work.Failure)
	if err := refused(broken); !errors.Is(err, broken) || errors.As(err, final) {
		t.Errorf("a broken git became %v", err)
	}
	if err := refused(&workspace.Refusal{Path: "a", Reason: "is protected"}); !errors.As(err, final) {
		t.Errorf("a refusal became %v", err)
	}
}
