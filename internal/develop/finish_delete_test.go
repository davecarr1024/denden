package develop_test

import (
	"errors"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/work"
)

func TestAWriterThatChangesNothingShowsNoSecret(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	e := &editor{script: "true", title: "None", explanation: "The key is " + secret}

	_, _, err := run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.WriteChange,
		&changev1.WriteChangeRequest{Request: asking(base)})
	var failure *work.Failure
	if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_POSSIBLE ||
		!strings.Contains(failure.Explanation, "the writer says: nothing that can be shown") || strings.Contains(failure.Explanation, secret) {
		t.Errorf("the error is %v, want a failure without the secret", err)
	}
}

func TestEditsUnderADeclineThatMayNotBeMadeKeepTheTitle(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	in := &changev1.FixChangeRequest{
		Patch: &changev1.Patch{Request: asking(base), Title: "Keep me", Diff: "diff --git a/docs/new.md b/docs/new.md\n"},
		Checked: &changev1.Checked{
			Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: passed,
		},
	}
	e := &editor{script: "echo fixed >docs/new.md", title: "Decline the whole change.", explanation: "Because."}

	_, got, err := run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.FixChange, in)
	if err != nil || got.Title != "Keep me" || !strings.Contains(got.Diff, "\n+fixed\n") {
		t.Errorf("it returned %v, %v; want the edits under the title of the change", got, err)
	}
	if want := `"deleted_left_out" names those whose text could not be shown`; !strings.Contains(e.question, want) {
		t.Errorf("the question does not have %s:\n%s", want, e.question)
	}
}
