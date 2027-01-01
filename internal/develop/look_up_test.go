package develop_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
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
	if !strings.Contains(a.questions[0], "the guides cannot be asked for") {
		t.Errorf("the first question does not say that guides cannot be asked for: %s", a.questions[0])
	}
	if task.HandedOffTo == "" || task.Attempts[0].Usage.GetMicrodollars() != 25 {
		t.Errorf("task = %v", task)
	}
}

func TestAWriterWaitsWhereWhatItAsksForCannotBeShown(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{
		"docs/old.md": "old\n", "README.md": "guide\n", "docs/lines.md": strings.Repeat("\n", 300<<10), "docs/huge.md": strings.Repeat("a", 511<<10), "gen/made.go": "package gen\n",
	})
	for name, need := range map[string]string{
		"nothing": `[]`, "a file that is not there": `["docs/none.md"]`, "a file that it has": `["docs/old.md"]`,
		"generated code": `["gen/made.go"]`, "too much": `["docs/huge.md"]`, "too much as written": `["docs/lines.md"]`,
		"too many": `["a","b","c","d","e","f","g","h","i"]`, "a guide": `["README.md"]`,
	} {
		t.Run(name, func(t *testing.T) {
			req := namedRequest(hub.Base)
			req.Repository.Name = githubtest.Name
			a := &asker{need: need}
			reason := waiting(t, develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}, req, 25)
			if !strings.Contains(reason, "I need the page.") || len(a.questions) != 1 {
				t.Errorf("after %d questions it waits for %q", len(a.questions), reason)
			}
			var names []string
			if err := json.Unmarshal([]byte(need), &names); err != nil {
				t.Fatal(err)
			}
			told := "the files it asked for could not be shown"
			if len(names) == 0 {
				if strings.Contains(reason, told) {
					t.Errorf("it names files where none were asked for: %q", reason)
				}
			} else if !strings.Contains(reason, told+": "+strings.Join(names, ", ")) {
				t.Errorf("it waits for %q", reason)
			}
		})
	}
}

func TestAWaitDoesNotNameWhatHoldsTheLogin(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "old\n"})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	w := develop.Writer{Answerer: &asker{need: `["docs/my-login.md"]`}, LocalRepositories: hub.Repositories, Login: "my-login"}

	reason := waiting(t, w, req, 25)
	if !strings.Contains(reason, "could not be shown") || strings.Contains(reason, "my-login") {
		t.Errorf("it waits for %q", reason)
	}
}

func TestAWriterIsShownThoseOfTheFilesThatCanBe(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"docs/old.md": "old\n", "docs/page.js": "old script\n", "README.md": "guide\n",
		"docs/huge.md": strings.Repeat("a", 511<<10), "gen/made.go": "package gen\n",
	}
	need := []string{"docs/none.md", "README.md", "gen/made.go", "docs/old.md", "docs/huge.md", "docs/page.js", "docs/page.js"}
	// With the page these are one more than may be asked for.
	for i := range 8 {
		name := "docs/more" + strconv.Itoa(i) + ".md"
		files[name], need = "x\n", append(need, name)
	}
	hub := githubtest.New(t, files)
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	list, err := json.Marshal(need)
	if err != nil {
		t.Fatal(err)
	}
	a := &asker{need: string(list)}

	_, patch, err := run(t, develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}, develop.WriteChange,
		&changev1.WriteChangeRequest{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(patch.Diff, "+new script\n") || len(a.questions) != 2 {
		t.Fatalf("after %d questions, patch = %s", len(a.questions), patch.Diff)
	}
	if !strings.Contains(a.questions[1], `"docs/more6.md":"x\n"`) || strings.Contains(a.questions[1], `"docs/more7.md":"x\n"`) {
		t.Errorf("the second question does not show the first 8 that can be: %s", a.questions[1])
	}
}

