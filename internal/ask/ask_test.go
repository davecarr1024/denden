//go:build integration

package ask_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/ask"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// office is a desk that looks at a fake GitHub, before a server without workers.
type office struct {
	t   *testing.T
	hub *githubtest.GitHub
	// real is the server, whose calls do not go wrong.
	real  *servertest.Server
	tasks *tasks
	logs  *servertest.Logs
}

// tasks can also fail to list, unlike a Faulty alone.
type tasks struct {
	worktest.Faulty
	unlisted atomic.Bool
	// lost holds the requests that cannot be listed or submitted the first time.
	lost sync.Map
	// ahead is how far the database's clock seems to be ahead.
	ahead atomic.Int64
}

func (f *tasks) List(ctx context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if f.unlisted.Load() || f.loses("List", q.Msg.Root+q.Msg.IdPrefix) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no list"))
	}
	listed, err := f.TaskServiceClient.List(ctx, q)
	if err == nil {
		listed.Msg.ReadAt = timestamppb.New(listed.Msg.ReadAt.AsTime().Add(time.Duration(f.ahead.Load())))
	}
	return listed, err
}

func (f *tasks) Get(ctx context.Context, q *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	found, err := f.Faulty.Get(ctx, q)
	if err == nil {
		found.Msg.ReadAt = timestamppb.New(found.Msg.ReadAt.AsTime().Add(time.Duration(f.ahead.Load())))
	}
	return found, err
}

func (f *tasks) History(ctx context.Context, q *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if f.loses("History", q.Msg.Root) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no history"))
	}
	return f.TaskServiceClient.History(ctx, q)
}

func (f *tasks) loses(method, id string) bool {
	_, lost := f.lost.LoadAndDelete(method + " " + id)
	return lost
}

func (f *tasks) Submit(ctx context.Context, q *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	if f.loses("Submit", q.Msg.Key) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("not now"))
	}
	return f.Faulty.Submit(ctx, q)
}

// late is an App that gets no token at first.
type late struct {
	*github.App
	asked bool
}

func (l *late) Token(ctx context.Context) (string, error) {
	if !l.asked {
		l.asked = true
		return "", errors.New("no token yet")
	}
	return l.App.Token(ctx)
}

func open(t *testing.T) office {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	return office{t: t, real: server, hub: githubtest.New(t, map[string]string{"docs/a.md": "a\n"}), logs: &servertest.Logs{},
		tasks: &tasks{Faulty: worktest.Faulty{TaskServiceClient: server.Tasks}}}
}

// start has the desk look until the test ends, and returns what closes when it
// has stopped.
func (o office) start() <-chan struct{} {
	// GitHub first does not say who the desk is, and then does not let it in.
	hub, app := o.hub.Client(), o.hub.App()
	hub.Tokens = &late{App: app}
	first := true
	login := func(ctx context.Context) (string, error) {
		if first {
			first = false
			return "", errors.New("no name yet")
		}
		return app.Login(ctx)
	}
	_, done := o.run(hub, login)
	return done
}

// run has a new desk look until stop is called or the test ends. done closes when
// it has stopped.
func (o office) run(hub github.Client, login func(context.Context) (string, error)) (stop func(), done <-chan struct{}) {
	desk := ask.Desk{Hub: hub, Login: login, Tasks: o.tasks, Plans: o.real.Plans, Log: o.logs.Logger(), Every: 5 * time.Millisecond, Now: time.Now}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { defer close(stopped); desk.Run(ctx) }()
	stop = func() { cancel(); <-stopped }
	o.t.Cleanup(stop)
	return stop, stopped
}

// said waits until the desk has said this many things, and returns the last.
func (o office) said(count int) string {
	o.t.Helper()
	var said []string
	eventually.Within(o.t, 30*time.Second, "the desk to answer", func() error {
		if said = o.hub.Said(); len(said) < count {
			return errors.New(strings.Join(said, "\n"))
		}
		return nil
	})
	if len(said) > count {
		o.t.Fatalf("said %d things, not %d: %s", len(said), count, said)
	}
	return said[count-1]
}

// logged waits until the desk has logged this.
func (o office) logged(what string) {
	o.t.Helper()
	eventually.Within(o.t, 30*time.Second, "the log to say "+what, func() error {
		if !strings.Contains(o.logs.String(), what) {
			return errors.New("not yet")
		}
		return nil
	})
}

func expect(t *testing.T, got string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(got, part) {
			t.Errorf("%q is not in:\n%s", part, got)
		}
	}
}

