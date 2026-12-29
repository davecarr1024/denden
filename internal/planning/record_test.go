//go:build integration

package planning_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// history is a server and a GitHub on which things have happened.
type history struct {
	t      *testing.T
	server *servertest.Server
	hub    *githubtest.GitHub
}

func begin(t *testing.T) history {
	return history{t: t, server: servertest.Start(t, dbtest.URL(dbtest.New(t))), hub: githubtest.New(t, map[string]string{"docs/a.md": "a\n"})}
}

func (h history) repository() *changev1.Repository {
	return &changev1.Repository{Name: githubtest.Name, Commit: h.hub.Base}
}

func ask[In, Out proto.Message](h history, key string, c contract.Contract[In, Out], in In) {
	h.t.Helper()
	if _, err := work.Submit(h.t.Context(), work.Client{Tasks: h.server.Tasks, CapMicrodollars: 1e6}, key, c, in); err != nil {
		h.t.Fatal(err)
	}
}

func (h history) change(key, text string) {
	h.t.Helper()
	ask(h, key, develop.DevelopChange, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Repository: h.repository(), Text: text}})
}

// settled waits until no request but these goes on.
func (h history) settled(but ...string) {
	h.t.Helper()
	eventually.Within(h.t, 30*time.Second, "the requests to end", func() error {
		listed, err := h.server.Tasks.List(h.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED}))
		if err == nil && len(listed.Msg.Tasks) != len(but) {
			err = errors.New("some go on")
		}
		return err
	})
}

func (h history) gather(most int32, since *timestamppb.Timestamp) *planningv1.Record {
	h.t.Helper()
	run(h.t, h.server, planning.Recorder{Hub: h.hub.Client(), Tasks: h.server.Tasks}.Implementation())
	got, err := await(h.t, h.server, planning.GatherRecord, &planningv1.GatherRecordRequest{Repository: h.repository(), Most: most, Since: since})
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

// passed is a change that ended with this pull request.
func passed(number int32, commit string, landed bool) *changev1.Developed {
	head := &changev1.Head{Repository: &changev1.Repository{Name: githubtest.Name, Commit: commit}, Base: "b"}
	landing := &changev1.Landing{Reasons: []string{"not ordinary", "too large"}}
	if landed {
		landing = &changev1.Landing{Commit: commit}
	}
	return &changev1.Developed{
		Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}, Rounds: 2,
		Reviewed: &changev1.Reviewed{Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_BLOCKING}, {Rank: reviewv1.Rank_RANK_SHOULD_FIX}, {Rank: reviewv1.Rank_RANK_MINOR}, {Rank: reviewv1.Rank_RANK_MINOR}}},
		End:      &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: number, Head: head}}, Landing: landing,
	}
}