// Neither a file that may not be part of a question, nor one that the guides
// leave no room for, keeps the others from being shown.
func TestAWriterIsNotShownWhatTheSecondQuestionCannotHold(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ held, content, guide string }{
		"the login":               {"docs/held.md", "token = my-login\n", "guide\n"},
		"more than is read":       {"docs/held.md", strings.Repeat("a", 512<<10+1), "guide\n"},
		"no room beside a guide":  {"docs/held.md", strings.Repeat("a", 250<<10), strings.Repeat("b", 300<<10)},
		"no room for the writing": {"docs/held.md", strings.Repeat("\n", 150<<10), strings.Repeat("b", 300<<10)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hub := githubtest.New(t, map[string]string{
				"docs/old.md": "old\n", "docs/page.js": "old script\n", "docs/design.md": c.guide, c.held: c.content,
			})
			req := namedRequest(hub.Base)
			req.Repository.Name = githubtest.Name
			a := &asker{need: `["` + c.held + `","docs/page.js"]`}
			w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories, Login: "my-login"}

			_, patch, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(patch.Diff, "+new script\n") || len(a.questions) != 2 {
				t.Fatalf("after %d questions, patch = %s", len(a.questions), patch.Diff)
			}
			if strings.Contains(a.questions[1], `"`+c.held+`":`) {
				t.Error("the second question shows what it cannot hold")
			}
		})
	}
}

// guideChanger asks for files, and once it is shown the page gives the guide
// these contents.
type guideChanger struct {
	asker
	contents string
}

func (g *guideChanger) Ask(_ context.Context, question, _ string) (model.Answer, error) {
	g.questions = append(g.questions, question)
	answer := `{"title":"No edit","explanation":"I need the page.","edits":null,"need":` + g.need + `}`
	if strings.Contains(question, `"docs/page.js":"old script\n"`) {
		answer = `{"title":"Say more","explanation":"Because.","edits":[{"path":"docs/design.md","contents":` + strconv.Quote(g.contents) + `}],"need":null}`
	}
	return model.Answer{Output: json.RawMessage(answer), Usage: &taskv1.Usage{Microdollars: 25}}, nil
}

func TestAfterALookUpAGuideIsChangedOnlyIfTheRequestPermitsIt(t *testing.T) {
	t.Parallel()
	// A guide under docs/, because one at the top can never be written.
	hub := githubtest.New(t, map[string]string{"docs/design.md": "guide\n", "docs/old.md": "old\n", "docs/page.js": "old script\n"})
	named, unnamed := "Say more, as docs/design.md says.", "Say more in docs/old.md."
	plain, asked := `["docs/page.js"]`, `["docs/design.md","docs/page.js"]`
	for name, c := range map[string]struct {
		text, need, contents string
		permitted            bool
	}{
		"the task names it":                {named, plain, "more\n", false},
		"the task names it, to be deleted": {named, plain, "", false},
		"the writer asks for it":           {unnamed, asked, "more\n", false},
		"permitted, and the task names it": {named, plain, "more\n", true},
		"permitted, and the writer asks":   {unnamed, asked, "more\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			req := namedRequest(hub.Base)
			req.Repository.Name, req.Text = githubtest.Name, c.text
			if c.permitted {
				req.MayChange = []string{"docs/design.md"}
			}
			g := &guideChanger{asker: asker{need: c.need}, contents: c.contents}
			w := develop.Writer{Answerer: g, LocalRepositories: hub.Repositories}

			if c.permitted {
				_, patch, err := run(t, w, develop.WriteChange, &changev1.WriteChangeRequest{Request: req})
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(patch.Diff, "-guide\n+more\n") || len(g.questions) != 2 {
					t.Errorf("after %d questions, patch = %s", len(g.questions), patch.Diff)
				}
				return
			}
			o := worktest.Simulated(t, 5*time.Second)
			o.Worker("writer", w.Implementations()...).Start()
			h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", develop.WriteChange,
				&changev1.WriteChangeRequest{Request: req})
			if err != nil {
				t.Fatal(err)
			}
			second := o.Until(h.ID+"/again", "put off", func(task *taskv1.Task) bool { return task.WaitingFor != "" })
			if !strings.Contains(second.WaitingFor, "it would have changed docs/design.md, which it was not given to change") {
				t.Errorf("it waits for %q", second.WaitingFor)
			}
			if len(g.questions) != 2 || !strings.Contains(g.questions[1], `"guides":{"docs/design.md":"guide\n"}`) {
				t.Errorf("questions = %q", g.questions)
			}
		})
	}
}