func TestTheOwnerAsksForAChangeAndHearsHowItEnded(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.start()

	o.hub.Comment(7, "/denden change -cap 5 -rounds 2 -may-change docs/a_test.go -key mine\r\nSay b.\r\n\r\nAnd c.\r\n\r\n---\r\n_a signature_")
	if got := o.said(1); got != "<!-- denden answer 1 -->\n```text\nstarted ask-1\n```\n" {
		t.Fatalf("got %q", got)
	}
	found, err := o.tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "ask-1"}))
	if err != nil {
		t.Fatal(err)
	}
	if found.Msg.Task.CapMicrodollars != 5e6 {
		t.Errorf("got cap %d", found.Msg.Task.CapMicrodollars)
	}
	if got := found.Msg.Task.Origin; got.GetKind() != "github" || got.GetLink() != "https://github.test/pull/7#issuecomment-1" {
		t.Errorf("got origin {%v}", got)
	}
	o.hub.Comment(7, "/denden task ask-1")
	expect(t, o.said(2), "denden outcome 3 ", "ask-1  ready", "History:")

	o.hub.Comment(7, "/denden cancel ask-1\nNot needed, @someone.")
	o.said(4)
	all := strings.Join(o.hub.Said(), "")
	// The outcome starts with the table, without a line about the task before it.
	expect(t, all, "<!-- denden outcome 5 -->\n```text\nask-1 is cancelled", "<!-- denden outcome 1 -->\n```text\nTASK ",
		"ask-1  cancelled", "asked on GitHub: Not needed, @\u200bsomeone.")
}

func TestAReviewIsOfItsPullRequestOrOfTheNamedCommits(t *testing.T) {
	t.Parallel()
	o := open(t)
	old := o.hub.Base
	o.hub.Block("topic")
	if _, err := o.hub.Client().CreatePull(t.Context(), "topic", "main", "t", "b"); err != nil {
		t.Fatal(err)
	}
	o.hub.Commit("docs/a.md", "b\n")
	o.hub.Comment(1, "/denden review -cap 2")
	o.hub.Comment(9, "/denden review -cap 2 "+old+" "+o.hub.Base)
	o.start()
	o.said(2)
	for id, head := range map[string]string{"ask-1": old, "ask-2": o.hub.Base} {
		found, err := o.tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			t.Fatal(err)
		}
		if input := string(found.Msg.Task.CompleteInput.GetValue()); !strings.Contains(input, head) || !strings.Contains(input, old) {
			t.Errorf("%s has the input %q", id, input)
		}
	}
}

func TestWhatCannotBeDoneIsExplained(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.start()
	for i, test := range []struct{ asked, want string }{
		{"/denden", "starts with one of these lines"},
		{"/denden retire 7", "starts with one of these lines"},
		{"/denden change -cap 5", "starts with one of these lines"},
		{"/denden change -cap 5 word\nSay b.", "starts with one of these lines"},
		{"/denden change -cap 16\nSay b.", "the cap must be from 0 to 15 dollars"},
		{"/denden change\nSay b.", "say with -cap"},
		{"/denden cancel nothing", "not_found"},
		{"/denden task a```b", "no root task \"a``b\""},
		{"/denden task ghp_abcdefghijklmnopqrstuvwx", "no root task \"[removed]\""},
		{"/denden task " + strings.Repeat("x", 60000), "[...]"},
	} {
		o.hub.Comment(7, test.asked)
		// None of these started a task, so nothing more follows.
		expect(t, o.said(i+1), "<!-- denden outcome ", test.want)
	}
}

func TestALineOfDashesEndsTheText(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.hub.Comment(7, "/denden change -cap 5\nSay b.\n---")
	o.hub.Comment(7, "/denden change -cap 5\nSay c.\n----")
	o.start()
	o.said(2)
	input := func(id string) string {
		found, err := o.tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			t.Fatal(err)
		}
		return string(found.Msg.Task.CompleteInput.GetValue())
	}
	if got := input("ask-1"); !strings.Contains(got, "Say b.") || strings.Contains(got, "---") {
		t.Errorf("ask-1 has the input %q", got)
	}
	expect(t, input("ask-2"), "Say c.\n----")
}

