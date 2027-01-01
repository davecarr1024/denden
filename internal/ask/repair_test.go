//go:build integration

package ask_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// silent is a model that finds nothing.
type silent string

func (s silent) Name() string         { return string(s) }
func (silent) MaxMicrodollars() int64 { return 1 }

func (silent) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{Output: []byte(`{"findings": []}`), Usage: &taskv1.Usage{}}, nil
}

// blobs are the names that git gives to the contents of docs/a.md, which the
// publisher wants a patch to hold.
var blobs = map[string]string{
	"a": "78981922613b2afb6025042ff6bd878ac1994e85",
	"b": "61780798228d17af2d34fce4cfbdf35556832472",
	"c": "f2ad6c76f0115a6ba5b00456a849810e7ec0af20",
}

// changing is a patch that makes the one line of docs/a.md say this.
func changing(request *changev1.ChangeRequest, line string) *changev1.Patch {
	return &changev1.Patch{
		Request: request, Title: "Say " + line, Explanation: "It says " + line + ".",
		Diff: "diff --git a/docs/a.md b/docs/a.md\nindex " + blobs["a"] + ".." + blobs[line] +
			" 100644\n--- a/docs/a.md\n+++ b/docs/a.md\n@@ -1 +1 @@\n-a\n+" + line + "\n",
	}
}

// works has a worker do this until the test ends.
func (o office) works(name string, implementations ...work.Implementation) {
	worker := work.NewWorker(name, o.real.Tasks, o.logs.Logger(), implementations...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	o.t.Cleanup(func() { stop(); <-done })
}

// developing has changes developed and published as in production, except that the
// writer, the fixer and the models are scripted. Without landing, a change goes on
// once its pull request is open. It returns what the fixer was last given.
func (o office) developing(landing bool) *atomic.Pointer[changev1.FixChangeRequest] {
	given := &atomic.Pointer[changev1.FixChangeRequest]{}
	published := publish.Publisher{
		Hub: o.hub.Client(), Tasks: o.real.Tasks, Wait: 20 * time.Millisecond, LocalRepositories: o.hub.Repositories, Now: time.Now,
	}.Implementations()
	if !landing {
		published = published[:len(published)-1] // LandChange comes last.
	}
	o.works("developer", append(append(develop.Implementations(develop.Lessons{}), published...),
		work.Implement(develop.WriteChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.WriteChangeRequest) (work.Result[*changev1.Patch], error) {
			return work.Return(changing(in.Request, "b"))
		}),
		work.Implement(develop.FixChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.FixChangeRequest) (work.Result[*changev1.Patch], error) {
			given.Store(in)
			return work.Return(changing(in.Patch.Request, "c"))
		}))...)
	o.works("first", review.Implementations(silent("codex/a"), "plan", review.Repositories{Local: o.hub.Repositories})...)
	o.works("second", review.Second(silent("claude-code/b"), "plan"))
	return given
}

// request asks for the first change, as someone from this origin.
func (o office) request(origin string, unreviewed bool) work.Handle[*changev1.Developed] {
	o.t.Helper()
	by := work.Client{Tasks: o.real.Tasks, CapMicrodollars: 5e6, Origin: &taskv1.Origin{Kind: origin}}
	h, err := work.Submit(o.t.Context(), by, "first", develop.DevelopChange, &changev1.DevelopChangeRequest{
		Request: &changev1.ChangeRequest{
			Repository: &changev1.Repository{Name: githubtest.Name, Commit: o.hub.Base},
			Text:       "Say b.", MayChange: []string{"docs/a_test.go"},
		},
		WithoutReview: unreviewed,
	})
	if err != nil {
		o.t.Fatal(err)
	}
	return h
}

// passes lets the check pass that was started as the numbered one.
func (o office) passes(number int) {
	o.t.Helper()
	var runs []string
	eventually.Within(o.t, 30*time.Second, "a check to start", func() error {
		if runs = o.hub.Runs(); len(runs) < number {
			return errors.New("not yet")
		}
		return nil
	})
	o.hub.Finish(runs[number-1], "success")
}

func (o office) ended(h work.Handle[*changev1.Developed]) *changev1.Developed {
	o.t.Helper()
	ctx, cancel := context.WithTimeout(o.t.Context(), time.Minute)
	defer cancel()
	end, err := work.Await(ctx, work.Client{Tasks: o.real.Tasks}, h)
	if err != nil {
		o.t.Fatal(err)
	}
	return end
}

