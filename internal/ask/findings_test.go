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
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/work"
)

// repairs has a worker choose the repair of the most frequent finding each time, and
// another do each change: its check fails with a log, or cannot be made. A change that
// Denden chose lands.
func (p *planner) repairs(logs map[string]string) {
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

// ended waits until every request has ended.
func (p *planner) ended() {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, "the requests to end", func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Progress: taskv1.Progress_PROGRESS_UNFINISHED}))
		if err == nil && len(listed.Msg.Tasks) > 0 {
			err = fmt.Errorf("%d tasks go on", len(listed.Msg.Tasks))
		}
		return err
	})
}

func TestTheOwnerIsAskedOnceAboutWhatTwoRepairsDidNotEnd(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	p.repairs(map[string]string{"a": failing("TestRing")})
	round := func(n int) {
		for i := range 3 {
			p.submitAt(p.hub.Base, "github", fmt.Sprintf("ask-%d%d", n, i), "a")
		}
		p.ended()
	}
	round(1)
	p.plans(p.hub.Base)
	for n := range 2 {
		p.changes(n + 1)
		p.ended()
		round(n + 2)
		if n == 1 {
			// Somebody else's proposal waits, so this one does too.
			_, err := work.Submit(t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, "wait", propose.Propose, &proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: p.hub.Base}})
			if err != nil {
				t.Fatal(err)
			}
		}
		p.later(time.Hour)
	}
	p.chosen(3)
	if found := p.choices()[2].Record.Findings; len(found) != 0 {
		t.Errorf("still offers %v", found)
	}
	proposals := func() (all []*taskv1.Task) {
		listed, err := p.real.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "unrepaired-"}))
		if err != nil {
			t.Fatal(err)
		}
		return listed.Msg.Tasks
	}
	if got := proposals(); len(got) != 0 {
		t.Errorf("asked for %v while another waits", got)
	}
	if _, err := p.real.Tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: "wait", Reason: "enough"})); err != nil {
		t.Fatal(err)
	}

	key := "unrepaired-" + p.choices()[1].Record.Findings[0].Id
	p.tasks.lost.Store("Get "+key, true)
	p.tasks.lost.Store("Submit "+key, true)
	// Each of the two next choices is one of a later day, and only the first asks.
	for n := range 2 {
		p.later(25 * time.Hour)
		p.chosen(4 + n)
		got := proposals()
		asked := &proposalv1.ProposeRequest{}
		if len(got) != 1 || got[0].Input.UnmarshalTo(asked) != nil || got[0].Origin.GetKind() != "denden" || got[0].CapMicrodollars != 5e6 ||
			!strings.Contains(asked.String(), "GitHub's check failed on TestRing, in ask-") {
			t.Fatalf("asked for %v", got)
		}
		if found := p.choices()[3+n].Record.Findings; len(found) != 0 {
			t.Errorf("still offers %v", found)
		}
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
	})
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