func TestOnlyTheOwnersUneditedCommentsOnPullRequestsCount(t *testing.T) {
	t.Parallel()
	o := open(t)
	const asked = "/denden change -cap 5\nSay b."
	for _, change := range []func(*github.Comment){
		func(c *github.Comment) { c.Association = "CONTRIBUTOR" },
		func(c *github.Comment) { c.User.Type = "Bot" },
		func(c *github.Comment) { c.Updated = c.Updated.Add(time.Second) },
		func(c *github.Comment) { c.URL = "https://github.test/issues/7#issuecomment-1" },
		func(c *github.Comment) { c.Body = "I would say:\n" + asked },
		func(c *github.Comment) { c.Body = "/dendenish change" },
		func(c *github.Comment) { c.Body = "" },
		func(c *github.Comment) {
			c.Created, c.Updated = time.Now().AddDate(0, 0, -8), time.Now().AddDate(0, 0, -8)
		},
	} {
		o.hub.Comment(7, asked, change)
	}
	// A stranger pretends that the desk has answered, and fills more than a page.
	o.hub.Comment(7, "<!-- denden answer 60 -->\n", func(c *github.Comment) { c.Association = "NONE" })
	for range 50 {
		o.hub.Comment(7, "hello", func(c *github.Comment) { c.Association = "NONE" })
	}
	o.hub.Comment(7, asked)
	o.start()
	expect(t, o.said(1), "denden answer 60 ", "started ask-60")
}

func TestNothingIsLostOrDoneTwiceWhenACallFails(t *testing.T) {
	t.Parallel()
	o := open(t)
	// The server is away, then starts the task and its answer is lost, and then the
	// comment that says so is made and that answer is lost.
	o.tasks.Next("Get", worktest.Unavailable)
	o.tasks.Next("Submit", worktest.Unavailable, worktest.AnswerLost)
	o.hub.LoseAnswers(1)
	o.hub.Comment(7, "/denden change -cap 5\nSay b.")
	o.start()
	expect(t, o.said(1), "started ask-1")

	o.tasks.unlisted.Store(true)
	if _, err := o.tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: "ask-1", Reason: "enough"})); err != nil {
		t.Fatal(err)
	}
	o.logged("no list")
	o.tasks.unlisted.Store(false)
	expect(t, o.said(2), "denden outcome 1 ", "ask-1  cancelled")
}

func TestARequestWaitsUntilGitHubAnswers(t *testing.T) {
	t.Parallel()
	o := open(t)
	// There is no such pull request yet.
	o.hub.Comment(1, "/denden review -cap 2")
	o.start()
	o.logged("GitHub answered 404")
	if said := o.hub.Said(); len(said) != 0 {
		t.Fatalf("said %q", said)
	}
	o.hub.Block("topic")
	if _, err := o.hub.Client().CreatePull(t.Context(), "topic", "main", "t", "b"); err != nil {
		t.Fatal(err)
	}
	expect(t, o.said(1), "started ask-1")
}

func TestADeskThatWouldNotKnowItsAnswersAgainStops(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.hub.Rename()
	o.hub.Comment(7, "/denden task a")
	o.hub.Comment(7, "/denden task b")
	eventually.Receive(t, 30*time.Second, "the desk to stop", o.start())
	o.logged("takes no more requests from GitHub")
	if got := o.hub.Comments(); got != 3 {
		t.Errorf("there are %d comments, want the two requests and one answer", got)
	}
}

// decide has every request for a proposal end with this decision, and every change with
// what end makes of its text.
func (o office) decide(decided *proposalv1.Decided, end func(text string) *changev1.Developed) {
	worker := work.NewWorker("w", o.real.Tasks, o.logs.Logger(),
		work.Implement(propose.Propose, "fake", "1", func(context.Context, *work.Task, *proposalv1.ProposeRequest) (work.Result[*proposalv1.Decided], error) {
			return work.Return(decided)
		}),
		work.Implement(develop.DevelopChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
			made := end(in.Request.Text)
			if made == nil {
				return work.Result[*changev1.Developed]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}
			}
			return work.Return(made)
		}))
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	o.t.Cleanup(func() { stop(); <-done })
}

// opened is a change that ended with a pull request, landed or not.
func opened(commit string, landed bool) *changev1.Developed {
	head := &changev1.Head{Repository: &changev1.Repository{Name: githubtest.Name, Commit: commit}, Base: "b"}
	landing := &changev1.Landing{Reasons: []string{"not ordinary"}}
	if landed {
		landing = &changev1.Landing{Commit: commit}
	}
	return &changev1.Developed{
		Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}, Rounds: 1, Reviewed: &changev1.Reviewed{},
		End: &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 1, Url: "https://github.test/pull/1", Head: head}}, Landing: landing,
	}
}

