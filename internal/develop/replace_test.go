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
	if !strings.Contains(a.question, "such as a closing") {
		t.Errorf("the question does not say what an old piece should be: %s", a.question)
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

func TestAPieceWithoutItsNewTextIsRefused(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "one\ntwo\n"})
	for name, list := range map[string]string{"missing": `[{"old":"two\n"}]`, "null": `[{"old":"two\n","new":null}]`} {
		t.Run(name, func(t *testing.T) {
			req := namedRequest(hub.Base)
			req.Repository.Name = githubtest.Name
			w := develop.Writer{Answerer: &answerer{answer: pieces(list)}, LocalRepositories: hub.Repositories}
			_, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req})
			if err == nil || !strings.Contains(err.Error(), "not a list of new files") {
				t.Errorf("error = %v", err)
			}
		})
	}
}

// What an answer and a patch may take is limited, not how long the file is.
func TestASmallPieceOfALongFileIsReplaced(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a line of a long file\n", 20_000)
	hub := githubtest.New(t, map[string]string{"docs/old.md": "one\n" + long})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	more := strings.Repeat("b", 100<<10)
	w := develop.Writer{Answerer: &answerer{answer: pieces(`[{"old":"one\n","new":"` + more + `\n"}]`)}, LocalRepositories: hub.Repositories}

	if _, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req}); err != nil {
		t.Fatal(err)
	}
}
