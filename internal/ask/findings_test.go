//go:build integration

package ask_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/work"
)

// repairs has a worker choose the repair of the most frequent finding each time, and
// another do each change: its check fails with a log, or cannot be made. A change that
// Denden chose lands, or waits for a person.
func (p *planner) repairs(logs map[string]string, lands bool) {
	aside := p.hub.Aside()
	p.hub.Commit("docs/a.md", "steady\n")
	fix := p.hub.Base
	p.work(
		work.Implement(planning.ChooseNext, "fake", "1", func(_ context.Context, _ *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.asked = append(p.asked, in)
			if len(in.Record.Findings) == 0 {
				return work.Return(&planningv1.Choice{Pick: &planningv1.Pick{Reason: "All is well."}})
			}
			return work.Return(&planningv1.Choice{
				Pick:   &planningv1.Pick{Reason: "It wastes work.", Piece: &planningv1.Piece{Aim: "It is steady.", Finding: in.Record.Findings[0].Id}},
				Change: &proposalv1.Step{Title: fmt.Sprintf("Repair %d", len(p.asked)), Text: "Do it."},
			})
		}),
		work.Implement(publish.CheckChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.CheckChangeRequest) (work.Result[*changev1.Checked], error) {
			log := logs[in.Head.Base]
			if log == "" {
				return work.Result[*changev1.Checked]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "\"" + in.Head.Base + "\" is not there"}
			}
			return work.Return(&changev1.Checked{Head: in.Head, Result: changev1.Checked_RESULT_FAILED, Log: log})
		}),
		work.Implement(develop.DevelopChange, "fake", "1", func(ctx context.Context, t *work.Task, in *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
			if strings.HasPrefix(in.Request.Text, "Repair") {
				if !lands {
					return work.Return(opened(aside, false))
				}
				return work.Return(opened(fix, true))
			}
			head := &changev1.Head{Repository: &changev1.Repository{Name: githubtest.Name, Commit: aside}, Base: in.Request.Text}
			plan := work.NewPlan(ctx, t)
			checked, err := work.Outcome(plan, work.Step(plan, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: head}))
			if err != nil {
				return work.Result[*changev1.Developed]{}, err
			}
			return work.Return(&changev1.Developed{Checked: checked, Rounds: 1, End: &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_NOTHING_CHANGED}})
		}))
}

// ended waits until every request has ended, but for proposals.
func (p *planner) ended() {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, "the requests to end", func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Progress: taskv1.Progress_PROGRESS_UNFINISHED}))
		if err != nil {
			return err
		}
		for _, one := range listed.Msg.Tasks {
			if one.Contract != propose.Propose.Name {
				return fmt.Errorf("%s goes on", one.Id)
			}
		}
		return nil
	})
}

// fails has three requests of the last main fail with a log.
func (p *planner) fails(round int, log string) {
	p.t.Helper()
	for i := range 3 {
		p.submitAt(p.hub.Base, "github", fmt.Sprintf("ask-%d%d", round, i), log)
	}
	p.ended()
}

func TestTheOwnerIsAskedOnceAboutWhatTwoRepairsDidNotEnd(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	p.repairs(map[string]string{"a": failing("TestRing")}, true)
	proposal := func(key string) {
		_, err := work.Submit(t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, key, propose.Propose, &proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: p.hub.Base}})
		if err != nil {
			t.Fatal(err)
		}
	}
	p.fails(1, "a")
	stop := p.plans(p.hub.Base)
	for n := range 2 {
		p.changes(n + 1)
		p.ended()
		if n == 1 {
			// Before the failures, since Denden may ask as soon as they have ended.
			proposal("wait")
		}
		p.fails(n+2, "a")
		p.later(time.Hour)
	}
	cancel := func(id string) {
		if _, err := p.real.Tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: id, Reason: "enough"})); err != nil {
			t.Fatal(err)
		}
	}
	// asked checks that nothing is offered to so many choices, and returns what was asked for.
	asked := func(choices, count int) []*taskv1.Task {
		p.chosen(choices)
		if found := p.choices()[choices-1].Record.Findings; len(found) != 0 {
			t.Errorf("choice %d is offered %v", choices, found)
		}
		listed, err := p.real.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, IdPrefix: "unrepaired-"}))
		if err != nil {
			t.Fatal(err)
		}
		if len(listed.Msg.Tasks) != count {
			t.Fatalf("after choice %d it asked for %v, want %d", choices, listed.Msg.Tasks, count)
		}
		return listed.Msg.Tasks
	}
	// Somebody else's proposal waits.
	asked(3, 0)
	cancel("wait")
	// It weighs the plan again on the same day only when main has moved.
	stop()
	p.hub.Commit("docs/a.md", "steadier\n")
	p.plans(p.hub.Base)
	// It asked about something else on this day.
	proposal("unrepaired-f-other")
	cancel("unrepaired-f-other")
	p.later(time.Hour)
	asked(4, 1)

	// It cannot find out at first what it asked for already.
	p.tasks.lost.Store("List unrepaired-", true)
	p.tasks.lost.Store("Submit unrepaired-"+p.choices()[0].Record.Findings[0].Id, true)
	p.later(25 * time.Hour)
	first := asked(5, 2)[0]
	in := &proposalv1.ProposeRequest{}
	if err := first.Input.UnmarshalTo(in); err != nil || first.Origin.GetKind() != "denden" || first.CapMicrodollars != 5e6 {
		t.Errorf("asked for %v, %v", first, err)
	}
	for _, part := range []string{"What goes wrong: GitHub's check failed on Test", "ing, in ask-", "too late", "-change is on main, and it went wrong again after it\nIt was asked for with these words:\nRepair "} {
		if !strings.Contains(in.Wish, part) {
			t.Errorf("asked with %q, want %q in it", in.Wish, part)
		}
	}

	cancel(first.Id)
	p.later(25 * time.Hour)
	asked(6, 2)
}

