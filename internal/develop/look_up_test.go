package develop_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
)

// asker asks to see files until a question shows them all, and then answers.
type asker struct {
	need      string
	questions []string
}

func (*asker) Name() string           { return "scripted" }
func (*asker) MaxMicrodollars() int64 { return 25 }
func (a *asker) Ask(_ context.Context, question, _ string) (model.Answer, error) {
	a.questions = append(a.questions, question)
	answer := `{"title":"No edit","explanation":"I need the page.","edits":null,"need":` + a.need + `}`
	if strings.Contains(question, `"docs/page.js":"old script\n"`) {
		answer = `{"title":"Say more","explanation":"Because.","edits":[{"path":"docs/page.js","contents":"new script\n"}],"need":null}`
	}
	return model.Answer{Output: json.RawMessage(answer), Usage: &taskv1.Usage{Microdollars: 25}}, nil
}

func TestAWriterAsksOnceForTheFilesThatItIsMissing(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "old\n", "docs/page.js": "old script\n", "docs/page.html": "<p>\n"})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	a := &asker{need: `["docs/page.js","docs/page.html"]`}
	w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}

	task, patch, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patch.Diff, "+new script\n") || len(a.questions) != 2 {
		t.Errorf("after %d questions, patch = %s", len(a.questions), patch.Diff)
	}
	if !strings.Contains(a.questions[0], `"may_need":true`) || !strings.Contains(a.questions[1], `"may_need":false`) {
		t.Errorf("questions = %q", a.questions)
	}
	if task.HandedOffTo == "" || task.Attempts[0].Usage.GetMicrodollars() != 25 {
		t.Errorf("task = %v", task)
	}
}

func TestAWriterWaitsWhereWhatItAsksForCannotBeShown(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{
		"docs/old.md": "old\n", "docs/huge.md": strings.Repeat("a", 511<<10), "gen/made.go": "package gen\n",
	})
	for name, need := range map[string]string{
		"nothing": `[]`, "a file that is not there": `["docs/none.md"]`, "a file that it has": `["docs/old.md"]`,
		"generated code": `["gen/made.go"]`, "too much": `["docs/huge.md"]`,
		"too many": `["a","b","c","d","e","f","g","h","i"]`,
	} {
		t.Run(name, func(t *testing.T) {
			req := namedRequest(hub.Base)
			req.Repository.Name = githubtest.Name
			a := &asker{need: need}
			reason := waiting(t, develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}, req, 25)
			if !strings.Contains(reason, "I need the page.") || len(a.questions) != 1 {
				t.Errorf("after %d questions it waits for %q", len(a.questions), reason)
			}
		})
	}
}