// opened brings the first change to an open pull request.
func (o office) opened(origin string, unreviewed bool) {
	o.t.Helper()
	h := o.request(origin, unreviewed)
	o.passes(1)
	if o.ended(h).GetPullRequest() == nil {
		o.t.Fatal("there is no pull request")
	}
}

// asked returns what a task was asked to develop.
func (o office) asked(id string) (*taskv1.Task, *changev1.DevelopChangeRequest) {
	o.t.Helper()
	found, err := o.tasks.Get(o.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		o.t.Fatal(err)
	}
	asked := &changev1.DevelopChangeRequest{}
	if err := found.Msg.Task.Input.UnmarshalTo(asked); err != nil {
		o.t.Fatal(err)
	}
	return found.Msg.Task, asked
}

func TestTheOwnerHasAnOpenPullRequestRepaired(t *testing.T) {
	t.Parallel()
	o := open(t)
	given := o.developing(true)
	o.opened("github", false)
	pulls, _ := o.hub.Pulls()
	first := pulls[0]

	comment := o.hub.Comment(first.Number, "/denden repair -cap 3\nIt should say c.")
	id := fmt.Sprintf("ask-%d", comment.ID)
	o.start()
	expect(t, o.said(1), "denden answer ", "started "+id)
	// One that has not opened anything yet stands in the way of another.
	o.hub.Comment(first.Number, "/denden repair -cap 3\nAnd d.")
	expect(t, o.said(2), "denden outcome ", "still going on")

	o.passes(2)
	outcome := o.said(3)
	pulls, bodies := o.hub.Pulls()
	if len(pulls) != 2 {
		t.Fatalf("pulls %v", pulls)
	}
	expect(t, outcome, fmt.Sprintf("denden outcome %d ", comment.ID), pulls[1].URL)
	expect(t, bodies[pulls[1].Number], "This goes on from "+first.URL, "Say b.")

	fix := given.Load()
	findings := fix.GetFindings()
	if len(findings) != 1 || findings[0].Rank != reviewv1.Rank_RANK_SHOULD_FIX || findings[0].Problem != "It should say c." || findings[0].Source != develop.ByPerson {
		t.Errorf("the fixer was given %v", findings)
	}
	if fix.GetChecked().GetHead().GetRepository().GetCommit() != first.Head.SHA || !strings.Contains(fix.GetPatch().GetDiff(), "+b\n") {
		t.Errorf("the fixer did not start from the opened version: %v", fix)
	}
	task, asked := o.asked(id)
	if task.CapMicrodollars != 3e6 || asked.WithoutReview || asked.MaxRounds != 3 || asked.FinishedRounds != 1 ||
		!slices.Equal(asked.Request.MayChange, []string{"docs/a_test.go"}) || task.Origin.GetLink() != comment.URL {
		t.Errorf("got %v with %v", task, asked)
	}

	// Landing is asked for, and its rules look at the repair: it did not begin with
	// a request, so a person lands it.
	end := o.ended(work.Handle[*changev1.Developed]{ID: id})
	if end.GetReviewed().GetReview() == "" || end.GetLanding().GetCommit() != "" || o.hub.Branches()["main"] != o.hub.Base ||
		!slices.Contains(end.GetLanding().GetReasons(), "it did not begin with a request to develop a change") {
		t.Errorf("got %v", end)
	}
}

func TestWhatCannotBeRepairedIsRefusedWithTheReason(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.developing(true)
	o.opened("github", true)
	o.start()
	count := 0
	refused := func(pull int, body, want string) {
		t.Helper()
		o.hub.Comment(pull, body)
		count++
		expect(t, o.said(count), "denden outcome ", want)
	}
	const asked = "/denden repair -cap 3\nIt should say c."
	refused(1, "/denden repair -cap 3", "say in the lines below")
	refused(1, "/denden repair\nSay c.", "say with -cap")
	refused(1, "/denden repair -cap 16\nSay c.", "the cap must be from 0 to 15 dollars")
	refused(1, "/denden repair -cap 3 -may-change docs/b_test.go\nSay c.", "starts with one of these lines")
	refused(1, "/denden repair -cap 3 -no-review\nSay c.", "starts with one of these lines")

	o.hub.Block("topic")
	if _, err := o.hub.Client().CreatePull(t.Context(), "topic", "main", "t", "b"); err != nil {
		t.Fatal(err)
	}
	refused(2, asked, "not Denden's own")

	pulls, _ := o.hub.Pulls()
	head := pulls[0].Head.SHA
	o.hub.ChangePull(1, func(p *github.Pull) { p.Head.SHA = o.hub.Base })
	refused(1, asked, "no longer the version that was opened")
	o.hub.ChangePull(1, func(p *github.Pull) { p.Head.SHA, p.State = head, "closed" })
	refused(1, asked, "closed or merged")
}

