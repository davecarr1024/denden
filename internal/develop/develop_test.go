package develop_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	passed = changev1.Checked_RESULT_PASSED
	failed = changev1.Checked_RESULT_FAILED

	roundLimit     = changev1.Developed_STOPPED_ROUND_LIMIT
	nothingChanged = changev1.Developed_STOPPED_NOTHING_CHANGED
)

var (
	publishChange = contract.Must[*changev1.PublishChangeRequest, *changev1.Head]("denden.change.v1.ChangeService.PublishChange")
	checkChange   = contract.Must[*changev1.CheckChangeRequest, *changev1.Checked]("denden.change.v1.ChangeService.CheckChange")
	openChange    = contract.Must[*changev1.OpenChangeRequest, *changev1.PullRequest]("denden.change.v1.ChangeService.OpenChange")
)

func request() *changev1.ChangeRequest {
	return &changev1.ChangeRequest{
		Repository: &changev1.Repository{Name: "o/r", Commit: "base"}, Text: "do it", MayChange: []string{"a_test.go"},
	}
}

// team stands in for the model and for GitHub. A head passes the check if its
// patch is the one that is good.
type team struct {
	good string
	// fix makes the next diff. By default it counts up: d1, d2, and so on.
	fix func(diff string) string
	// check runs before a verdict is given.
	check func(ctx context.Context) error
	// calls count the attempts that did each step.
	writes, fixes, opens atomic.Int32
}

// patch is a change that adds a file which holds the given text.
func patch(text string) *changev1.Patch {
	diff := "diff --git a/docs/a.md b/docs/a.md\nnew file mode 100644\n--- /dev/null\n+++ b/docs/a.md\n@@ -0,0 +1 @@\n+" + text + "\n"
	return &changev1.Patch{Request: request(), Diff: diff, Title: "Do it", Explanation: "Because."}
}

// text returns what the file of a patch holds.
func text(p *changev1.Patch) string {
	return strings.TrimSpace(p.Diff[strings.LastIndexByte(p.Diff, '+')+1:])
}

func (s *team) implementations() []work.Implementation {
	return append(develop.Implementations(),
		work.Implement(develop.WriteChange, "fake", "1", func(context.Context, *work.Task, *changev1.WriteChangeRequest) (work.Result[*changev1.Patch], error) {
			s.writes.Add(1)
			return work.Return(patch("d1"))
		}),
		work.Implement(develop.FixChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.FixChangeRequest) (work.Result[*changev1.Patch], error) {
			s.fixes.Add(1)
			if in.Checked.Log != "broken "+text(in.Patch) {
				return work.Result[*changev1.Patch]{}, fmt.Errorf("the verdict %q is not about the patch %q", in.Checked.Log, text(in.Patch))
			}
			if s.fix != nil {
				return work.Return(patch(s.fix(text(in.Patch))))
			}
			return work.Return(patch(fmt.Sprintf("d%c", text(in.Patch)[1]+1)))
		}),
		work.Implement(publishChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.PublishChangeRequest) (work.Result[*changev1.Head], error) {
			base := in.Patch.Request.Repository
			return work.Return(&changev1.Head{
				Repository: &changev1.Repository{Name: base.Name, Commit: text(in.Patch)}, Base: base.Commit,
			})
		}),
		work.Implement(checkChange, "fake", "1", func(ctx context.Context, _ *work.Task, in *changev1.CheckChangeRequest) (work.Result[*changev1.Checked], error) {
			if s.check != nil {
				if err := s.check(ctx); err != nil {
					return work.Result[*changev1.Checked]{}, err
				}
			}
			if in.Head.Repository.Commit == s.good {
				return work.Return(&changev1.Checked{Head: in.Head, Result: passed})
			}
			return work.Return(&changev1.Checked{Head: in.Head, Result: failed, Log: "broken " + in.Head.Repository.Commit})
		}),
		work.Implement(openChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.OpenChangeRequest) (work.Result[*changev1.PullRequest], error) {
			s.opens.Add(1)
			if text(in.Patch) != in.Checked.Head.Repository.Commit {
				return work.Result[*changev1.PullRequest]{}, errors.New("the verdict is about another patch")
			}
			return work.Return(&changev1.PullRequest{Number: 7, Head: in.Checked.Head})
		}))
}

func simulate(t *testing.T, test func(*testing.T, *worktest.Office)) {
	t.Helper()
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { test(t, worktest.Simulated(t, 3*time.Second)) })
}