func TestARecordSaysWhatBecameOfEachRequest(t *testing.T) {
	t.Parallel()
	h := begin(t)
	aside := h.hub.Aside()
	for i, branch := range []string{"waits", "gone"} {
		h.hub.Block(branch)
		if _, err := h.hub.Client().CreatePull(t.Context(), branch, "main", "Ring "+branch, "b"); err != nil {
			t.Fatal(err)
		}
		h.hub.ChangePull(i+1, func(p *github.Pull) { p.Head.SHA = aside })
	}
	h.hub.ChangePull(2, func(p *github.Pull) { p.State = "closed" })
	failed := passed(0, aside, false)
	failed.Checked.Result, failed.Checked.Log = changev1.Checked_RESULT_FAILED, strings.Repeat("x", 2000)
	failed.Reviewed, failed.Landing = nil, nil
	failed.End = &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_ROUND_LIMIT}
	ends := map[string]*changev1.Developed{
		"landed": passed(3, h.hub.Base, true), "by hand": passed(4, h.hub.Base, false), "open": passed(1, aside, false),
		"closed": passed(2, aside, false), "failed": failed,
	}
	run(t, h.server,
		work.Implement(develop.DevelopChange, "fake", "1", func(ctx context.Context, task *work.Task, in *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
			if in.Request.Text == "failed" {
				p := work.NewPlan(ctx, task)
				if _, err := work.Outcome(p, work.Step(p, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: failed.Checked.Head})); err != nil {
					return work.Result[*changev1.Developed]{}, err
				}
			}
			if end := ends[in.Request.Text]; end != nil {
				return work.Return(end)
			}
			return work.Result[*changev1.Developed]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "a test stands against it"}
		}).Costing(5),
		work.Implement(publish.CheckChange, "fake", "1", func(context.Context, *work.Task, *changev1.CheckChangeRequest) (work.Result[*changev1.Checked], error) {
			return work.Return(failed.Checked)
		}),
		work.Implement(propose.Propose, "fake", "1", func(_ context.Context, _ *work.Task, in *proposalv1.ProposeRequest) (work.Result[*proposalv1.Decided], error) {
			return work.Return(&proposalv1.Decided{Approved: in.Wish == "yes", Note: "Private.", Proposal: &proposalv1.Proposal{Title: "Ringing", Steps: []*proposalv1.Step{{Title: "Ring"}}}})
		}),
		work.Implement(planning.ChooseNext, "fake", "1", func(context.Context, *work.Task, *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
			return work.Return(&planningv1.Choice{Change: &proposalv1.Step{}, Pick: &planningv1.Pick{Reason: "r",
				GivenUp: []*planningv1.GivenUp{{Id: "dropped", Reason: "It is too large."}},
				Next:    &planningv1.Pick_Piece{Piece: &planningv1.Piece{Aim: "a", DecidedBy: &planningv1.Basis{Words: "It rings."}}}}})
		}))
	for _, text := range []string{"landed", "by hand", "open", "closed", "failed", "dropped"} {
		h.change(strings.ReplaceAll(text, " ", "-"), text)
	}
	ask(h, "yes", propose.Propose, &proposalv1.ProposeRequest{Repository: h.repository(), Wish: "yes"})
	ask(h, "no", propose.Propose, &proposalv1.ProposeRequest{Repository: h.repository(), Wish: "no"})
	ask(h, "next-1", planning.ChooseNext, &planningv1.ChooseNextRequest{Repository: h.repository()})
	h.settled()
	h.change(planning.ChangeKey("next-1"), "landed")
	h.change(propose.StepKey("yes", 1), "landed")
	// Neither of these is development of this project.
	ask(h, "elsewhere", propose.Propose, &proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: "some/other"}})
	ask(h, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: failed.Checked.Head})
	h.settled()

	got := h.gather(100, nil)

	if len(got.Open) != 1 || got.Open[0].Number != 1 || got.Open[0].Title != "Ring waits" || len(got.Open[0].Files) != 0 {
		t.Errorf("open are %v", got.Open)
	}
	found := map[string]*planningv1.Work{}
	for _, w := range got.Recent {
		found[w.Id] = w
		if w.EndedAt == nil || w.SubmittedAt == nil {
			t.Errorf("%s has no times", w.Id)
		}
	}
	if len(found) != 10 || got.Recent[0].Id != "yes-step-1" {
		t.Errorf("found %v", got.Recent)
	}
	for id, want := range map[string]struct {
		state  planningv1.Work_State
		ending string
	}{
		"landed": {planningv1.Work_STATE_LANDED, ""}, "by-hand": {planningv1.Work_STATE_LANDED, "not ordinary; too large"},
		"open": {planningv1.Work_STATE_OPEN, "not ordinary; too large"}, "closed": {planningv1.Work_STATE_FAILED, "closed without landing"},
		"failed": {planningv1.Work_STATE_FAILED, "xxx [...]"}, "dropped": {planningv1.Work_STATE_GIVEN_UP, "a test stands against it\nGiven up: It is too large."},
		"yes": {planningv1.Work_STATE_APPROVED, "Ringing"}, "no": {planningv1.Work_STATE_DECLINED, "Ringing"},
	} {
		if w := found[id]; w.GetState() != want.state || !strings.Contains(w.GetEnding(), want.ending) || strings.Contains(w.GetEnding(), "Private") {
			t.Errorf("%s is %v, want %v", id, w, want)
		}
	}
	if w := found["by-hand"]; !w.LandedByPerson || w.PullRequest != 4 || w.Rounds != 2 || w.Blocking != 1 || w.ShouldFix != 1 || w.Minor != 2 || w.AskedByDenden {
		t.Errorf("got %v", w)
	}
	if w := found["failed"]; w.FailedChecks != 1 {
		t.Errorf("got %v", w)
	}
	if w := found["next-1-change"]; !w.GetAskedByDenden() || w.GetDecidedBy().GetWords() != "It rings." {
		t.Errorf("got %v", w)
	}
	if !found["yes-step-1"].GetAskedByDenden() {
		t.Error("a step of a proposal was not asked for by Denden")
	}
}

func TestARecordHasAnEndButKeepsWhatWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	h := begin(t)
	ask(h, "waits", propose.Propose, &proposalv1.ProposeRequest{Repository: h.repository(), Wish: "ringing"})
	for _, key := range []string{"a", "b", "c"} {
		h.change(key, key)
	}
	got := h.gather(2, nil)
	if len(got.Recent) != 3 || got.Recent[0].Id != "c" || got.Recent[0].State != planningv1.Work_STATE_RUNNING || got.Recent[2].State != planningv1.Work_STATE_UNDECIDED {
		t.Errorf("got %v", got.Recent)
	}
}

func TestARecordCanBeOfAPeriod(t *testing.T) {
	t.Parallel()
	h := begin(t)
	h.change("a", "a")
	if got := h.gather(9, timestamppb.New(time.Now().Add(time.Hour))); len(got.Recent) != 0 {
		t.Errorf("got %v", got.Recent)
	}
}

// broken fails the requests to GitHub whose path ends like this.
type broken struct {
	next   http.RoundTripper
	suffix string
}

func (b broken) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, b.suffix) {
		return nil, errors.New("no line to " + b.suffix)
	}
	return b.next.RoundTrip(r)
}

func TestARecordFailsWhenItCannotBeWhole(t *testing.T) {
	t.Parallel()
	h := begin(t)
	aside := h.hub.Aside()
	h.hub.Block("topic")
	if _, err := h.hub.Client().CreatePull(t.Context(), "topic", "main", "t", "b"); err != nil {
		t.Fatal(err)
	}
	run(t, h.server, work.Implement(develop.DevelopChange, "fake", "1", func(context.Context, *work.Task, *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
		return work.Return(passed(1, aside, false))
	}))
	h.change("a", "a")
	h.settled()
	lost := worktest.Refused(connect.CodeUnavailable)
	for name, test := range map[string]struct {
		suffix, repository string
		faults             []worktest.Fault
		want               string
	}{
		"another project": {"", "some/other", nil, "serves owner/project alone"},
		"no list":         {"", "", []worktest.Fault{lost}, "unavailable"},
		"no tasks of one": {"", "", []worktest.Fault{nil, lost}, "unavailable"},
		"no pulls":        {"/pulls", "", nil, "no line to /pulls"},
		"no files":        {"/files", "", nil, "no line to /files"},
		"no comparison":   {aside, "", nil, "no line to " + aside},
	} {
		t.Run(name, func(t *testing.T) {
			hub := h.hub.Client()
			if test.suffix != "" {
				hub.HTTP = &http.Client{Transport: broken{hub.HTTP.Transport, test.suffix}}
			}
			tasks := &worktest.Faulty{TaskServiceClient: h.server.Tasks}
			for range 10 { // Every attempt goes wrong.
				tasks.Next("List", test.faults...)
			}
			repository := h.repository()
			if test.repository != "" {
				repository.Name = test.repository
			}
			run(t, h.server, planning.Recorder{Hub: hub, Tasks: tasks}.Implementation())
			_, err := awaitAs(t, h.server, strings.ReplaceAll(name, " ", "-"), planning.GatherRecord, &planningv1.GatherRecordRequest{Repository: repository, Most: 9})
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
	}
}
