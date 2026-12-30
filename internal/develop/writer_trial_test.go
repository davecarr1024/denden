package develop_test

import (
	"errors"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestBoundedWriterDistinguishesMissingMaterialFromOversizedAnswer(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{
		"docs/old.md":              "old\n",
		"internal/other/source.go": "package other\n\nfunc Needed() {}\n",
	})
	request := namedRequest(hub.Base)
	request.Repository.Name = githubtest.Name

	t.Run("missing source waits for the full repository editor", func(t *testing.T) {
		a := &answerer{answer: `{"title":"Need source","explanation":"I need internal/other/source.go to finish this change.","edits":null}`}
		w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
		reason := waiting(t, w, request, 25)
		if !strings.Contains(reason, "full repository") || !strings.Contains(reason, "internal/other/source.go") {
			t.Fatalf("wait = %q", reason)
		}
		if !strings.Contains(a.question, hub.Base) || strings.Contains(a.question, "package other") {
			t.Fatalf("question should pin %s without the omitted source contents", hub.Base)
		}
	})

	refused := func(t *testing.T, reply, want string) {
		t.Helper()
		w := develop.Writer{Answerer: &answerer{answer: reply}, LocalRepositories: hub.Repositories}
		task, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
		var failure *work.Failure
		if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_PERMITTED || failure.Explanation != want {
			t.Fatalf("answer error = %v, want refusal %q", err, want)
		}
		if len(task.Attempts) != 1 || task.Attempts[0].Usage.GetMicrodollars() != 25 {
			t.Fatalf("answer usage = %v", task.Attempts)
		}
		if strings.Contains(err.Error(), "PRIVATE-ANSWER-MARKER") {
			t.Fatal("answer contents leaked into the error")
		}
	}

	t.Run("invalid answer lacks edits", func(t *testing.T) {
		refused(t, `{"title":"Incomplete","explanation":"PRIVATE-ANSWER-MARKER"}`,
			"refused: the answer is not a list of complete contents of new files and of files shown")
	})

	t.Run("oversized answer fails after the scripted call", func(t *testing.T) {
		const limit = 512 << 10
		prefix := `{"title":"At limit","explanation":"PRIVATE-ANSWER-MARKER"`
		suffix := `,"edits":[{"path":"docs/old.md","contents":"small edit"}]}`
		atLimit := prefix + strings.Repeat(" ", limit-len(prefix)-len(suffix)) + suffix
		w := develop.Writer{Answerer: &answerer{answer: atLimit}, LocalRepositories: hub.Repositories}
		in := &changev1.WriteChangeRequest{Request: request}
		if _, _, err := run(t, w, develop.WriteChange, in); err != nil {
			t.Fatalf("valid answer at limit: %v", err)
		}

		// Keep the extra byte inside JSON; decoding drops trailing whitespace.
		overLimit := atLimit[:len(atLimit)-1] + " " + atLimit[len(atLimit)-1:]
		refused(t, overLimit, "refused: the answer exceeds the limit of 524288 bytes")
	})
}
