package develop_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/develop"
)

func TestAWriterDeletesAFileAndARepairCanBringItBack(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	// The head of the change: one file is renamed by emptying it and adding another.
	command := exec.Command("sh", "-c", `git checkout --quiet -b renamed `+base+` && git rm --quiet docs/old.md &&
		mkdir -p docs && echo kept >docs/kept.md && git add -A &&
		git -c user.name=a -c user.email=a@example.com commit --quiet --no-gpg-sign -m renamed && git rev-parse HEAD`)
	command.Dir = filepath.Join(root, "o", "r")
	out, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(string(out))

	a := &answerer{answer: `{"title":"Rename","explanation":"Because.","edits":[` +
		`{"path":"docs/old.md","contents":""},{"path":"docs/kept.md","contents":"kept\n"}]}`}
	answering := develop.Writer{Answerer: a, LocalRepositories: root}
	_, first, err := run(t, answering, develop.WriteChange, &changev1.WriteChangeRequest{Request: namedRequest(base)})
	if err != nil {
		t.Fatal(err)
	}
	const gone = "diff --git a/docs/old.md b/docs/old.md\ndeleted file mode "
	if !strings.Contains(first.Diff, gone) || !strings.Contains(a.question, `return it with "" as its "contents"`) {
		t.Fatalf("diff %s, question %s", first.Diff, a.question)
	}

	in := &changev1.FixChangeRequest{Patch: first, Checked: &changev1.Checked{
		Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed, Log: "missing text",
	}}
	a.answer = `{"title":"No edit","explanation":"It is right.","edits":[]}`
	if _, got, err := run(t, answering, develop.FixChange, in); err != nil || got.Diff != first.Diff {
		t.Errorf("unchanged repair = %v, %v", got, err)
	}
	a.answer = `{"title":"Bring it back","explanation":"It is used.","edits":[{"path":"docs/old.md","contents":"old\nagain\n"}]}`
	_, got, err := run(t, answering, develop.FixChange, in)
	if err != nil || strings.Contains(got.Diff, gone) || !strings.Contains(got.Diff, "\n+again\n") {
		t.Errorf("repair of the answerer = %v, %v", got, err)
	}

	// A deletion that does not show what the base has is not one that was seen.
	forged := &changev1.Patch{
		Request: first.Request, Title: first.Title, Explanation: first.Explanation,
		Diff: "diff --git a/docs/old.md b/docs/old.md\ndeleted file mode 100644\n",
	}
	a.question = ""
	reason := postponed(t, answering, develop.FixChange, &changev1.FixChangeRequest{Patch: forged, Checked: in.Checked}, 0)
	if !strings.Contains(reason, "full repository") || a.question != "" {
		t.Errorf("a deletion that shows nothing: %q, question %s", reason, a.question)
	}

	e := &editor{script: "echo old >docs/old.md", title: "Bring it back", explanation: "It is used."}
	_, got, err = run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.FixChange, in)
	if err != nil || strings.Contains(got.Diff, "docs/old.md") || !strings.Contains(got.Diff, "\n+kept\n") {
		t.Errorf("repair of the editor = %v, %v", got, err)
	}
	for _, want := range []string{"deleted file mode", "To delete a file, leave it with no content"} {
		if !strings.Contains(e.question, want) {
			t.Errorf("the question does not have %q:\n%s", want, e.question)
		}
	}

	// What holds the login, or does not fit, is named and not sent.
	removed := func(name, line string) string {
		return "diff --git a/" + name + " b/" + name + "\ndeleted file mode 100644\n-" + line + "\n"
	}
	in.Patch = &changev1.Patch{
		Request: first.Request, Title: first.Title, Explanation: first.Explanation,
		Diff: first.Diff + removed("docs/login.md", "my-login") + removed("docs/huge.md", strings.Repeat("a", 512<<10)),
	}
	e = &editor{script: "echo old >docs/old.md", title: "Bring it back", explanation: "It is used."}
	if _, _, err := run(t, develop.Writer{Editor: e, Login: "my-login", LocalRepositories: root}, develop.FixChange, in); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.question, `"deleted_left_out":["docs/huge.md","docs/login.md"]`) ||
		!strings.Contains(e.question, "a/docs/old.md") || strings.Contains(e.question, "my-login") {
		t.Errorf("question = %s", e.question[:min(len(e.question), 5000)])
	}
}