func TestAFindingIsLeftAloneWhileItsRepairWaits(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	p.repairs(map[string]string{"a": failing("TestRing")}, false)
	p.fails(1, "a")
	p.plans(p.hub.Base)
	p.changes(1)
	p.ended()
	p.later(time.Hour)
	p.chosen(2)
	record := p.choices()[1].Record
	if len(record.Findings) != 0 || record.Recent[0].State != planningv1.Work_STATE_OPEN {
		t.Errorf("knows of %v", record)
	}

	// Its pull request is closed, and so it failed.
	p.hub.ChangePull(1, func(pull *github.Pull) { pull.State = "closed" })
	p.later(25 * time.Hour)
	p.changes(2)
	p.ended()
	p.later(time.Hour)
	p.chosen(4)
	listed, err := p.real.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "unrepaired-"}))
	if err != nil {
		t.Fatal(err)
	}
	in := &proposalv1.ProposeRequest{}
	if len(listed.Msg.Tasks) != 1 || listed.Msg.Tasks[0].Input.UnmarshalTo(in) != nil || !strings.Contains(in.Wish, "-change failed: https://github.test/pull/1 was closed") {
		t.Errorf("asked for %v", listed.Msg.Tasks)
	}
}

func failing(tests ...string) string {
	log := "Set up\n"
	for _, name := range tests {
		log += "--- FAIL: " + name + " (0.10s)\n    --- FAIL: " + name + "/part (0.10s)\n    a_test.go:7: too late\n"
	}
	return log
}

func TestWhatGoesWrongAgainAndAgainIsFoundAndRepaired(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	old := p.hub.Base
	broken := failing("TestA", "TestB", "TestC", "TestD", "TestE", "TestF")
	p.repairs(map[string]string{
		"a1": failing("TestRing"), "a2": failing("TestRing", "TestOnce"), "a3": failing("TestRing"), "a4": failing("TestRing"),
		"b1": broken, "b2": broken, "b3": broken, "p1": failing("TestQuiet"), "p2": failing("TestQuiet"), "p3": failing("TestQuiet"),
	}, true)
	for n, commit := range []string{"a1", "a2", "a3", "a4", "b1", "b2", "b3", "c1", "c2", "c3"} {
		p.submitAt(old, "github", fmt.Sprintf("ask-%d", n+1), commit)
	}
	p.submit("github", "ask-15", "c4")
	if _, err := p.real.Tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: "ask-15", Reason: "enough"})); err != nil {
		t.Fatal(err)
	}
	for n, commit := range []string{"p1", "p2", "p3"} {
		p.submit("den", fmt.Sprintf("ask-%d", n+21), commit)
	}
	p.ended()
	// The tasks of a request cannot be read at first.
	p.tasks.lost.Store("List ask-3", true)
	// Nor can GitHub say at first whether a request began with the repair.
	p.through = &http.Client{Transport: &flaky{RoundTripper: http.DefaultTransport, parts: []string{"/compare/" + p.hub.Base}}}
	p.plans(p.hub.Base)

	first := p.changes(1)[0]
	found := p.choices()[0].Record.Findings
	if len(found) != 2 {
		t.Fatalf("found %v", found)
	}
	ring, gone := found[0], found[1]
	slices.Sort(ring.Requests)
	if ring.What != "GitHub's check failed on TestRing" || !slices.Equal(ring.Requests, []string{"ask-1", "ask-2", "ask-3", "ask-4"}) ||
		!strings.HasPrefix(ring.Latest, "--- FAIL: TestRing (0.10s)\n") || !strings.Contains(ring.Latest, "too late") {
		t.Errorf("found first %v", ring)
	}
	if gone.What != "change.v1.ChangeService.CheckChange failed: … is not there" || len(gone.Requests) != 3 || !strings.Contains(gone.Latest, "is not there") {
		t.Errorf("found then %v", gone)
	}
	asked := &changev1.DevelopChangeRequest{}
	if err := first.Input.UnmarshalTo(asked); err != nil || !strings.HasPrefix(asked.Request.Text, "Repair 1\n\nDo it.\n\nDenden chose this from its own record: GitHub's check failed on TestRing, in ask-") {
		t.Errorf("asked for %v, %v", asked, err)
	}

	// What went wrong without its repair is not found again.
	p.later(time.Hour)
	p.chosen(2)
	record := p.choices()[1].Record
	if record.Recent[0].Finding != ring.Id || len(record.Findings) != 1 || record.Findings[0].Id != gone.Id {
		t.Errorf("knows of %v", record)
	}

	// What goes wrong with it is.
	p.changes(2)
	for n, commit := range []string{"a1", "a2", "a3"} {
		p.submitAt(p.hub.Base, "github", fmt.Sprintf("ask-%d", n+31), commit)
	}
	p.ended()
	p.later(time.Hour)
	p.chosen(3)
	if found := p.choices()[2].Record.Findings; len(found) != 1 || found[0].Id != ring.Id || len(found[0].Requests) != 3 {
		t.Errorf("found last %v", found)
	}
}
