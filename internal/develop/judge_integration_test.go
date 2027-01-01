//go:build integration

package develop_test

import (
	"context"
	"strings"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// frank finds no defect and is sure of every change.
type frank struct{ provider string }

func (f frank) Name() string         { return f.provider + "/frank" }
func (frank) MaxMicrodollars() int64 { return 5 }
func (frank) Ask(_ context.Context, _, schema string) (model.Answer, error) {
	said := `{"findings":[]}`
	if strings.Contains(schema, `"unsure"`) {
		said = `{"reason":"It does what was asked.","loosens":"no","costs":"no","lasts":"no"}`
	}
	return model.Answer{Output: []byte(said), Usage: &taskv1.Usage{Microdollars: 5}}, nil
}

// leaving is a model whose worker is told to stop during its first answer.
type leaving struct {
	model.Model
	leave func()
}

func (l leaving) Ask(ctx context.Context, question, schema string) (model.Answer, error) {
	l.leave()
	return l.Model.Ask(ctx, question, schema)
}

// Whoever began a change is not who wrote it, if its plan was used up or if it only asked
// for more files. The writer, the scheduler, the publisher and the judge are the real ones.
func TestTheProviderThatOnlyBeganAChangeMayJudgeIt(t *testing.T) {
	const file = "internal/pages/phone.html"
	whole := `{"title":"Enroll","explanation":"Offer it.","edits":[{"path":"` + file + `","contents":"Enroll\n"}]}`
	claudeWrites := phoneEditor{&editor{script: "echo Enroll >" + file, title: "Enroll", explanation: "Offer it."}}
	refused := phoneEditor{&editor{err: &work.Postponement{WaitingFor: "the limit to reset", Delay: 30 * time.Minute, QuotaLimited: true}}}
	usedUp := develop.Writer{Editor: refused, Quota: "claude-plan"}
	for name, test := range map[string]struct {
		text    string
		looks   develop.Writer // Tries after Claude's plan was used up.
		again   bool           // It leaves the task to a second one, which Claude does.
		written string
		judge   string
	}{
		"its plan was used up": {
			"Make enrollment clear in " + file + ".",
			develop.Writer{Answerer: phoneAnswer{&answerer{answer: whole}}, Quota: codex.PlanName}, false, "write", "claude-code/frank",
		},
		"it asked for more files": {
			"Make enrollment clear.",
			develop.Writer{Answerer: phoneAnswer{&answerer{answer: `{"title":"Look","explanation":"More.","edits":null,"need":["` + file + `"]}`}}, Quota: codex.PlanName},
			true, "write/again", "codex/frank",
		},
	} {
		t.Run(name, func(t *testing.T) {
			hub := githubtest.New(t, map[string]string{
				".denden/project.json": `{"landing":{"by":"denden","judged":true},"approval":[{"effect":"it shows","step":"model","files":["internal/pages/"]}]}`,
				file:                   "Notifications\n",
			})
			hub.LetIn()
			o := worktest.Real(t, time.Minute, map[string]string{config.RouteWrites: "1"})
			o.Worker("planner", develop.Implementations(develop.Lessons{})...).Start()
			o.Worker("publisher", publish.Publisher{
				Hub: hub.Client(), Tasks: o.Tasks, Wait: 100 * time.Millisecond, LocalRepositories: hub.Repositories, Now: time.Now,
				Stopped: func(context.Context) (bool, error) { return false, nil },
				Held:    func(context.Context, string) (bool, error) { return false, nil },
			}.Implementations()...).Start()
			writer := func(name string, w develop.Writer) *worktest.Worker {
				w.LocalRepositories = hub.Repositories
				offers := w.Implementations()
				for i := range offers {
					offers[i] = offers[i].Registered()
				}
				worker := o.Worker(name, offers...)
				worker.Grace = worktest.Limit
				return worker.Start()
			}
			first := writer("first", usedUp)
			h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 12_000_000}, "phone", develop.DevelopChange, &changev1.DevelopChangeRequest{
				Request:   &changev1.ChangeRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: hub.Base}, Text: test.text},
				MaxRounds: 1,
			})
			if err != nil {
				t.Fatal(err)
			}
			o.Until("phone/write", "a refusal", func(t *taskv1.Task) bool { return len(t.Attempts) == 1 && t.State == tt.Ready })
			first.Stop()
			first.Wait()
			var second *worktest.Worker
			started := make(chan struct{})
			if test.again { // It stops while it answers, so that it cannot take what it hands off.
				test.looks.Answerer = leaving{test.looks.Answerer, func() { <-started; second.Stop() }}
			}
			second = writer("second", test.looks)
			close(started)
			if test.again {
				second.Wait()
				o.Until("phone/write", "a hand-off", func(t *taskv1.Task) bool { return t.State == taskv1.State_STATE_HANDED_OFF })
				writer("third", develop.Writer{Editor: claudeWrites, Quota: "claude-plan"})
			}
			o.Until("phone/publish", tt.Succeeded.String(), func(t *taskv1.Task) bool { return t.State == tt.Succeeded })
			hub.Finish(hub.Runs()[0], "success")

			claude, codexes := frank{"claude-code"}, frank{"codex"}
			o.Worker("codex", append(review.Implementations(codexes, codex.PlanName, review.Repositories{Local: hub.Repositories}), judge.By(codexes, codex.PlanName))...).Start()
			o.Worker("claude", review.Second(claude, "claude-plan"), review.Simplifications(claude, "claude-plan").Registered(), judge.By(claude, "claude-plan")).Start()
			end, err := worktest.Await(o, h)
			if err != nil || end.GetLanding().GetCommit() == "" {
				t.Fatalf("got %v, %v, want a change that landed by the judgment", end, err)
			}
			judged := o.Task("phone/next/judge")
			if len(judged.Unlike) != 1 || judged.Unlike[0] != "phone/"+test.written || len(judged.Attempts) != 1 || judged.Attempts[0].Implementation != test.judge {
				t.Errorf("%v was kept from %q, want %s by %s", judged.Attempts, judged.Unlike, test.written, test.judge)
			}
			_, bodies := hub.Pulls()
			by, _, _ := strings.Cut(test.judge, "/")
			if body := bodies[int(end.GetPullRequest().GetNumber())]; !strings.Contains(body, by+", in task phone/next/judge, says **yes**: It does what was asked.") {
				t.Errorf("the pull request says %q", body)
			}
		})
	}
}