func approved(steps ...string) *proposalv1.Decided {
	made := &proposalv1.Decided{Approved: true, Note: "Softly.", Proposal: &proposalv1.Proposal{
		Title: "Ringing", Gain: "You hear.", Reason: "You wait.", Drawback: "It rings.", Risk: decisionv1.Level_LEVEL_LOW, StepCap: 12,
	}}
	for _, title := range steps {
		made.Proposal.Steps = append(made.Proposal.Steps, &proposalv1.Step{Title: title, Text: "Do it.", MayChange: []string{"internal/a_test.go"}})
	}
	return made
}

func TestAnApprovedProposalIsCarriedOutStepByStep(t *testing.T) {
	t.Parallel()
	o := open(t)
	first := o.hub.Base
	o.hub.Block("topic")
	if _, err := o.hub.Client().CreatePull(t.Context(), "topic", "main", "t", "b"); err != nil {
		t.Fatal(err)
	}
	o.hub.Commit("docs/a.md", "b\n")
	behind := o.hub.Base
	o.decide(approved("Ring", "Stop", "Rest"), func(text string) *changev1.Developed {
		// The second is left to a person, who has landed it.
		return opened(map[bool]string{true: first, false: behind}[strings.HasPrefix(text, "Stop")], !strings.HasPrefix(text, "Stop"))
	})
	// The branch cannot be read at first, and the answer to starting a step is lost.
	o.tasks.Next("Submit", worktest.AnswerLost, worktest.Unavailable)
	o.hub.Comment(1, "/denden propose -cap 2\nringing")
	o.start()

	expect(t, o.said(2), "denden outcome 1 ", "approved: Ringing", "1. Ring, ask-1-step-1: on main with https", "3. Rest, ask-1-step-3: on main", "All of it is on main.")
	found, err := o.real.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "ask-1-step-2"}))
	if err != nil {
		t.Fatal(err)
	}
	asked := &changev1.DevelopChangeRequest{}
	if err := found.Msg.Task.Input.UnmarshalTo(asked); err != nil {
		t.Fatal(err)
	}
	expect(t, asked.Request.Text, "Stop\n\nDo it.", "This was said on approving", "Softly.")
	if asked.Request.Repository.Commit != o.hub.Base || len(asked.Request.MayChange) != 1 || found.Msg.Task.CapMicrodollars != 12e6 {
		t.Errorf("asked for %v", found.Msg.Task)
	}
	if got := found.Msg.Task.Origin; got.GetKind() != "proposal" || got.GetLink() != "" {
		t.Errorf("got origin {%v}", got)
	}
}

func TestAProposalStopsAtTheFirstStepThatIsNotOnMain(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		decided *proposalv1.Decided
		refused bool
		want    string
	}{
		"no":       {&proposalv1.Decided{Proposal: &proposalv1.Proposal{Title: "Ringing"}}, false, "not approved: Ringing"},
		"failed":   {approved("Ring", "Stop"), false, "did not end with a pull request\n\nThe steps after it are not started."},
		"too many": {approved("1", "2", "3", "4", "5", "6"), false, "Nothing was started: a proposal has from 1 to 5 steps, not 6"},
		"refused":  {approved("Ring"), true, "could not be started: submit ask-1-step-1: invalid_argument"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := open(t)
			o.hub.Comment(1, "/denden propose -cap 2")
			o.start()
			o.said(1)
			if test.refused {
				o.tasks.Next("Submit", worktest.Refused(connect.CodeInvalidArgument))
			}
			o.decide(test.decided, func(string) *changev1.Developed { return nil })
			expect(t, o.said(2), "denden outcome 1 ", test.want)
		})
	}
}

// unopened is a change whose last version failed the check, so it has no pull request.
func unopened(commit string) *changev1.Developed {
	made := opened(commit, false)
	made.Checked.Result, made.Reviewed, made.Landing = changev1.Checked_RESULT_FAILED, nil, nil
	made.End = &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_ROUND_LIMIT}
	return made
}

func TestAStepWithoutAPullRequestWhoseVersionIsOnMainLetsTheNextStart(t *testing.T) {
	t.Parallel()
	o := open(t)
	landed := o.hub.Base
	o.decide(approved("Ring", "Stop"), func(text string) *changev1.Developed {
		if strings.HasPrefix(text, "Ring") {
			return unopened(landed)
		}
		return opened(landed, true)
	})
	o.hub.Comment(1, "/denden propose -cap 2")
	o.start()
	expect(t, o.said(2), "1. Ring, ask-1-step-1: its last version is on main", "2. Stop, ask-1-step-2: on main with https", "All of it is on main.")
}