// breaker takes the repository of the workspace away while it is first asked.
type breaker struct {
	asker
	t    *testing.T
	temp string
}

func (b *breaker) Ask(ctx context.Context, question, schema string) (model.Answer, error) {
	if len(b.questions) == 0 {
		found, err := filepath.Glob(filepath.Join(b.temp, "denden-workspace-*", "repo.git"))
		if err != nil || len(found) != 1 {
			b.t.Errorf("found %q: %v", found, err)
		}
		for _, dir := range found {
			if err := os.RemoveAll(dir); err != nil {
				b.t.Error(err)
			}
		}
	}
	return b.asker.Ask(ctx, question, schema)
}

// It is not parallel, because it says where the workspaces are made.
func TestAFileThatCannotBeReadIsTriedAgain(t *testing.T) {
	hub := githubtest.New(t, map[string]string{"docs/old.md": "old\n", "docs/page.js": "old script\n"})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	b := &breaker{asker: asker{need: `["docs/page.js"]`}, t: t, temp: temp}

	_, patch, err := run(t, develop.Writer{Answerer: b, LocalRepositories: hub.Repositories}, develop.WriteChange,
		&changev1.WriteChangeRequest{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	// The attempt that could not read fails, and the next one asks again.
	if !strings.Contains(patch.Diff, "+new script\n") || len(b.questions) != 3 {
		t.Errorf("after %d questions, patch = %s", len(b.questions), patch.Diff)
	}
}

// A second write is refused where all that may be shown is shown already.
func TestAWriterWaitsWhereOneMoreFileWouldBeTooMany(t *testing.T) {
	t.Parallel()
	files := map[string]string{"docs/more.md": "more\n"}
	var named []string
	for i := range 32 {
		name := "docs/" + strconv.Itoa(i) + ".md"
		files[name], named = "x\n", append(named, name)
	}
	hub := githubtest.New(t, files)
	req := namedRequest(hub.Base)
	req.Repository.Name, req.Text = githubtest.Name, "Change "+strings.Join(named, " ")
	a := &asker{need: `["docs/more.md"]`}

	waiting(t, develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}, req, 25)
}

// The version of the earlier task is checked before it is taken for the second
// write. The second write waits all along, so any question would be the first's.
func TestAnEarlierTaskIsTakenOnlyIfThisProgramTakesItsVersion(t *testing.T) {
	t.Parallel()
	current := develop.WriteChange.Version
	// What the first version looked like is not recorded, so no program takes it.
	for name, version := range map[string]int32{"unknown": 1, "older": 2, "the same": current, "newer": current + 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hub := githubtest.New(t, map[string]string{"docs/old.md": "old\n"})
			req := namedRequest(hub.Base)
			req.Repository.Name = githubtest.Name
			a := &asker{need: `[]`}
			w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
			o := worktest.Simulated(t, 5*time.Second)
			var stopped atomic.Bool
			stops := work.Implement(develop.WriteChange, "stops", "v1",
				func(ctx context.Context, task *work.Task, in *changev1.WriteChangeRequest) (work.Result[*changev1.Patch], error) {
					var none work.Result[*changev1.Patch]
					if len(in.LookAt) > 0 {
						return none, &work.Postponement{Delay: time.Hour, WaitingFor: "the writer"}
					}
					if stopped.Swap(true) {
						return none, &work.Postponement{Delay: time.Second, WaitingFor: "the writer"}
					}
					p := work.NewPlan(ctx, task)
					work.Step(p, "again", develop.WriteChange, &changev1.WriteChangeRequest{Request: in.Request, LookAt: []string{"docs/old.md"}})
					return none, errors.Join(errors.New("the worker stopped"), p.Err)
				})
			first := o.Worker("first", stops).Start()
			h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", develop.WriteChange,
				&changev1.WriteChangeRequest{Request: req})
			if err != nil {
				t.Fatal(err)
			}
			o.Until(h.ID+"/again", "put off", func(task *taskv1.Task) bool { return task.WaitingFor != "" })
			first.Stop()
			first.Wait()
			writer := o.Worker("writer", w.Implementations()...)
			other := &worktest.Faulty{TaskServiceClient: o.Tasks}
			other.Alter(func(response any) {
				if got, ok := response.(*taskv1.GetResponse); ok {
					got.Task.ContractVersion = version
				}
			})
			writer.Tasks = other
			writer.Start()

			task := o.Until(h.ID, "handed off, refused or over", func(task *taskv1.Task) bool {
				return task.HandedOffTo != "" || task.Outcome != nil || strings.Contains(task.WaitingFor, "differ")
			})
			if develop.WriteChange.Takes(version) {
				if task.HandedOffTo != h.ID+"/again" {
					t.Errorf("task = %v", task)
				}
			} else {
				// A program that reads the other version can still take it.
				if task.Outcome != nil || task.HandedOffTo != "" {
					t.Errorf("task = %v", task)
				}
				why := task.WaitingFor
				for _, part := range []string{
					"the versions of " + develop.WriteChange.Name + " differ",
					"has version " + strconv.Itoa(int(version)) + ",",
					"reads it as version " + strconv.Itoa(int(current)),
				} {
					if !strings.Contains(why, part) {
						t.Errorf("it waits for %q, want %q in it", why, part)
					}
				}
			}
			last := task.Attempts[len(task.Attempts)-1]
			if last.Usage == nil || last.Usage.Microdollars != 0 || len(a.questions) != 0 {
				t.Errorf("after %d questions, the last attempt used %v", len(a.questions), last.Usage)
			}
		})
	}
}

