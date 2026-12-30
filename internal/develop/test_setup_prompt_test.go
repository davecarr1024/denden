package develop_test

import (
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/develop"
)

func TestWritersReceivePerTestSetupGuidance(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	for _, provider := range []string{"Claude", "Codex"} {
		t.Run(provider, func(t *testing.T) {
			e := &editor{script: "echo broken >docs/new.md", title: "Add a page", explanation: "Because."}
			a := &answerer{answer: `{"title":"Add a page","explanation":"Because.","edits":[{"path":"docs/new.md","contents":"broken\n"}]}`}
			w := develop.Writer{Editor: e, LocalRepositories: root}
			question := &e.question
			if provider == "Codex" {
				w.Answerer, question = a, &a.question
			}
			check := func(stage string) {
				t.Helper()
				prompt, _, _ := strings.Cut(*question, "\n{")
				words := strings.Join(strings.Fields(prompt), " ")
				for _, want := range []string{
					"Do not add TestMain or init to any Go test file, even a new file or one the request explicitly permits",
					"Call a helper from each test that needs setup and register teardown with t.Cleanup",
					"explain the obstacle rather than move startup code into production or skip a test",
				} {
					if !strings.Contains(words, want) {
						t.Errorf("%s prompt does not say %q", stage, want)
					}
				}
				*question = ""
			}

			in := &changev1.WriteChangeRequest{Request: asking(base)}
			_, patch, err := run(t, w, develop.WriteChange, in)
			if err != nil {
				t.Fatal(err)
			}
			check("first write")

			in.LookAt = []string{"docs/old.md"}
			if _, _, err := run(t, w, develop.WriteChange, in); err != nil {
				t.Fatal(err)
			}
			check("write after lookup")

			_, _, err = run(t, w, develop.FixChange, &changev1.FixChangeRequest{Patch: patch, Checked: &changev1.Checked{
				Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed,
			}})
			if err != nil {
				t.Fatal(err)
			}
			check("repair")
		})
	}
}
