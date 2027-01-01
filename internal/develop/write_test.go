package develop_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
	"google.golang.org/protobuf/proto"
)

// editor runs a script where a model would change the files.
type editor struct {
	script, title, explanation string
	err                        error
	question                   string
	denied                     []string
}

func (*editor) Name() string           { return "fake-model" }
func (*editor) MaxMicrodollars() int64 { return 1000 }
func (*editor) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{}, errors.New("it was asked and not told to edit")
}

func (e *editor) Edit(ctx context.Context, question, _ string, run func(context.Context, func(string) *exec.Cmd) error, denied ...string) (model.Answer, error) {
	e.question, e.denied = question, denied
	err := run(ctx, func(dir string) *exec.Cmd {
		command := exec.CommandContext(ctx, "sh", "-c", e.script)
		command.Dir, command.WaitDelay = dir, time.Second
		return command
	})
	output, _ := json.Marshal(map[string]string{"title": e.title, "explanation": e.explanation})
	return model.Answer{Output: output, Models: []string{"fake-1"}, Usage: &taskv1.Usage{Microdollars: 10}}, errors.Join(e.err, err)
}

// repository makes o/r with a base commit, and a head that adds docs/new.md. It
// returns where it is, and both commits.
func repository(t *testing.T) (root, base, head string) {
	t.Helper()
	root = t.TempDir()
	dir := filepath.Join(root, "o", "r")
	git := func(args ...string) string {
		command := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(name, content string) string {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", "-A")
		git("commit", "--quiet", "--no-gpg-sign", "-m", name)
		return git("rev-parse", "HEAD")
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	git("init", "--quiet")
	base = commit("docs/old.md", "old\n")
	return root, base, commit("docs/new.md", "broken\n")
}

// run has one worker with this writer fulfil a contract.
func run[In, Out proto.Message](t *testing.T, w develop.Writer, c contract.Contract[In, Out], in In) (*taskv1.Task, Out, error) {
	t.Helper()
	o := worktest.Simulated(t, 5*time.Second)
	o.Worker("w", w.Implementations()...).Start()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", c, in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := worktest.Await(o, h)
	return o.Task(h.ID), out, err
}

func asking(commit string) *changev1.ChangeRequest {
	return &changev1.ChangeRequest{
		Repository: &changev1.Repository{Name: "o/r", Commit: commit}, Text: "say <more>", MayChange: []string{"docs/v2.md"},
	}
}

func TestAWriterTurnsARequestIntoAPatch(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	e := &editor{script: "echo more >>docs/old.md", title: " Say\n more ", explanation: "Because.\n"}

	task, got, err := run(t, develop.Writer{Editor: e, Quota: "my-plan", LocalRepositories: root}, develop.WriteChange, &changev1.WriteChangeRequest{Request: asking(base)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Say more" || got.Explanation != "Because." || !proto.Equal(got.Request, asking(base)) {
		t.Errorf("the patch is %v", got)
	}
	if diff := got.Diff; !strings.Contains(diff, "a/docs/old.md") || !strings.Contains(diff, "\n+more\n") {
		t.Errorf("the diff is %s", diff)
	}
	for _, want := range []string{"AGENTS.md", `"say <more>"`, `["docs/v2.md"]`} {
		if !strings.Contains(e.question, want) {
			t.Errorf("the question does not have %s:\n%s", want, e.question)
		}
	}
	if a := task.Attempts[0]; a.Usage.GetMicrodollars() != 10 || a.Quota != "my-plan" {
		t.Errorf("the attempt is %v, want what it cost, and which plan it drew on", a)
	}
}

func TestAFixGoesOnFromTheHeadAndReturnsTheWholeChange(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	writer := &editor{script: "echo broken >docs/new.md", title: "Add a page", explanation: "Because."}
	_, first, err := run(t, develop.Writer{Editor: writer, LocalRepositories: root}, develop.WriteChange, &changev1.WriteChangeRequest{Request: asking(base)})
	if err != nil {
		t.Fatal(err)
	}
	failure := &changev1.FixChangeRequest{Patch: first, Checked: &changev1.Checked{
		Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed, Log: "docs/new.md is broken",
	}}

	fixer := &editor{script: "grep -q broken docs/new.md && echo fixed >docs/new.md", title: "Add a good page", explanation: "Because."}
	_, got, err := run(t, develop.Writer{Editor: fixer, LocalRepositories: root}, develop.FixChange, failure)
	if err != nil {
		t.Fatal(err)
	}
	if diff := got.Diff; !strings.Contains(diff, "new file mode") || !strings.Contains(diff, "\n+fixed\n") || strings.Contains(diff, "broken") {
		t.Errorf("the diff is not the whole change against the base:\n%s", diff)
	}
	for _, want := range []string{"docs/new.md is broken", "Add a page"} {
		if !strings.Contains(fixer.question, want) {
			t.Errorf("the question does not have %q:\n%s", want, fixer.question)
		}
	}

	reviewed := proto.CloneOf(failure)
	reviewed.Checked.Result, reviewed.Checked.Log = passed, ""
	reviewed.Findings = []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "it lies"), finding(reviewv1.Rank_RANK_SHOULD_FIX, "it is long")}
	if _, _, err = run(t, develop.Writer{Editor: fixer, LocalRepositories: root}, develop.FixChange, reviewed); err != nil {
		t.Fatal(err)
	}
	want := `"findings":[{"rank":"blocking","file":"docs/a.md","problem":"it lies"},{"rank":"should fix","file":"docs/a.md","problem":"it is long"}]`
	if !strings.Contains(fixer.question, want) {
		t.Errorf("the question does not have the findings %s:\n%s", want, fixer.question)
	}

	idle := &editor{script: "true", title: "Other words", explanation: "Nothing is at fault."}
	_, got, err = run(t, develop.Writer{Editor: idle, LocalRepositories: root}, develop.FixChange, failure)
	if err != nil || !proto.Equal(got, first) {
		t.Errorf("a fix that changes nothing returned %v, %v; want the same patch", got, err)
	}
}

func TestAFixerCanDeclineAChange(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	// The head of the change also modifies a file of the base.
	command := exec.Command("sh", "-c", `echo changed >docs/old.md && git add -A &&
		git -c user.name=a -c user.email=a@example.com commit --quiet --no-gpg-sign -m changed &&
		git rev-parse HEAD && git diff `+base+` HEAD`)
	command.Dir = filepath.Join(root, "o", "r")
	out, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	head, diff, _ := strings.Cut(string(out), "\n")
	in := &changev1.FixChangeRequest{
		Patch: &changev1.Patch{Request: asking(base), Diff: diff},
		Checked: &changev1.Checked{
			Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed, Log: "too long",
		},
	}
	e := &editor{script: "true", title: "Decline the whole change.", explanation: "Ask for one line."}
	a := &answerer{answer: `{"title":"Decline the whole change","explanation":"Ask for one line.","edits":null,"need":null}`}

	for name, w := range map[string]develop.Writer{
		"with tools": {Editor: e, LocalRepositories: root},
		"by answer":  {Answerer: a, LocalRepositories: root},
	} {
		_, got, err := run(t, w, develop.FixChange, in)
		var failure *work.Failure
		if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_POSSIBLE ||
			!strings.Contains(failure.Explanation, "declines the whole change; it says: Ask for one line.") {
			t.Errorf("%s it returned %v, %v; want a failure with the fixer's words", name, got, err)
		}
	}
	for _, want := range []string{`"changed_lines":3`, `"check_failed":true`, `"diff":"diff --git a/docs/new.md`, `+changed`, "Decline the whole change"} {
		for _, question := range []string{e.question, a.question} {
			if !strings.Contains(question, want) {
				t.Errorf("the question does not have %s:\n%s", want, question)
			}
		}
	}
}

func TestADeclineIsHeldToWhatItMayDo(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	in := &changev1.FixChangeRequest{
		Patch: &changev1.Patch{Request: asking(base), Title: "Keep me", Diff: "diff --git a/docs/new.md b/docs/new.md\n"},
		Checked: &changev1.Checked{
			Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: passed,
		},
		Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_SHOULD_FIX, Problem: "a smaller thing"}},
	}
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	w := develop.Writer{Editor: &editor{script: "true", title: "Decline the whole change", explanation: "The key is " + secret}, LocalRepositories: root}

	// What passed, with nothing blocking, is not lost by a title.
	var failure *work.Failure
	if _, _, err := run(t, w, develop.FixChange, in); errors.As(err, &failure) && failure.Reason == taskv1.Reason_REASON_NOT_POSSIBLE {
		t.Errorf("a change that passed was declined: %v", err)
	}
	in.Findings[0].Rank = reviewv1.Rank_RANK_BLOCKING
	_, _, err := run(t, w, develop.FixChange, in)
	if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_POSSIBLE || strings.Contains(failure.Explanation, secret) {
		t.Errorf("declined with a secret in the explanation: %v; want a failure without it", err)
	}
}