func TestAPullRequestThatNoWorkOpenedIsNotRepaired(t *testing.T) {
	t.Parallel()
	o := open(t)
	// This change says that it ended with a pull request, and nothing in it opened one.
	o.decide(nil, func(string) *changev1.Developed { return opened(o.hub.Base, false) })
	o.ended(o.request("github", true))
	// A task of another kind is not taken for a change.
	change := &reviewv1.Change{Repository: githubtest.Name, Base: o.hub.Base, Head: o.hub.Base}
	if _, err := work.Submit(t.Context(), work.Client{Tasks: o.real.Tasks}, "other", review.ReviewChange,
		&reviewv1.ReviewChangeRequest{Change: change}); err != nil {
		t.Fatal(err)
	}
	o.hub.Block("topic")
	if _, err := o.hub.Client().CreatePull(t.Context(), "topic", "main", "t", "b"); err != nil {
		t.Fatal(err)
	}
	o.hub.Comment(1, "/denden repair -cap 3\nIt should say c.")
	o.start()
	expect(t, o.said(1), "denden outcome ", "not Denden's own")
	// GitHub does not show this one, so nobody knows yet, and nothing is said.
	o.hub.Comment(9, "/denden repair -cap 3\nIt should say c.")
	o.logged("GitHub answered 404")
	if said := o.hub.Said(); len(said) != 1 {
		t.Errorf("said %q", said)
	}
}

func TestAChangeWhoseWordsWerePrivateIsNotRepaired(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.developing(true)
	o.opened("box", true)
	o.hub.Comment(1, "/denden repair -cap 3\nIt should say c.")
	o.start()
	expect(t, o.said(1), "denden outcome ", "were private")
}

func TestAChangeThatStillGoesOnIsNotRepaired(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.developing(false)
	h := o.request("github", true)
	o.passes(1)
	eventually.Within(t, 30*time.Second, "the pull request to be open", func() error {
		listed, err := o.real.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Root: h.ID}))
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(listed.Msg.Tasks, func(one *taskv1.Task) bool {
			return one.Contract == publish.OpenChange.Name && one.State == taskv1.State_STATE_SUCCEEDED
		}) {
			return errors.New("not yet")
		}
		return nil
	})
	o.hub.Comment(1, "/denden repair -cap 3\nIt should say c.")
	o.start()
	expect(t, o.said(1), "denden outcome ", "still going on")
}

func TestARepairIsStartedOnceWhenCallsFail(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.developing(true)
	o.opened("github", true)
	// The tasks cannot be listed, then not those of the first change, and then the
	// repair starts and its answer is lost.
	o.tasks.lost.Store("List ", true)
	o.tasks.lost.Store("List first", true)
	o.tasks.Next("Submit", worktest.AnswerLost)
	comment := o.hub.Comment(1, "/denden repair -cap 3\nIt should say c.")
	id := fmt.Sprintf("ask-%d", comment.ID)
	o.start()
	expect(t, o.said(1), "denden answer ", "started "+id)
	if _, asked := o.asked(id); !asked.WithoutReview {
		t.Error("a change without review got one")
	}
	listed, err := o.real.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Msg.Tasks) != 2 {
		t.Errorf("there are %d requests, not the first and one repair", len(listed.Msg.Tasks))
	}
}

func TestARepairThatTheServerRefusesSaysSo(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.developing(true)
	o.opened("github", true)
	o.tasks.Next("Submit", worktest.Refused(connect.CodeInvalidArgument))
	o.hub.Comment(1, "/denden repair -cap 3\nIt should say c.")
	o.start()
	expect(t, o.said(1), "denden outcome ", "invalid_argument")
}