func ask(t *testing.T, o *worktest.Office, in *changev1.DevelopChangeRequest) work.Handle[*changev1.Developed] {
	t.Helper()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", develop.DevelopChange, in)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestAChangeGoesThroughRoundsUntilItPassesOrStops(t *testing.T) {
	for name, test := range map[string]struct {
		team      *team
		maxRounds int32
		rounds    int32
		head      string
		stopped   changev1.Developed_Stopped
	}{
		"it passes at once":             {team: &team{good: "d1"}, rounds: 1, head: "d1"},
		"a failure is fixed":            {team: &team{good: "d2"}, rounds: 2, head: "d2"},
		"the last round may pass":       {team: &team{good: "d3"}, rounds: 3, head: "d3"},
		"three rounds are the default":  {team: &team{good: "d4"}, rounds: 3, head: "d3", stopped: roundLimit},
		"one round is no fix":           {team: &team{good: "d2"}, maxRounds: 1, rounds: 1, head: "d1", stopped: roundLimit},
		"the most rounds fit in a tree": {team: &team{good: "d7"}, maxRounds: 7, rounds: 7, head: "d7"},
		"a fix that changes nothing": {
			team: &team{fix: func(diff string) string { return diff }}, rounds: 2, head: "d1", stopped: nothingChanged,
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				o.Worker("w", test.team.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: test.maxRounds}))
				if err != nil {
					t.Fatal(err)
				}
				if got.Rounds != test.rounds || got.Checked.Head.Repository.Commit != test.head || got.GetStopped() != test.stopped {
					t.Errorf("it ended with %v, want head %s after %d rounds and %s", got, test.head, test.rounds, test.stopped)
				}
				opened := int32(0)
				if test.stopped == changev1.Developed_STOPPED_UNSPECIFIED {
					opened = 1
				}
				if test.team.opens.Load() != opened || got.GetPullRequest().GetNumber() != 7*opened {
					t.Errorf("%d pull requests were opened, and it returned %v", test.team.opens.Load(), got.GetPullRequest())
				}
				if test.team.writes.Load() != 1 || test.team.fixes.Load() != test.rounds-1 {
					t.Errorf("there were %d writes and %d fixes in %d rounds", test.team.writes.Load(), test.team.fixes.Load(), test.rounds)
				}
			})
		})
	}
}

func TestAWorkerThatStopsDuringACheckLosesNoPaidWork(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		checking := make(chan struct{}, 1)
		first := &team{check: func(ctx context.Context) error {
			checking <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}}
		w := o.Worker("first", first.implementations()...).Start()
		asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
		<-checking
		w.Stop()
		w.Wait()

		second := &team{good: "d2"}
		o.Worker("second", second.implementations()...).Start()
		got, err := worktest.Await(o, asked)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rounds != 2 || got.GetPullRequest() == nil {
			t.Errorf("it ended with %v, want a pull request after 2 rounds", got)
		}
		if first.writes.Load() != 1 || second.writes.Load() != 0 || second.fixes.Load() != 1 {
			t.Errorf("there were %d and %d writes, and %d fixes, want 1, 0, and 1",
				first.writes.Load(), second.writes.Load(), second.fixes.Load())
		}
	})
}

func TestAPullRequestThatCannotBeOpenedFailsTheChange(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		implementations := (&team{good: "d1"}).implementations()
		broken := work.Implement(openChange, "fake", "1", func(context.Context, *work.Task, *changev1.OpenChangeRequest) (work.Result[*changev1.PullRequest], error) {
			return work.Result[*changev1.PullRequest]{}, &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: "refused"}
		})
		o.Worker("w", append(implementations[:len(implementations)-1], broken)...).Start()
		if got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()})); err == nil {
			t.Errorf("it ended with %v, want a failure", got)
		}
	})
}

func TestARequestThatCannotBeWorkedOnIsRefused(t *testing.T) {
	without := func(change func(*changev1.ChangeRequest)) *changev1.DevelopChangeRequest {
		r := request()
		change(r)
		return &changev1.DevelopChangeRequest{Request: r}
	}
	for name, test := range map[string]struct {
		in   *changev1.DevelopChangeRequest
		want string
	}{
		"nothing":         {&changev1.DevelopChangeRequest{}, "needs a repository"},
		"no repository":   {without(func(r *changev1.ChangeRequest) { r.Repository.Name = "" }), "needs a repository"},
		"no commit":       {without(func(r *changev1.ChangeRequest) { r.Repository.Commit = "" }), "needs a repository"},
		"no text":         {without(func(r *changev1.ChangeRequest) { r.Text = "" }), "needs a repository"},
		"too many rounds": {&changev1.DevelopChangeRequest{Request: request(), MaxRounds: 8}, "at most 7 rounds"},
		"negative rounds": {&changev1.DevelopChangeRequest{Request: request(), MaxRounds: -1}, "at most 7 rounds"},
		"no round left":   {&changev1.DevelopChangeRequest{Request: request(), FinishedRounds: 3}, "no round is left"},
		"a negative past": {&changev1.DevelopChangeRequest{Request: request(), FinishedRounds: -1}, "no round is left"},
		"a past without a patch": {
			&changev1.DevelopChangeRequest{Request: request(), FinishedRounds: 1, LastChecked: &changev1.Checked{}}, "only a finished round",
		},
		"a patch without a past": {
			&changev1.DevelopChangeRequest{Request: request(), LastPatch: patch("d1"), LastChecked: &changev1.Checked{}}, "only a finished round",
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := &team{}
				o.Worker("w", s.implementations()...).Start()
				_, err := worktest.Await(o, ask(t, o, test.in))
				var failure *work.Failure
				if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_INVALID_INPUT || !strings.Contains(failure.Explanation, test.want) {
					t.Errorf("the error is %v, want invalid input that says %q", err, test.want)
				}
				if s.writes.Load()+s.fixes.Load() != 0 {
					t.Error("a model was asked")
				}
			})
		})
	}
}

