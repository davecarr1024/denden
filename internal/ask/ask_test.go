//go:build integration

package ask_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/ask"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
)

// office is a desk that looks at a fake GitHub, before a server without workers.
type office struct {
	t     *testing.T
	hub   *githubtest.GitHub
	tasks *tasks
	logs  *servertest.Logs
}

// tasks can also fail to list, unlike a Faulty alone.
type tasks struct {
	worktest.Faulty
	unlisted atomic.Bool
}

func (f *tasks) List(ctx context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if f.unlisted.Load() {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no list"))
	}
	return f.TaskServiceClient.List(ctx, q)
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
	return office{t: t, hub: githubtest.New(t, map[string]string{"docs/a.md": "a\n"}), logs: &servertest.Logs{},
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
	desk := ask.Desk{Hub: hub, Login: login, Tasks: o.tasks, Log: o.logs.Logger(), Every: 5 * time.Millisecond, Now: time.Now}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); desk.Run(ctx) }()
	o.t.Cleanup(func() { stop(); <-done })
	return done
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
