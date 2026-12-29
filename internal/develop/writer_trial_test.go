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
	root, base, _ := repository(t)

	t.Run("missing source waits for the full repository editor", func(t *testing.T) {
		hub := githubtest.New(t, map[string]string{
			"docs/old.md":              "old\n",
			"internal/other/source.go": "package other\n\nfunc Needed() {}\n",
		})
		a := &answerer{answer: `{"title":"Need source","explanation":"I need internal/other/source.go to finish this change.","edits":null}`}
		w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
		request := namedRequest(hub.Base)
		request.Repository.Name = githubtest.Name
		reason := waiting(t, w, request, 25)
		if !strings.Contains(reason, "full repository") || !strings.Contains(reason, "internal/other/source.go") {
			t.Fatalf("wait = %q", reason)
		}
		if !strings.Contains(a.question, hub.Base) || strings.Contains(a.question, "package other") {
			t.Fatalf("question should pin %s without the omitted source contents", hub.Base)
		}
	})

	t.Run("oversized answer fails after the scripted call", func(t *testing.T) {
		const limit = 512 << 10
		prefix := `{"title":"At limit","explanation":"PRIVATE-ANSWER-MARKER"`
		suffix := `,"edits":[{"path":"docs/old.md","contents":"small edit"}]}`
		atLimit := prefix + strings.Repeat(" ", limit-len(prefix)-len(suffix)) + suffix
		if len(atLimit) != limit {
			t.Fatalf("control answer is %d bytes, want %d", len(atLimit), limit)
		}
		w := develop.Writer{Answerer: &answerer{answer: atLimit}, LocalRepositories: root}
		if _, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: namedRequest(base)}); err != nil {
			t.Fatalf("valid answer at limit: %v", err)
		}

		a := &answerer{answer: prefix + strings.Repeat(" ", limit-len(prefix)-len(suffix)+1) + suffix}
		w = develop.Writer{Answerer: a, LocalRepositories: root}
		task, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: namedRequest(base)})
		var failure *work.Failure
		if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_PERMITTED {
			t.Fatalf("oversized answer error = %v", err)
		}
		if len(task.Attempts) != 1 || task.Attempts[0].Usage.GetMicrodollars() != 25 {
			t.Fatalf("oversized answer usage = %v", task.Attempts)
		}
		if strings.Contains(err.Error(), "PRIVATE-ANSWER-MARKER") {
			t.Fatal("oversized answer contents leaked into the error")
		}
	})
}