func TestAPatchMustAnswerItsRequest(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*changev1.Patch)
		want   string
	}{
		"good":                   {func(*changev1.Patch) {}, ""},
		"a wider permission":     {func(p *changev1.Patch) { p.Request.MayChange = append(p.Request.MayChange, "b_test.go") }, "another request"},
		"no request":             {func(p *changev1.Patch) { p.Request = nil }, "another request"},
		"bytes that are no text": {func(p *changev1.Patch) { p.Diff += "\xff" }, "not text in UTF-8"},
		"no change":              {func(p *changev1.Patch) { p.Diff = "" }, "changes nothing"},
		"too large":              {func(p *changev1.Patch) { p.Diff = strings.Repeat("x", 256<<10+1) }, "takes more than"},
		"as large as allowed":    {func(p *changev1.Patch) { p.Diff += strings.Repeat("x", 256<<10-len(p.Diff)) }, ""},
		"no title":               {func(p *changev1.Patch) { p.Title = "" }, "a title and an explanation"},
		"a title of two lines":   {func(p *changev1.Patch) { p.Title = "a\nb" }, "longer than a line"},
		"a file it may not change": {
			func(p *changev1.Patch) { p.Diff = strings.ReplaceAll(p.Diff, "docs/a.md", "Makefile") }, "is not under cmd/",
		},
		"no explanation": {func(p *changev1.Patch) { p.Explanation = "" }, "a title and an explanation"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := patch("d1")
			test.change(p)
			expect(t, check(t, develop.WriteChange, &changev1.WriteChangeRequest{Request: request()}, p), test.want)
			expect(t, check(t, develop.FixChange, &changev1.FixChangeRequest{Patch: patch("d0")}, p), test.want)
		})
	}
}

func TestAnEndMustFitItsRequest(t *testing.T) {
	pull := &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 7, Head: &changev1.Head{
		Repository: &changev1.Repository{Name: "o/r", Commit: "d2"}, Base: "base",
	}}}
	stop := &changev1.Developed_Stopped_{Stopped: roundLimit}
	for name, test := range map[string]struct {
		change func(*changev1.Developed)
		want   string
	}{
		"passed":                     {func(*changev1.Developed) {}, ""},
		"stopped":                    {func(d *changev1.Developed) { d.Checked.Result, d.End = failed, stop }, ""},
		"another repository":         {func(d *changev1.Developed) { d.Checked.Head.Repository.Name = "o/other" }, "not for this repository"},
		"another base":               {func(d *changev1.Developed) { d.Checked.Head.Base = "other" }, "not for this repository"},
		"no more rounds than before": {func(d *changev1.Developed) { d.Rounds = 1 }, "cannot have taken 1 rounds"},
		"more rounds than allowed":   {func(d *changev1.Developed) { d.Rounds = 4 }, "cannot have taken 4 rounds"},
		"opened for another head":    {func(d *changev1.Developed) { d.Checked.Head.Repository.Commit = "d3" }, "for another head"},
		"passed and stopped":         {func(d *changev1.Developed) { d.End = stop }, "if, and only if"},
		"failed and opened":          {func(d *changev1.Developed) { d.Checked.Result, d.End = failed, pull }, "if, and only if"},
		"no reason":                  {func(d *changev1.Developed) { d.Checked.Result, d.End = failed, nil }, "why it stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := &changev1.DevelopChangeRequest{Request: request(), FinishedRounds: 1}
			out := &changev1.Developed{
				Checked: &changev1.Checked{
					Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: "d2"}, Base: "base"}, Result: passed,
				},
				Rounds: 2, End: pull,
			}
			test.change(out)
			expect(t, check(t, develop.DevelopChange, in, out), test.want)
			expect(t, check(t, develop.NextStep, &changev1.NextStepRequest{Develop: in}, out), test.want)
		})
	}
}

func expect(t *testing.T, err error, want string) {
	t.Helper()
	if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
		t.Errorf("the error is %v, want %q", err, want)
	}
}

// check applies a contract's rules, as the server and the workers do.
func check[In, Out proto.Message](t *testing.T, c contract.Contract[In, Out], in In, out Out) error {
	t.Helper()
	input, err := anypb.New(in)
	if err != nil {
		t.Fatal(err)
	}
	output, err := anypb.New(out)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.CheckOutput(input, output)
	return err
}