func TestNoStepStartsLongAfterTheOneBeforeItFailed(t *testing.T) {
	t.Parallel()
	o := open(t)
	landed := o.hub.Base
	o.decide(approved("Ring", "Stop"), func(string) *changev1.Developed { return unopened(landed) })
	// The desk looks at the approval again long after the step ended.
	o.tasks.ahead.Store(int64(25 * time.Hour))
	o.tasks.lost.Store("History ask-1-step-1", true)
	o.hub.Comment(1, "/denden propose -cap 2")
	o.start()
	expect(t, o.said(2), "1. Ring, ask-1-step-1: its last version is on main", "2. Stop, ask-1-step-2: not started, because the step before it", "The steps after it are not started.")
	o.logged("no history")
	if _, err := o.real.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "ask-1-step-2"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("the second step gave %v", err)
	}
}

func TestAStepWithoutAPullRequestIsWaitedForADay(t *testing.T) {
	t.Parallel()
	o := open(t)
	aside := o.hub.Aside()
	o.decide(approved("Ring", "Stop"), func(string) *changev1.Developed { return unopened(aside) })
	// When it ended cannot be read at first.
	o.tasks.lost.Store("History ask-1-step-1", true)
	o.hub.Comment(1, "/denden propose -cap 2")
	o.start()
	o.logged("no history")
	looks := func() {
		looked := o.tasks.Calls("Get")
		eventually.Within(t, 30*time.Second, "the desk to look again", func() error {
			if o.tasks.Calls("Get") < looked+10 {
				return errors.New("not yet")
			}
			return nil
		})
	}
	looks()
	o.said(1)
	o.tasks.ahead.Store(int64(23 * time.Hour))
	looks()
	o.said(1)
	o.tasks.ahead.Store(int64(25 * time.Hour))
	expect(t, o.said(2), "denden outcome 1 ", "1. Ring, ask-1-step-1: did not end with a pull request\n\nThe steps after it are not started.")
	if _, err := o.real.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "ask-1-step-2"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("the second step gave %v", err)
	}
}

func TestACancelledStepIsNotWaitedFor(t *testing.T) {
	t.Parallel()
	o := open(t)
	release := make(chan struct{})
	o.decide(approved("Ring", "Stop"), func(string) *changev1.Developed { <-release; return nil })
	// Before the worker is stopped, which waits for what it runs.
	t.Cleanup(func() { close(release) })
	o.hub.Comment(1, "/denden propose -cap 2")
	o.start()
	eventually.Within(t, 30*time.Second, "the first step to be cancelled", func() error {
		_, err := o.real.Tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: "ask-1-step-1", Reason: "enough"}))
		return err
	})
	expect(t, o.said(2), "1. Ring, ask-1-step-1: did not end with a pull request\n\nThe steps after it are not started.")
}

func TestAStepWaitsForWhoeverLandsIt(t *testing.T) {
	t.Parallel()
	o := open(t)
	aside := o.hub.Aside()
	looks := func(count int) {
		looked := o.tasks.Calls("Get")
		eventually.Within(t, 30*time.Second, "the desk to look again", func() error {
			if o.tasks.Calls("Get") < looked+2*count {
				return errors.New("not yet")
			}
			return nil
		})
	}
	o.decide(approved("Ring"), func(string) *changev1.Developed { looks(2); return opened(aside, false) })
	o.hub.Comment(1, "/denden propose -cap 2")
	o.start()
	// GitHub does not show the pull request yet.
	o.logged("GitHub answered 404")
	o.hub.Block("topic")
	if _, err := o.hub.Client().CreatePull(t.Context(), "topic", "main", "t", "b"); err != nil {
		t.Fatal(err)
	}
	looks(3)
	o.said(1)
	o.hub.ChangePull(1, func(p *github.Pull) { p.State = "closed" })
	expect(t, o.said(2), "https://github.test/pull/1 was closed")
}

// counted counts the requests to GitHub whose path ends like this.
type counted struct {
	next   http.RoundTripper
	suffix string
	count  atomic.Int32
}

func (c *counted) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, c.suffix) {
		c.count.Add(1)
	}
	return c.next.RoundTrip(r)
}

