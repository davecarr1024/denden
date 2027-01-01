package develop_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// answerer has no Edit method. It cannot be handed a directory.
type answerer struct {
	question, schema, answer string
}

func (*answerer) Name() string           { return "scripted" }
func (*answerer) MaxMicrodollars() int64 { return 25 }
func (a *answerer) Ask(_ context.Context, question, schema string) (model.Answer, error) {
	a.question, a.schema = question, schema
	return model.Answer{Output: json.RawMessage(a.answer), Usage: &taskv1.Usage{Microdollars: 25, InputTokens: 123}}, nil
}

const replacement = `{"title":"Say more","explanation":"Because.","edits":[{"path":"docs/old.md","contents":"more\n"}]}`

func namedRequest(base string) *changev1.ChangeRequest {
	request := asking(base)
	request.Text, request.MayChange = "Say more in docs/old.md.", nil
	return request
}

func TestAQuestionProducesACompletePatchEvenForARepair(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	a := &answerer{answer: replacement}
	w := develop.Writer{Answerer: a, Quota: codex.PlanName, LocalRepositories: root}
	request := namedRequest(base)
	task, patch, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patch.Diff, "-old\n+more\n") || patch.Title != "Say more" || patch.Explanation != "Because." || !proto.Equal(patch.Request, request) {
		t.Errorf("patch = %v", patch)
	}
	if !json.Valid([]byte(a.schema)) || !strings.Contains(a.question, base) || !strings.Contains(a.question, `"docs/old.md":"old\n"`) || strings.Contains(a.question, "broken") {
		t.Errorf("schema = %q, question = %s", a.schema, a.question)
	}
	if attempt := task.Attempts[0]; attempt.Quota != codex.PlanName || attempt.Usage.GetMicrodollars() != 25 || attempt.Usage.GetInputTokens() != 123 {
		t.Errorf("wrong plan or usage: %v", attempt)
	}

	// The head already adds a different file. A repair must keep that change.
	previous := &editor{script: "echo broken >docs/new.md", title: "Add a page", explanation: "It was needed."}
	_, first, err := run(t, develop.Writer{Editor: previous, LocalRepositories: root}, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	in := &changev1.FixChangeRequest{Patch: first, Checked: &changev1.Checked{
		Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed, Log: "missing text",
	}, Findings: []*reviewv1.Finding{
		finding(reviewv1.Rank_RANK_BLOCKING, "not enough detail"),
		{Rank: reviewv1.Rank_RANK_BLOCKING, Problem: "Say it shorter.", Source: "the person who decides"},
	}}
	_, got, err := run(t, w, develop.FixChange, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{head, `"docs/new.md":"broken\n"`, "missing text", "not enough detail", `"problem":"Say it shorter.","from":"the person who decides"`, "Add a page", "It was needed.", "diff --git"} {
		if !strings.Contains(a.question, want) {
			t.Errorf("missing %q in %s", want, a.question)
		}
	}
	if !strings.Contains(got.Diff, "+broken\n") || !strings.Contains(got.Diff, "+more\n") {
		t.Errorf("incomplete change: %s", got.Diff)
	}

	// A considered no-op keeps the original patch. Missing information waits.
	a.answer = `{"title":"No edit","explanation":"The check is mistaken.","edits":[]}`
	if _, got, err := run(t, w, develop.FixChange, in); err != nil || !proto.Equal(got, first) {
		t.Errorf("unchanged repair = %v, %v", got, err)
	}
	a.answer = `{"title":"No edit","explanation":"I need another file.","edits":null}`
	if reason := postponed(t, w, develop.FixChange, in, 25); !strings.Contains(reason, "full repository") || !strings.Contains(reason, "I need another file.") {
		t.Errorf("wait = %q", reason)
	}
	a.answer = replacement

	// A head that brings in a file outside the submitted patch must fail.
	in.Patch = patch
	if _, _, err = run(t, w, develop.FixChange, in); err == nil || !strings.Contains(err.Error(), "outside the material") {
		t.Errorf("unexpected file: %v", err)
	}
}

func TestAnAnswerCannotWidenTheChange(t *testing.T) {
	t.Parallel()
	root, _, head := repository(t)
	for name, reply := range map[string]string{
		"missing edits":            `{"title":"No edit","explanation":"I need another file."}`,
		"duplicate field":          strings.Replace(replacement, `"contents":`, `"contents":"x","contents":`, 1),
		"token in a file":          strings.Replace(replacement, `"more\n"`, `"ghp_abcdefghijklmnopqrstuvwx"`, 1),
		"token in a path":          strings.Replace(replacement, "docs/old.md", "docs/ghp_abcdefghijklmnopqrstuvwx", 1),
		"token in the title":       strings.Replace(replacement, "Say more", "ghp_abcdefghijklmnopqrstuvwx", 1),
		"token in the explanation": strings.Replace(replacement, "Because.", "ghp_abcdefghijklmnopqrstuvwx", 1),
		"outside":                  strings.Replace(replacement, "docs/old.md", "../a", 1),
		"no contents":              strings.Replace(replacement, `,"contents":"more\n"`, "", 1),
		"wrong shape":              strings.Replace(replacement, `"contents"`, `"command"`, 1),
		"twice":                    strings.Replace(replacement, `[{`, `[{"path":"docs/old.md","contents":"x"},{`, 1),
		"login":                    strings.Replace(replacement, `"more\n"`, `"my-login"`, 1),
		"too large":                strings.Replace(replacement, `"more\n"`, `"`+strings.Repeat("a", 512<<10)+`"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			w := develop.Writer{Answerer: &answerer{answer: reply}, LocalRepositories: root, Login: "my-login"}
			task, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: namedRequest(head)})
			var failure *work.Failure
			if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_PERMITTED || strings.Contains(err.Error(), "my-login") || strings.Contains(err.Error(), "ghp_") {
				t.Errorf("unsafe answer gave %v", err)
			}
			if len(task.Attempts) != 1 || task.Attempts[0].Usage.GetMicrodollars() != 25 {
				t.Errorf("attempts = %v", task.Attempts)
			}
		})
	}
}

// waiting submits one request to a worker without any other offers.
func waiting(t *testing.T, w develop.Writer, request *changev1.ChangeRequest, cost int64) string {
	t.Helper()
	return postponed(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: request}, cost)
}

func postponed[In proto.Message](t *testing.T, w develop.Writer, c contract.Contract[In, *changev1.Patch], in In, cost int64) string {
	t.Helper()
	o := worktest.Simulated(t, 5*time.Second)
	o.Worker("writer", w.Implementations()...).Start()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", c, in)
	if err != nil {
		t.Fatal(err)
	}
	task := o.Until(h.ID, "postponed", func(task *taskv1.Task) bool { return task.WaitingFor != "" })
	if len(task.Attempts) != 1 || task.Attempts[0].Usage == nil || task.Attempts[0].Usage.Microdollars != cost {
		t.Fatalf("want cost %d, got %v", cost, task.Attempts)
	}
	return task.WaitingFor
}

// An outage of GitHub must not use up what was set aside for a model that was never asked.
func TestAFetchThatFailsCostsNothing(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"AGENTS.md": "guide"})
	for name, w := range map[string]develop.Writer{
		"a model that answers": {Answerer: &answerer{}, LocalRepositories: t.TempDir()},
		"an editor":            {Editor: &editor{}, LocalRepositories: t.TempDir()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := worktest.Simulated(t, 5*time.Second)
			o.Worker("writer", w.Implementations()...).Start()
			h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", develop.WriteChange,
				&changev1.WriteChangeRequest{Request: namedRequest(hub.Base)})
			if err != nil {
				t.Fatal(err)
			}
			for _, attempt := range o.Ended(h.ID).Attempts {
				if attempt.ReservedMicrodollars == 0 || attempt.Usage == nil || attempt.Usage.Microdollars != 0 {
					t.Errorf("an attempt without a question is %v", attempt)
				}
			}
		})
	}
}

func TestIncompleteMaterialWaitsWithoutAsking(t *testing.T) {
	t.Parallel()
	files := map[string]string{"AGENTS.md": "guide", "docs/huge.md": strings.Repeat("a", 512<<10+1)}
	var many []string
	for i := range 33 {
		name := "docs/" + strconv.Itoa(i) + ".md"
		files[name], many = "x", append(many, name)
	}
	hub := githubtest.New(t, files)
	for _, text := range []string{
		"Fix docs/huge.md", "Fix these: " + strings.Join(many, " "), strings.Repeat("a", 512<<10),
	} {
		a := &answerer{answer: replacement}
		req := namedRequest(hub.Base)
		req.Text, req.Repository.Name = text, githubtest.Name
		if reason := waiting(t, develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}, req, 0); !strings.Contains(reason, "full repository") || a.question != "" {
			t.Errorf("got %q, model asked %d bytes", reason, len(a.question))
		}
	}
}

func TestAnAnswerCanAddFiles(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "old\n", "gen/made.go": "package gen\n"})
	// Words that only look like paths do not keep the model from being asked.
	req := namedRequest(hub.Base)
	req.Text, req.Repository.Name = "Add a page, e.g. docs/sub/new.md.", githubtest.Name
	a := &answerer{answer: strings.Replace(replacement, "docs/old.md", "docs/sub/new.md", 1)}
	w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
	_, patch, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patch.Diff, "new file mode") || !strings.Contains(patch.Diff, "+more\n") {
		t.Errorf("patch = %s", patch.Diff)
	}
	if !strings.Contains(a.question, `"tree":["docs/old.md"]`) {
		t.Errorf("question = %s", a.question)
	}

	// The rules for what may be written hold for a new file too.
	a.answer = strings.Replace(replacement, "docs/old.md", "scripts/new.sh", 1)
	if _, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req}); err == nil || !strings.Contains(err.Error(), "not under") {
		t.Errorf("adding outside: %v", err)
	}
}

func TestTheWriterReadsGuidesWithoutOfferingThemForEdits(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{
		"AGENTS.md": "guide", "README.md": "read me", "docs/decisions.md": "decided", "docs/design.md": "design",
		"docs/roadmap.md": "roadmap", "docs/old.md": "old",
	})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	req.Text += " Mention Go 1.26."
	a := &answerer{answer: strings.Replace(replacement, "docs/old.md", "docs/design.md", 1)}
	w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
	// Editing a file that was not shown leaves the request for an editor.
	if reason := waiting(t, w, req, 25); !strings.Contains(reason, "changed docs/design.md") {
		t.Errorf("editing a guide: %q", reason)
	}
	for _, want := range []string{
		`"files":{"docs/old.md":"old"}`,
		`"guides":{"AGENTS.md":"guide","README.md":"read me","docs/decisions.md":"decided","docs/design.md":"design","docs/roadmap.md":"roadmap"}`,
		"Read AGENTS.md, README.md, docs/decisions.md, docs/design.md and docs/roadmap.md",
	} {
		if !strings.Contains(a.question, want) {
			t.Errorf("missing %s: %s", want, a.question)
		}
	}
	// A file that is only named to be read is shown, and may still not be written.
	req.Text += " Follow README.md."
	a.answer = strings.Replace(replacement, "docs/old.md", "README.md", 1)
	if _, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req}); err == nil || !strings.Contains(err.Error(), "not under") {
		t.Errorf("editing a file outside: %v", err)
	}
}

func TestAmbiguousPathsWaitWithoutAsking(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "old", "Docs/new.md": "ambiguous"})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	a := &answerer{answer: replacement}
	if reason := waiting(t, develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}, req, 0); !strings.Contains(reason, "full repository") || a.question != "" {
		t.Errorf("ambiguous paths: %q, question = %s", reason, a.question)
	}
}

func TestAnEmptyAnswerLeavesTheTaskForTheEditorAndKeepsItsCost(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	a := &answerer{answer: `{"title":"No edit","explanation":"I need more files.","edits":[]}`}
	w := develop.Writer{Answerer: a, LocalRepositories: root, Quota: codex.PlanName}
	if reason := waiting(t, w, namedRequest(base), 25); !strings.Contains(reason, "full repository") {
		t.Errorf("wait = %q", reason)
	}
}

func TestShownFilesStillNeedPermission(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"AGENTS.md": "guide", "docs/roadmap.md": ""})
	a := &answerer{answer: strings.Replace(replacement, "docs/old.md", "docs/roadmap.md", 1)}
	w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
	req := namedRequest(hub.Base)
	req.Text, req.Repository.Name = "Fix docs/roadmap.md", githubtest.Name
	in := &changev1.WriteChangeRequest{Request: req}
	if _, _, err := run(t, w, develop.WriteChange, in); err == nil || !strings.Contains(err.Error(), "only be changed") {
		t.Errorf("unnamed permission: %v", err)
	}
	req.MayChange = []string{"docs/roadmap.md"}
	if _, _, err := run(t, w, develop.WriteChange, in); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"AGENTS.md":"guide"`, `"docs/roadmap.md":""`, `"may_change":["docs/roadmap.md"]`} {
		if !strings.Contains(a.question, want) {
			t.Errorf("missing %s: %s", want, a.question)
		}
	}
}

func TestWritingWaitsWhenCodexCannotConfirmRoom(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	for window, why := range map[string]string{`{}`: "how full", `{"usedPercent":80}`: "stops at 80%"} {
		dir := t.TempDir()
		program, called := filepath.Join(dir, "codex"), filepath.Join(dir, "called")
		script := `#!/bin/sh
if [ "$1" = app-server ]; then
    for n in 1 2 3; do read -r line; done
    echo '{"id":2,"result":{"rateLimits":{"primary":` + window + `}}}'
    exit
fi
touch "` + called + `"
`
		if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		w := develop.Writer{Answerer: codex.CLI{Program: program, Model: "test", Charge: 25}, Quota: codex.PlanName, LocalRepositories: root}
		if reason := waiting(t, w, namedRequest(base), 0); !strings.Contains(reason, why) {
			t.Errorf("wait = %q, want %q", reason, why)
		}
		if _, err := os.Stat(called); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("model invoked, stat = %v", err)
		}
	}
}

// What is stored is judged, not what was answered: a NUL cannot be stored, and
// joining words with single spaces can spell the login.
func TestAWaitKeepsOnlyWhatCanBeStored(t *testing.T) {
	t.Parallel()
	root, base, _ := repository(t)
	for explanation, want := range map[string]string{
		`need\u0000this`:                       "need this",
		`my\tlogin`:                            "full repository",
		strings.Repeat("a", 595) + ` my login`: "full repository",
	} {
		a := &answerer{answer: `{"title":"No edit","explanation":"` + explanation + `","edits":null}`}
		w := develop.Writer{Answerer: a, LocalRepositories: root, Login: "my login"}
		if reason := waiting(t, w, namedRequest(base), 25); !strings.Contains(reason, want) || strings.Contains(reason, "my") {
			t.Errorf("wait = %q, want %q", reason, want)
		}
	}
}

func TestTheWriterReadsTheTestsBesideTheCodeAndMayNotChangeThem(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{
		"internal/a/a.go": "package a\n", "internal/a/a_test.go": "package a // named\n",
		"internal/a/other_test.go": "package a\nfunc inFull() {} // other\n", "internal/a/huge_test.go": "package a // " + strings.Repeat("x", 512<<10),
		"internal/b/b_test.go":     "package b // elsewhere\n",
		"internal/a/more.go":       "package a\nconst one, two = 1, 2\nvar three int\ntype four struct{}\nfunc (four) method() {}\nfunc five() { local := 0; _ = local }\n",
		"internal/a/broken.go":     "not Go",
		"internal/b/b.go":          "package b\nfunc elsewhere() {}\n",
		"internal/a/token_test.go": "package a // ghp_abcdefghijklmnopqrstuvwx",
		"internal/a/login_test.go": "package a // my-login",
		// It fits as it is, and not as the question would write it.
		"internal/a/slashes_test.go": "package a\nfunc leftOut() {}\n// " + strings.Repeat(`\`, 300<<10),
	})
	req := namedRequest(hub.Base)
	req.Text, req.Repository.Name = "Change internal/a/a.go", githubtest.Name
	a := &answerer{answer: strings.Replace(replacement, "docs/old.md", "internal/a/other_test.go", 1)}
	w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories, Login: "my-login"}
	// Changing one leaves the request for a writer that has the repository.
	if reason := waiting(t, w, req, 25); !strings.Contains(reason, "internal/a/other_test.go") {
		t.Errorf("wait = %q", reason)
	}
	if !strings.Contains(a.question, `"tests":{"internal/a/a_test.go":"package a // named\n","internal/a/other_test.go":"package a\nfunc inFull() {} // other\n"}`) {
		t.Errorf("question = %s", a.question[:min(len(a.question), 3000)])
	}
	if !strings.Contains(a.question, `"tests_left_out":["internal/a/huge_test.go","internal/a/login_test.go","internal/a/slashes_test.go","internal/a/token_test.go"]`) {
		t.Error("the writer was not told what was left out")
	}
	if !strings.Contains(a.question, `"declared":{"internal/a/more.go":"one two three four five","internal/a/slashes_test.go":"leftOut"}`) {
		t.Error("the writer was not told which names the package already has")
	}
}

func TestTheDeclaredNamesKeepTheirRoomWhereTheTestsFillTheQuestion(t *testing.T) {
	t.Parallel()
	// Each fits, and the two together do not.
	long := "taken" + strings.Repeat("y", 100<<10)
	seed := map[string]string{
		"internal/a/a.go": "package a\n", "internal/a/more.go": "package a\nfunc " + long + "() {}\n",
		"internal/a/a_test.go": "package a // " + strings.Repeat("x", 450<<10),
	}
	hub := githubtest.New(t, seed)
	req := namedRequest(hub.Base)
	req.Text, req.Repository.Name = "Change internal/a/a.go", githubtest.Name
	a := &answerer{answer: strings.Replace(replacement, "docs/old.md", "internal/a/a.go", 1)}
	w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
	if _, _, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.question, `"declared":{"internal/a/more.go":"`+long+`"}`) {
		t.Error("the tests took the room of the names")
	}
	if !strings.Contains(a.question, `"tests_left_out":["internal/a/a_test.go"]`) {
		t.Error("the test did not have to make way")
	}
}