// An attempt that stopped after it asked for files hands off to what it
// submitted, without asking a model again.
func TestAnAttemptThatStartsOverDoesNotAskTwice(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "old\n", "docs/page.js": "old script\n"})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	a := &asker{need: `["docs/other.js"]`}
	w := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
	o := worktest.Simulated(t, 5*time.Second)
	var stopped atomic.Bool
	stops := work.Implement(develop.WriteChange, "stops", "v1",
		func(ctx context.Context, task *work.Task, in *changev1.WriteChangeRequest) (work.Result[*changev1.Patch], error) {
			var none work.Result[*changev1.Patch]
			if len(in.LookAt) > 0 || stopped.Swap(true) {
				return none, &work.Postponement{Delay: time.Second, WaitingFor: "the writer"}
			}
			p := work.NewPlan(ctx, task)
			work.Step(p, "again", develop.WriteChange, &changev1.WriteChangeRequest{Request: in.Request, LookAt: []string{"docs/page.js"}})
			return none, errors.Join(errors.New("the worker stopped"), p.Err)
		})
	first := o.Worker("first", stops).Start()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", develop.WriteChange,
		&changev1.WriteChangeRequest{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	o.Until(h.ID, "tried once", func(task *taskv1.Task) bool { return len(task.Attempts) > 0 && task.Attempts[0].EndedAt != nil })
	first.Stop()
	first.Wait()
	// The next attempt cannot look for what was submitted, and tries again.
	writer := o.Worker("writer", w.Implementations()...)
	faulty := &worktest.Faulty{TaskServiceClient: o.Tasks}
	faulty.Next("Get", worktest.Refused(connect.CodeInternal))
	writer.Tasks = faulty
	writer.Start()

	patch, err := worktest.Await(o, h)
	if err != nil {
		t.Fatal(err)
	}
	// Neither the attempt that could not look nor the one that handed off spent
	// anything.
	for _, attempt := range o.Task(h.ID).Attempts[1:] {
		if attempt.Usage == nil || attempt.Usage.Microdollars != 0 {
			t.Errorf("attempt %d used %v", attempt.Number, attempt.Usage)
		}
	}
	if !strings.Contains(patch.Diff, "+new script\n") || len(a.questions) != 1 {
		t.Errorf("after %d questions, patch = %s", len(a.questions), patch.Diff)
	}
}
