//go:build integration

package ask_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const planned = `{"landing": {"by": "person"}, "planning": {"by": "denden"}}`

// planner is an office whose project lets Denden plan, with a worker that makes the
// given choices one after another, and then finds nothing.
type planner struct {
	office
	mu   sync.Mutex
	made int
}

func plan(t *testing.T, choices ...*planningv1.Choice) *planner {
	t.Helper()
	p := &planner{office: open(t)}
	p.hub.Commit(".denden/project.json", planned)
	p.work(work.Implement(planning.ChooseNext, "fake", "1", func(context.Context, *work.Task, *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.made++
		if p.made <= len(choices) {
			return work.Return(choices[p.made-1])
		}
		return work.Return(&planningv1.Choice{Pick: &planningv1.Pick{Reason: "All is done.", Next: &planningv1.Pick_Nothing{Nothing: "All is done."}}})
	}))
	return p
}

// work runs a worker until the test ends.
func (o office) work(offers ...work.Implementation) {
	worker := work.NewWorker("w", o.real.Tasks, o.logs.Logger(), offers...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	o.t.Cleanup(func() { stop(); <-done })
}

// develops has every change land at once.
func (p *planner) develops() {
	p.work(work.Implement(develop.DevelopChange, "fake", "1", func(context.Context, *work.Task, *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
		return work.Return(opened(p.hub.Base, true))
	}))
}

// chosen waits until so many choices were made, and checks that no more follow.
func (p *planner) chosen(count int) {
	p.t.Helper()
	made := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.made
	}
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("choice %d", count), func() error {
		if made() < count {
			return fmt.Errorf("there are %d; the log says %s", made(), p.logs)
		}
		return nil
	})
	looked := p.tasks.Calls("List")
	eventually.Within(p.t, 30*time.Second, "the desk to look again", func() error {
		if p.tasks.Calls("List") < looked+12 {
			return errors.New("not yet")
		}
		return nil
	})
	if made() != count {
		p.t.Errorf("%d choices were made, want %d", made(), count)
	}
}

// started waits for the request that a choice started, and returns it.
func (p *planner) started(end string) (found *taskv1.Task) {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, "a request "+end, func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
		if err != nil {
			return err
		}
		for _, t := range listed.Msg.Tasks {
			if strings.HasPrefix(t.Id, "next-") && strings.HasSuffix(t.Id, end) {
				found = t
				return nil
			}
		}
		return errors.New("there is none; the log says " + p.logs.String())
	})
	return found
}

func aChange() *planningv1.Choice {
	return &planningv1.Choice{
		Pick: &planningv1.Pick{Reason: "It is first.", Next: &planningv1.Pick_Piece{Piece: &planningv1.Piece{Aim: "It rings.",
			DecidedBy: &planningv1.Basis{Path: "docs/roadmap.md", Commit: "abc", Words: "It rings when asked."}}}},
		Change: &proposalv1.Step{Title: "Ring", Text: "Do it.", MayChange: []string{"internal/a_test.go"}},
	}
}

func TestTheDeskStartsWhatWasChosenAndThenHasTheNextChosen(t *testing.T) {
	t.Parallel()
	p := plan(t, aChange())
	// The answer to starting it is lost.
	p.tasks.Next("Submit", nil, worktest.AnswerLost)
	p.start()

	task := p.started("-change")
	asked := &changev1.DevelopChangeRequest{}
	if err := task.Input.UnmarshalTo(asked); err != nil {
		t.Fatal(err)
	}
	expect(t, asked.Request.Text, "Ring\n\nDo it.", "docs/roadmap.md decides on this, at abc, with these words:\nIt rings when asked.")
	if asked.Request.Repository.Commit != p.hub.Base || len(asked.Request.MayChange) != 1 || task.CapMicrodollars != 12e6 {
		t.Errorf("asked for %v", task)
	}
	p.chosen(1) // It goes on, so nothing else is chosen.
	p.develops()
	p.chosen(2)

	// A newer main is weighed anew.
	p.hub.Commit("docs/a.md", "b\n")
	p.chosen(3)
}

func TestAWishBecomesAProposalThatHoldsUpNothing(t *testing.T) {
	t.Parallel()
	p := plan(t, &planningv1.Choice{Pick: &planningv1.Pick{Reason: "Nothing is left.", Next: &planningv1.Pick_Wish{Wish: "ringing"}}})
	p.start()
	asked := &proposalv1.ProposeRequest{}
	if err := p.started("-propose").Input.UnmarshalTo(asked); err != nil || asked.Wish != "ringing" {
		t.Errorf("asked for %v, %v", asked, err)
	}
	p.chosen(2)
}

func TestTheDeskPlansOnlyWhereItMay(t *testing.T) {
	t.Parallel()
	p := plan(t)
	p.hub.Commit(".denden/project.json", `{"landing": {"by": "person"}}`)
	p.start()
	p.chosen(0)
	p.hub.Commit(".denden/project.json", strings.Repeat(" ", 70<<10)+planned)
	p.logged("could not plan the next piece of work")
	p.chosen(0)
	p.hub.Commit(".denden/project.json", planned)
	p.chosen(1)
}