func TestAFixerIsToldHowManyLinesAChangeHas(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	// Three lines count: the names of the files and what is under gen/ do not. One
	// of the lines removed looks like the name of a file.
	diff := "diff --git a/docs/new.md b/docs/new.md\nnew file mode 100644\n--- /dev/null\n+++ b/docs/new.md\n@@ -0,0 +1 @@\n+broken\n" +
		"diff --git a/docs/old.md b/docs/old.md\n--- a/docs/old.md\n+++ b/docs/old.md\n@@ -1 +1 @@\n--- a rule\n+old\n" +
		"diff --git a/gen/a.pb.go b/gen/a.pb.go\n--- a/gen/a.pb.go\n+++ b/gen/a.pb.go\n@@ -1 +1 @@\n-one\n+two\n" +
		"diff --git \"a/gen/b c\" \"b/gen/b c\"\n--- \"a/gen/b c\"\n+++ \"b/gen/b c\"\n@@ -0,0 +1 @@\n+three\n"
	in := &changev1.FixChangeRequest{
		Patch: &changev1.Patch{Request: asking(base), Diff: diff},
		Checked: &changev1.Checked{
			Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: passed,
		},
	}
	e := &editor{script: "true", title: "Keep it", explanation: "It is right."}

	if _, _, err := run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.FixChange, in); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"changed_lines":3`, `"check_failed":false`} {
		if !strings.Contains(e.question, want) {
			t.Errorf("the question does not have %s:\n%s", want, e.question)
		}
	}
	if strings.Contains(e.question, "a/gen/") {
		t.Errorf("the question shows generated code:\n%s", e.question)
	}

	// What nobody knows is not said.
	in.Patch.Diff, in.Checked.Result = "", changev1.Checked_RESULT_UNSPECIFIED
	if _, _, err := run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.FixChange, in); err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{`"changed_lines":`, `"check_failed":`} {
		if strings.Contains(e.question, unwanted) {
			t.Errorf("the question has %s:\n%s", unwanted, e.question)
		}
	}
}

func TestAnEditThatWillNotDoIsNotPaidForTwice(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	for name, test := range map[string]struct {
		editor editor
		reason taskv1.Reason
		want   string
	}{
		"nothing changed": {
			editor{script: "true", title: "None", explanation: "The request makes no sense."},
			taskv1.Reason_REASON_NOT_POSSIBLE, "changes nothing; the writer says: The request makes no sense.",
		},
		"no words": {editor{script: "echo x >docs/x.md"}, taskv1.Reason_REASON_NOT_POSSIBLE, "a title and an explanation; the writer says: nothing"},
		"bytes that are no text": {
			editor{script: `printf '\377\n' >docs/x.md`, title: "Add", explanation: "Because."}, taskv1.Reason_REASON_NOT_PERMITTED, "binary contents",
		},
		"a file it may not change": {
			editor{script: "echo x >Makefile", title: "Build", explanation: "Because."}, taskv1.Reason_REASON_NOT_PERMITTED, "is not under cmd/",
		},
		"the login in a file": {
			editor{script: "echo my-login >docs/x.md", title: "Tell", explanation: "Because."}, taskv1.Reason_REASON_NOT_PERMITTED, "",
		},
		"the login in the words": {
			editor{script: "echo x >docs/x.md", title: "Tell", explanation: "It is my-login."}, taskv1.Reason_REASON_NOT_PERMITTED, "holds the model's login",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := develop.Writer{Editor: &test.editor, Login: "my-login", LocalRepositories: root}
			task, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: asking(base)})
			var failure *work.Failure
			if !errors.As(err, &failure) || failure.Reason != test.reason || !strings.Contains(failure.Explanation, test.want) {
				t.Errorf("the error is %v, want %s and %q", err, test.reason, test.want)
			}
			if err != nil && strings.Contains(err.Error(), "my-login") {
				t.Errorf("the error %v shows the login", err)
			}
			if len(task.Attempts) != 1 {
				t.Errorf("there were %d attempts, want 1", len(task.Attempts))
			}
		})
	}
	t.Run("a fix", func(t *testing.T) {
		t.Parallel()
		// Taking the whole change back is no fix either.
		e := &editor{script: "rm docs/new.md", title: "None", explanation: "Because."}
		in := &changev1.FixChangeRequest{Patch: &changev1.Patch{Request: asking(base)}, Checked: &changev1.Checked{
			Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}},
		}}
		if _, got, err := run(t, develop.Writer{Editor: e, LocalRepositories: root}, develop.FixChange, in); err == nil {
			t.Errorf("it returned %v, want a failure", got)
		}
	})
}

func TestAWriterTriesAgainAfterAnAccident(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	for name, w := range map[string]develop.Writer{
		"the repository is not there": {Editor: &editor{}, LocalRepositories: t.TempDir()},
		"the model fails":             {Editor: &editor{script: "true", err: errors.New("overloaded")}, LocalRepositories: root},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			task, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: asking(base)})
			if err == nil || len(task.Attempts) < 2 {
				t.Errorf("the error is %v after %d attempts, want more than one", err, len(task.Attempts))
			}
		})
	}
}

func TestCodeIsGeneratedForAContractFileThatTheRequestNames(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	// It stands in for buf, and shows what it was asked and told.
	program := filepath.Join(t.TempDir(), "buf")
	script := "#!/bin/sh\nmkdir -p \"$5/gen/denden/a/v1\"\n{ echo \"$1 $2 $4\"; echo \"$3\"; cat proto/denden/a/v1/a.proto; env; } >\"$5/gen/denden/a/v1/a.pb.go\"\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	request := asking(base)
	request.MayChange = []string{"proto/denden/a/v1/a.proto"}
	in := &changev1.WriteChangeRequest{Request: request}
	e := &editor{script: "mkdir -p proto/denden/a/v1; echo a contract >proto/denden/a/v1/a.proto", title: "Add it", explanation: "Because."}

	_, got, err := run(t, develop.Writer{Editor: e, Generator: program, LocalRepositories: root}, develop.WriteChange, in)
	if err != nil {
		t.Fatal(err)
	}
	_, generated, _ := strings.Cut(got.Diff, "gen/denden/a/v1/a.pb.go")
	if !strings.Contains(generated, "\n+generate --template --output\n") || !strings.Contains(generated, "\n+a contract\n") ||
		strings.Contains(generated, "DENDEN_") {
		t.Errorf("the patch is %s", got.Diff)
	}
	// The worker has a list of plugins of its own, which has to be the one for people.
	people, err := os.ReadFile("../../buf.gen.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, template, _ := strings.Cut(generated, "--output\n")
	settings := regexp.MustCompile(`protoc-gen-[a-z-]+|paths=\w+|gen\b`)
	if want, got := settings.FindAllString(string(people), -1), settings.FindAllString(template, -1); !slices.Equal(got, want) {
		t.Errorf("the worker's template has %q, and buf.gen.yaml %q", got, want)
	}

	e.question = ""
	_, _, err = run(t, develop.Writer{Editor: e, Generator: program + "-missing", LocalRepositories: root}, develop.WriteChange, in)
	if err == nil || !strings.Contains(err.Error(), "no program that generates code") || e.question != "" {
		t.Errorf("got %v, and the model was asked %q", err, e.question)
	}
}