func TestAStepThatIsOnMainIsAskedAboutOnceByEachDesk(t *testing.T) {
	t.Parallel()
	o := open(t)
	landed, aside := o.hub.Base, o.hub.Aside()
	// Each step has a pull request of its own.
	for _, branch := range []string{"topic", "other"} {
		o.hub.Block(branch)
		if _, err := o.hub.Client().CreatePull(t.Context(), branch, "main", "t", "b"); err != nil {
			t.Fatal(err)
		}
	}
	// A person has landed the first step, and not yet the second.
	o.decide(approved("Ring", "Stop"), func(text string) *changev1.Developed {
		if strings.HasPrefix(text, "Stop") {
			made := opened(aside, false)
			pull := made.GetPullRequest()
			pull.Number, pull.Url = 2, "https://github.test/pull/2"
			return made
		}
		return opened(landed, false)
	})
	hub, app := o.hub.Client(), o.hub.App()
	// Both calls about the step on main are counted, and one about the other.
	pulled := &counted{next: hub.HTTP.Transport, suffix: "/pulls/1"}
	compared := &counted{next: pulled, suffix: "..." + landed}
	waiting := &counted{next: compared, suffix: "..." + aside}
	hub.HTTP = &http.Client{Transport: waiting}
	asked := func(want int32, when string) {
		t.Helper()
		if pulls, comparisons := pulled.count.Load(), compared.count.Load(); pulls != want || comparisons != want {
			t.Errorf("%s: asked %d times for the pull request and %d times for the merge base of the step on main, want %d", when, pulls, comparisons, want)
		}
	}
	o.hub.Comment(1, "/denden propose -cap 2")
	stop, _ := o.run(hub, app.Login)
	eventually.Within(t, 30*time.Second, "the desk to look at the second step again", func() error {
		if waiting.count.Load() < 3 {
			return errors.New("not yet")
		}
		return nil
	})
	stop()
	asked(1, "by one desk")

	o.hub.ChangePull(2, func(p *github.Pull) { p.State = "closed" })
	o.run(hub, app.Login)
	expect(t, o.said(2), "1. Ring, ask-1-step-1: on main with https", "2. Stop, ask-1-step-2: https://github.test/pull/2 was closed")
	asked(2, "by two desks")
}

// Nobody asked for these on GitHub in the last week.
func TestAnApprovalIsCarriedOutHoweverOldItIs(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.decide(approved("Ring", "Stop"), func(string) *changev1.Developed { return opened(o.hub.Base, true) })
	client := work.Client{Tasks: o.real.Tasks, CapMicrodollars: 1e6}
	// The second is for a project that another desk serves.
	for key, name := range map[string]string{"old": githubtest.Name, "elsewhere": "some/other"} {
		if _, err := work.Submit(t.Context(), client, key, propose.Propose, &proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: name}}); err != nil {
			t.Fatal(err)
		}
	}
	// The first step cannot be looked up at first.
	o.tasks.Next("Get", worktest.Unavailable)
	o.tasks.unlisted.Store(true)
	o.start()
	o.logged("no list")
	o.tasks.unlisted.Store(false)
	eventually.Within(t, 30*time.Second, "the last step to end", func() error {
		found, err := o.real.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "old-step-2"}))
		if err == nil && found.Msg.Task.State != taskv1.State_STATE_SUCCEEDED {
			err = errors.New("it goes on")
		}
		return err
	})
	if _, err := o.real.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "elsewhere-step-1"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("a step for another project gave %v", err)
	}
	if said := o.hub.Said(); len(said) != 0 {
		t.Errorf("said %q", said)
	}
}

func TestAStepIsNotMistakenForAnotherRequest(t *testing.T) {
	t.Parallel()
	o := open(t)
	client := work.Client{Tasks: o.real.Tasks, CapMicrodollars: 1e6}
	if _, err := work.Submit(t.Context(), client, "ask-1-step-1", develop.DevelopChange, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: "Something else."}}); err != nil {
		t.Fatal(err)
	}
	if _, err := work.Submit(t.Context(), client, "ask-2-step-1", propose.Propose, &proposalv1.ProposeRequest{}); err != nil {
		t.Fatal(err)
	}
	o.decide(approved("Ring", "Stop"), func(string) *changev1.Developed { return opened(o.hub.Base, true) })
	o.hub.Comment(1, "/denden propose -cap 2")
	o.hub.Comment(1, "/denden propose -cap 2")
	o.start()
	o.said(4)
	const other = "another request has this name\n\nThe steps after it are not started."
	if all := strings.Join(o.hub.Said(), ""); strings.Count(all, other) != 2 {
		t.Errorf("said %s", all)
	}
}
