package develop_test

import (
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
)

// pieces is an answer that replaces pieces of docs/old.md.
func pieces(list string) string {
	return `{"title":"Say more","explanation":"Because.","need":null,"edits":[{"path":"docs/old.md","contents":null,"replace":` + list + `}]}`
}

func TestAnAnswerReplacesPiecesOfAFile(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "one\ntwo\nthree\n"})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	// The second piece is in the file only once the first has been replaced.
	a := &answerer{answer: pieces(`[{"old":"two\n","new":"deux\n"},{"old":"deux\nthree","new":"deux\ntrois"}]`)}

	_, patch, err := run(t, develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}, develop.WriteChange, &changev1.WriteChangeRequest{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patch.Diff, " one\n-two\n-three\n+deux\n+trois\n") {
		t.Errorf("patch = %s", patch.Diff)
	}
}

func TestAPieceThatIsNotThereJustOnceChangesNothing(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "one\ntwo\ntwo\naaa\n"})
	for name, list := range map[string]string{
		"not there":  `[{"old":"four","new":"x"}]`,
		"twice":      `[{"old":"two\n","new":"x"}]`,
		"overlapped": `[{"old":"aa","new":"x"}]`,
		"empty":      `[{"old":"","new":"x"}]`,
		"no pieces":  `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			req := namedRequest(hub.Base)
			req.Repository.Name = githubtest.Name
			w := develop.Writer{Answerer: &answerer{answer: pieces(list)}, LocalRepositories: hub.Repositories}
			if reason := waiting(t, w, req, 25); !strings.Contains(reason, "docs/old.md is not in it exactly once") {
				t.Errorf("waits for %q", reason)
			}
		})
	}
}
