//go:build integration

package ask_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/ask"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/upkeep"
	"github.com/davecarr1024/denden/internal/work"
)

// planner is an office whose project lets Denden start so many changes in a day. Its
// database's clock starts early in an hour, and is moved by hand.
type planner struct {
	office
	daily int
	// looks counts how often the desk has looked.
	looks atomic.Int64
	// through is the way to GitHub, if it is not the usual one.
	through *http.Client
	// local is where the desk finds the repository, if it is not the usual place.
	local string
	// held says which requests are held, if the desk can ask.
	held func(ctx context.Context, root string) (bool, error)
	// aged has the desk take the proposals of 2020 for older than they are.
	aged bool
	// readings is where the desk reads the plans, if it is not the server.
	readings planv1connect.PlanServiceClient
	mu       sync.Mutex
	// asked holds what each choice was asked with.
	asked []*planningv1.ChooseNextRequest
}

func plan(t *testing.T, daily int) *planner {
	t.Helper()
	p := &planner{office: open(t), daily: daily}
	// A choice is named after its hour, which must not turn by itself while a test goes on.
	p.later(early(time.Now()))
	p.hub = githubtest.New(t, map[string]string{
		"docs/a.md": "a\n", "docs/roadmap.md": "# Plan\n\nIt rings\nwhen asked.\n\nIt also shines when asked.\n",
	})
	return p
}

// early returns how far ahead of now the next time is that is a minute past a full hour,
// which is at most an hour. The minute allows for a database whose clock is a little behind.
func early(now time.Time) time.Duration {
	return now.Add(time.Hour - time.Minute).Truncate(time.Hour).Add(time.Minute).Sub(now)
}

func TestAPlannersClockStartsEarlyInAnHour(t *testing.T) {
	t.Parallel()
	full := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)
	for _, from := range []time.Duration{-time.Hour / 2, -15 * time.Second, -time.Nanosecond, 0, time.Minute - time.Nanosecond, time.Minute, time.Minute + time.Nanosecond} {
		now := full.Add(from)
		ahead := early(now)
		if then := now.Add(ahead); ahead <= 0 || ahead > time.Hour || then.Sub(then.Truncate(time.Hour)) != time.Minute {
			t.Errorf("at %v the clock starts %v ahead, at %v", now, ahead, then)
		}
	}
}

// chooses has a worker make these choices one after another, and then find nothing, as it
// does where a title is empty. A change of which end makes nothing goes on for good.
func (p *planner) chooses(end func(text string) *changev1.Developed, titles ...string) {
	p.work(work.Implement(planning.ChooseNext, "fake", "1", func(_ context.Context, _ *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.asked = append(p.asked, in)
		if n := len(p.asked); n <= len(titles) && titles[n-1] != "" {
			words := "It rings when asked."
			if titles[n-1] == "Shine" {
				words = "It also shines when asked."
			}
			return work.Return(&planningv1.Choice{
				Pick:   &planningv1.Pick{Reason: "It is first.", Piece: &planningv1.Piece{Aim: "It rings.", Path: "docs/roadmap.md", Words: words}},
				Change: &proposalv1.Step{Title: titles[n-1], Text: "Do it.", MayChange: []string{"internal/a_test.go"}},
			})
		}
		return work.Return(&planningv1.Choice{Pick: &planningv1.Pick{Reason: "All is done."}})
	}))
	if end != nil {
		p.decide(approved("Ring"), end)
	}
}

// work runs a worker until the test ends.
func (o office) work(offers ...work.Implementation) {
	worker := work.NewWorker("chooser", o.real.Tasks, o.logs.Logger(), offers...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	o.t.Cleanup(func() { stop(); <-done })
}

// plans has a desk of a program built from this commit look until stop is called.
func (p *planner) plans(commit string) (stop func()) {
	hub := p.hub.Client()
	hub.HTTP = cmp.Or(p.through, hub.HTTP)
	app := p.hub.App()
	login := func(ctx context.Context) (string, error) {
		p.looks.Add(1)
		return app.Login(ctx)
	}
	desk := ask.Desk{
		Hub: hub, Login: login, Tasks: p.tasks, Plans: p.real.Plans, Log: p.logs.Logger(),
		Every: 5 * time.Millisecond, Commit: commit, Daily: p.daily, Local: cmp.Or(p.local, p.hub.Repositories),
		Now: time.Now,
	}
	if p.aged {
		desk.Tasks = aged{p.tasks}
	}
	if p.readings != nil {
		desk.Plans = p.readings
	}
	if p.held != nil {
		desk.Tasks = ask.HeldTasks{TaskServiceClient: p.tasks, Held: p.held}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); desk.Run(ctx) }()
	stop = func() { cancel(); <-done }
	p.t.Cleanup(stop)
	return stop
}

// later moves the clock by which tasks are listed.
func (p *planner) later(by time.Duration) { p.tasks.ahead.Add(int64(by)) }

func (p *planner) choices() []*planningv1.ChooseNextRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

// chosen waits until so many choices were made, and checks that no more follow.
func (p *planner) chosen(count int) {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("choice %d", count), func() error {
		if made := len(p.choices()); made < count {
			return fmt.Errorf("there are %d; the log says %s", made, p.logs)
		}
		return nil
	})
	looked := p.looks.Load()
	eventually.Within(p.t, 30*time.Second, "the desk to look again", func() error {
		if p.looks.Load() < looked+4 {
			return errors.New("not yet")
		}
		return nil
	})
	if made := len(p.choices()); made != count {
		p.t.Fatalf("%d choices were made, want %d", made, count)
	}
}

// changes waits until Denden has started so many changes by itself, and returns them, the
// latest first.
func (p *planner) changes(count int) (found []*taskv1.Task) {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("change %d", count), func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true}))
		if err != nil {
			return err
		}
		found = slices.DeleteFunc(listed.Msg.Tasks, func(t *taskv1.Task) bool { return !strings.HasSuffix(t.Id, "-change") })
		if len(found) != count {
			return fmt.Errorf("there are %d; the log says %s", len(found), p.logs)
		}
		return nil
	})
	return found
}

// awaited waits until a choice is asked for.
func (p *planner) awaited() {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, "a choice to be asked for", func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "next-"}))
		if err == nil && len(listed.Msg.Tasks) == 0 {
			err = errors.New("not yet")
		}
		return err
	})
}

func (p *planner) submit(origin, key, text string) { p.submitAt("", origin, key, text) }

// submitAt is like submit, for a change of this commit.
func (p *planner) submitAt(base, origin, key, text string) {
	p.t.Helper()
	client := work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}
	if origin != "" {
		client.Origin = &taskv1.Origin{Kind: origin}
	}
	_, err := work.Submit(p.t.Context(), client, key, develop.DevelopChange,
		&changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: text, Repository: &changev1.Repository{Name: githubtest.Name, Commit: base}}})
	if err != nil {
		p.t.Fatal(err)
	}
}

// judgedToday asks for a review of what landed, so that for a day the desk starts none
// and logs nothing about one.
func (p *planner) judgedToday() {
	p.t.Helper()
	_, err := work.Submit(p.t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, "upkeep-today", upkeep.ReviewAlignment,
		&upkeepv1.ReviewAlignmentRequest{Repository: githubtest.Name, Base: p.hub.Base, Head: p.hub.Base})
	if err != nil {
		p.t.Fatal(err)
	}
}

// checkedToday asks for a check of the pieces, so that for a day the desk starts none.
func (p *planner) checkedToday() {
	p.t.Helper()
	_, err := work.Submit(p.t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, "pieces-today", upkeep.CheckPieces,
		&upkeepv1.CheckPiecesRequest{Repository: githubtest.Name, Commit: p.hub.Base})
	if err != nil {
		p.t.Fatal(err)
	}
}

func TestTheDeskStartsWhatWasChosenAndThenHasTheNextChosen(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.chooses(func(string) *changev1.Developed { return opened(p.hub.Base, true) }, "Ring", "Shine")
	// Else the second lost answer could be that of a check of the pieces.
	p.checkedToday()
	// The answers to asking for a choice and to starting it are lost.
	p.tasks.Next("Submit", worktest.AnswerLost, worktest.AnswerLost)
	p.tasks.Next("Get", worktest.Unavailable)
	p.plans(p.hub.Base)

	task := p.changes(1)[0]
	asked := &changev1.DevelopChangeRequest{}
	if err := task.Input.UnmarshalTo(asked); err != nil {
		t.Fatal(err)
	}
	if asked.Request.Text != "Ring\n\nDo it.\n\nDenden chose this from docs/roadmap.md, which says:\nIt rings when asked." ||
		asked.Request.Repository.Commit != p.hub.Base || len(asked.Request.MayChange) != 1 || task.CapMicrodollars != 9e6 || task.Origin.GetKind() != "denden" {
		t.Errorf("asked for %v", task)
	}

	// Not twice in an hour.
	p.chosen(1)
	p.later(time.Hour)
	p.changes(2)
	p.later(time.Hour)
	p.chosen(3)
	recent := p.choices()[2].Record.Recent
	if len(recent) != 2 || recent[1].Text == "A private request." || !strings.HasPrefix(recent[0].Text, "Shine") || recent[0].State != planningv1.Work_STATE_LANDED || recent[1].DecidedBy != "It rings when asked." {
		t.Errorf("the third choice knows of %v", recent)
	}

	// The same plan is not weighed again on the same day.
	p.later(5 * time.Hour)
	p.chosen(3)
	p.later(20 * time.Hour)
	p.chosen(4)
}

// A text without such a line stays as it was, as the test above shows.
func TestAChosenChangeKeepsOnlyTheLinesThatCanBeChecked(t *testing.T) {
	t.Parallel()
	const (
		succeeds = "Shows: denden.change.v1.ChangeService.WriteChange succeeds"
		ends     = `Shows: "the bell is stuck" ends`
	)
	p := plan(t, 3)
	p.work(work.Implement(planning.ChooseNext, "fake", "1", func(context.Context, *work.Task, *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
		return work.Return(&planningv1.Choice{
			Pick: &planningv1.Pick{Reason: "It is first.", Piece: &planningv1.Piece{Aim: "It rings.", Path: "docs/roadmap.md", Words: "It rings when asked."}},
			Change: &proposalv1.Step{Title: "Ring", Text: strings.Join([]string{
				"Do it.", succeeds, "Shows: it works", ends, `Shows: "too short" ends`,
				"Shows: denden.change.v1.ChangeService.Nothing succeeds", "Then rest.",
				// The forms as the instructions show them, copied.
				"Shows: CONTRACT succeeds", `Shows: "WORDS" ends`,
			}, "\n")},
		})
	}))
	p.plans(p.hub.Base)

	asked := &changev1.DevelopChangeRequest{}
	if err := p.changes(1)[0].Input.UnmarshalTo(asked); err != nil {
		t.Fatal(err)
	}
	want := "Ring\n\nDo it.\n" + succeeds + "\n" + ends + "\nThen rest.\n\nDenden chose this from docs/roadmap.md, which says:\nIt rings when asked."
	if asked.Request.Text != want {
		t.Errorf("asked for %q, want %q", asked.Request.Text, want)
	}
}

func TestTheNumberOfTheSettingLimitsNothing(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.chooses(func(string) *changev1.Developed { return opened(p.hub.Base, true) }, "Ring", "Shine")
	p.plans(p.hub.Base)
	p.changes(1)
	p.later(time.Hour)
	p.changes(2)
}

func TestEachHourMayChooseAgainWhereMainHasMoved(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.chooses(nil)
	for n := range 4 {
		p.hub.Commit("docs/a.md", strings.Repeat("b", n+2))
		stop := p.plans(p.hub.Base)
		p.chosen(n + 1)
		stop()
		p.later(time.Hour)
	}
}

func TestWhileThePlansAreBehindTwoOfItsOwnChangesGoOnSideBySide(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.used("claude-plan", "weekly", 0, 0)
	// Nobody writes, so its changes go on.
	p.chooses(nil, "Ring", "Shine", "Hum")
	p.plans(p.hub.Base)
	p.changes(1)
	p.later(time.Hour)
	p.changes(2)
	p.later(time.Hour)
	p.chosen(2)
}

func TestARequestOfTheOwnerTakesTheLastPlace(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.used("claude-plan", "weekly", 0, 0)
	p.chooses(nil, "Ring", "Shine")
	p.submit("github", "ask-1", "Sing.")
	p.submit("den", "ask-2", "Sing for Tim.")
	p.plans(p.hub.Base)
	p.changes(1) // The two that were asked for are not among these.
	p.later(time.Hour)
	p.chosen(1)
}

func TestWhatGoesOnCountsWithWhatWaitsForAPerson(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.used("claude-plan", "weekly", 0, 0)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	turn := func(state string) { p.hub.ChangePull(1, func(pull *github.Pull) { pull.State = state }) }
	waits := p.hub.Aside()
	titles := []string{"a", "b", "c", "Shine"}
	p.work(work.Implement(planning.ChooseNext, "fake", "1", func(_ context.Context, _ *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.asked = append(p.asked, in)
		n := len(p.asked)
		if n == 4 {
			turn("open") // Two wait again before the fourth can be started.
		}
		words := "It rings when asked."
		if titles[n-1] == "Shine" {
			// By then two on the other words have failed, so no choice may quote those.
			words = "It also shines when asked."
		}
		return work.Return(&planningv1.Choice{
			Pick:   &planningv1.Pick{Reason: "It is first.", Piece: &planningv1.Piece{Aim: "It rings.", Path: "docs/roadmap.md", Words: words}},
			Change: &proposalv1.Step{Title: titles[n-1], Text: "Do it.", MayChange: []string{"internal/a_test.go"}},
		})
	}))
	// The third goes on until the test ends.
	over := make(chan struct{})
	p.decide(approved("Ring"), func(text string) *changev1.Developed {
		if strings.HasPrefix(text, "c") {
			<-over
			return nil
		}
		return opened(waits, false)
	})
	// It runs before the cleanup that waits for the worker.
	t.Cleanup(func() { close(over) })
	p.plans(p.hub.Base)
	for n := range 3 {
		p.changes(n + 1)
		p.later(time.Hour)
	}
	p.chosen(3)
	turn("closed")
	p.chosen(3) // It was looked at in this hour.
	p.later(time.Hour)
	p.chosen(4)
	p.changes(3)
	turn("closed")
	p.later(time.Hour)
	p.changes(4)
}

func TestWhatWaitsIsCountedAnewWhenOneOfItsOwnEnds(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.used("claude-plan", "weekly", 0, 0)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	waits := p.hub.Aside()
	over := make(chan struct{})
	end := sync.OnceFunc(func() { close(over) })
	p.chooses(func(text string) *changev1.Developed {
		if strings.HasPrefix(text, "c") {
			<-over
			return nil
		}
		return opened(waits, false)
	}, "a", "b", "c")
	// It runs before the cleanup that waits for the worker.
	t.Cleanup(end)
	p.plans(p.hub.Base)
	for n := range 3 {
		p.changes(n + 1)
		p.later(time.Hour)
	}
	// Two wait, and the third goes on.
	p.logged("wait for a person")
	p.chosen(3)
	end() // It fails, so only two are left, also in this hour.
	p.chosen(4)
}

func TestAChangeUnderWayIsNotAlsoCountedAsWaiting(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.used("claude-plan", "weekly", 0, 0)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	waits := p.hub.Aside()
	over := make(chan struct{})
	p.chooses(func(text string) *changev1.Developed {
		if strings.HasPrefix(text, "a") {
			return opened(waits, false)
		}
		<-over
		return nil
	}, "a", "b", "c")
	// It runs before the cleanup that waits for the worker.
	t.Cleanup(func() { close(over) })
	p.plans(p.hub.Base)
	// With one that waits and one that goes on, a second of its own may start.
	for n := range 3 {
		p.changes(n + 1)
		p.later(time.Hour)
	}
}

func TestNothingIsChosenWhileNoWriterIsFree(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.chooses(nil)
	p.submit("github", "ask-1", "Sing.")
	p.submit("den", "ask-2", "Sing for Tim.")
	p.plans(p.hub.Base)
	p.chosen(0)
	p.decide(approved("Ring"), func(string) *changev1.Developed { return opened(p.hub.Base, true) })
	p.chosen(1)
}

func TestAChoiceIsMadeBesideAnotherChangeAndKnowsOfIt(t *testing.T) {
	t.Parallel()
	for origin, want := range map[string]string{"github": "Sing.", "den": "A private request."} {
		p := plan(t, 3)
		p.chooses(nil, "Ring", "Shine")
		p.submit(origin, "ask-1", "Sing.")
		p.plans(p.hub.Base)
		p.changes(1)
		if got := p.choices()[0].Record.UnderWay; !slices.Equal(got, []string{want}) {
			t.Errorf("knows that %q is under way, want %q", got, want)
		}
		// Its own change goes on, so it chooses nothing else.
		p.later(time.Hour)
		p.chosen(1)
	}
}

// used reports a reading, made so long ago, of a plan that stops at 80 percent and has one
// window, which resets in six days. Of a "weekly" one the pace is known, and 60 percent used
// is heading to run out.
func (p *planner) used(plan, window string, percent int32, ago time.Duration) {
	p.t.Helper()
	now := time.Now()
	_, err := p.real.Plans.ReportReading(p.t.Context(), connect.NewRequest(&planv1.ReportReadingRequest{Reading: &planv1.Reading{
		Plan: plan, ReadAt: timestamppb.New(now.Add(-ago)), StopPercent: 80,
		Windows: []*planv1.Window{{Name: window, UsedPercent: percent, ResetsAt: timestamppb.New(now.Add(6 * 24 * time.Hour))}},
	}}))
	if err != nil {
		p.t.Fatal(err)
	}
}

// own returns the choices and the changes that Denden has asked for.
func (p *planner) own() []*taskv1.Task {
	p.t.Helper()
	listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "next-"}))
	if err != nil {
		p.t.Fatal(err)
	}
	return listed.Msg.Tasks
}

// waited waits until the desk has said so many times that it waits for the plans, and then
// for some more looks, and checks that it has not said it again.
func (p *planner) waited(times int) {
	p.t.Helper()
	said := func() int { return strings.Count(p.logs.String(), "the model plans are heading to run out") }
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("wait %d for the plans", times), func() error {
		if said() < times {
			return fmt.Errorf("the log says %s", p.logs)
		}
		return nil
	})
	p.chosen(len(p.choices()))
	if got := said(); got != times {
		p.t.Errorf("said %d times that it waits, want %d", got, times)
	}
}

func TestDendenStartsNothingOfItsOwnWhileThePlansRunOut(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.used("claude-plan", "weekly", 60, 0)
	// Used up until its reset, which an old reading tells as well.
	p.used("codex-plan", "monthly", 80, 2*time.Hour)
	p.plans(p.hub.Base)
	p.waited(1)
	if own := p.own(); len(own) != 0 {
		t.Fatalf("asked for %v", own)
	}

	// The owner's request starts all the same.
	p.hub.Comment(7, "/denden change -cap 5\nSay b.")
	eventually.Within(t, 30*time.Second, "the owner's request to start", func() error {
		_, err := p.tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "ask-1"}))
		return err
	})

	// One plan with room is enough. Nobody chooses yet.
	p.used("codex-plan", "monthly", 10, 0)
	eventually.Within(t, 30*time.Second, "a choice to be asked for", func() error {
		if len(p.own()) == 0 {
			return errors.New("not yet")
		}
		return nil
	})

	// The choice is made while both run out, so its change waits.
	p.used("codex-plan", "monthly", 80, 0)
	p.chooses(func(string) *changev1.Developed { return opened(p.hub.Base, true) }, "Ring")
	p.waited(2)
	if own := p.own(); len(own) != 1 {
		t.Fatalf("asked for %v", own)
	}

	p.used("claude-plan", "weekly", 0, 0)
	p.changes(1)
}

func TestTheLastChoiceStillLeadsToAProposalWhileNoNewOneIsAskedFor(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.chooses(nil)
	p.asks("wait", "")
	stop := p.plans(p.hub.Base)
	p.chosen(1)
	stop()
	// The next look finds that a proposal may be made, that main has moved, and that the plans
	// are running out.
	p.drop("wait")
	p.used("claude-plan", "weekly", 60, 0)
	p.hub.Commit("docs/a.md", "b\n")
	p.later(time.Hour)
	p.plans(p.hub.Base)
	p.offered(1)
	p.waited(1)
}

// unread is a server of which the readings cannot be read.
type unread struct {
	planv1connect.PlanServiceClient
}

func (unread) ListReadings(context.Context, *connect.Request[planv1.ListReadingsRequest]) (*connect.Response[planv1.ListReadingsResponse], error) {
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("no readings"))
}

func TestAnOldOrUnreadableReadingHoldsNothingBack(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		ago      time.Duration
		readings planv1connect.PlanServiceClient
	}{
		"old":        {ago: 2 * time.Hour},
		"unreadable": {readings: unread{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := plan(t, 3)
			p.readings = test.readings
			p.used("claude-plan", "weekly", 60, test.ago)
			p.used("codex-plan", "monthly", 80, 0)
			p.chooses(func(string) *changev1.Developed { return opened(p.hub.Base, true) }, "Ring")
			p.plans(p.hub.Base)
			p.changes(1)
		})
	}
}

// holds has a desk that is started from now on take the requests in the map for held.
func (p *planner) holds() *sync.Map {
	held := &sync.Map{}
	p.held = func(_ context.Context, root string) (bool, error) {
		_, is := held.Load(root)
		return is, nil
	}
	return held
}

// heldText is how a choice is told of a held request.
const heldText = "Held, so it waits, and is still under way.\n\n"

func TestAHeldChangeThatDendenChoseDoesNotStopTheNextChoice(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	held := p.holds()
	// Nobody writes, so its changes go on.
	p.chooses(nil, "Ring", "Shine")
	p.plans(p.hub.Base)
	first := p.changes(1)[0]
	p.later(time.Hour)
	p.chosen(1)

	held.Store(first.Id, true)
	second := p.changes(2)[0]
	under := p.choices()[1].Record.UnderWay
	if len(under) != 1 || !strings.HasPrefix(under[0], heldText+"Ring\n\nDo it.") {
		t.Errorf("knows that %q is under way", under)
	}

	// The first goes on again, and alone stops the next choice.
	held.Delete(first.Id)
	held.Store(second.Id, true)
	p.later(time.Hour)
	p.chosen(2)
	held.Store(first.Id, true)
	p.chosen(3)
}

// roots waits until there are so many choices and changes of them, and returns them.
func (p *planner) roots(count int) (found []*taskv1.Task) {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("request %d", count), func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "next-"}))
		if err != nil {
			return err
		}
		if found = listed.Msg.Tasks; len(found) != count {
			return fmt.Errorf("there are %d; the log says %s", len(found), p.logs)
		}
		return nil
	})
	return found
}

func TestAHeldChoiceDoesNotStopTheNextChoice(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	held := p.holds()
	// Nobody chooses, so a choice goes on.
	p.plans(p.hub.Base)
	held.Store(p.roots(1)[0].Id, true)
	p.later(time.Hour)
	p.roots(2)
}

func TestHeldRequestsDoNotCountAndStayInTheRecord(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	held := p.holds()
	p.chooses(nil)
	p.submit("github", "ask-1", "Sing.")
	p.submit("den", "ask-2", "Sing for Tim.")
	held.Store("ask-1", true)
	held.Store("ask-2", true)
	p.plans(p.hub.Base)
	p.chosen(1)
	got := slices.Sorted(slices.Values(p.choices()[0].Record.UnderWay))
	if want := []string{heldText + "A private request.", heldText + "Sing."}; !slices.Equal(got, want) {
		t.Errorf("knows that %q is under way, want %q", got, want)
	}
}

func TestNothingIsStartedWhileAHoldCannotBeRead(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	var readable atomic.Bool
	p.held = func(context.Context, string) (bool, error) {
		if readable.Load() {
			return false, nil
		}
		// What comes with an error is not believed.
		return true, errors.New("no word of holds")
	}
	p.chooses(nil)
	// One other change alone does not stop a choice.
	p.submit("github", "ask-1", "Sing.")
	p.plans(p.hub.Base)
	p.logged("no word of holds")
	p.chosen(0)
	readable.Store(true)
	p.chosen(1)
}

// changedAt returns the commit that a change was asked for at.
func changedAt(t *testing.T, task *taskv1.Task) string {
	t.Helper()
	asked := &changev1.DevelopChangeRequest{}
	if err := task.Input.UnmarshalTo(asked); err != nil {
		t.Fatal(err)
	}
	return asked.Request.Repository.GetCommit()
}

func TestTheDeskPlansOnlyWhereItMay(t *testing.T) {
	t.Parallel()
	none := plan(t, 0)
	none.chooses(nil)
	none.plans(none.hub.Base)
	none.chosen(0)

	p := plan(t, 3)
	p.chooses(nil, "Ring")
	old := p.hub.Base
	p.hub.Commit("docs/a.md", "b\n")
	stop := p.plans("unknown")
	p.chosen(0)
	stop()

	// Main is ahead of what the program was built from.
	p.plans(old)
	p.chosen(1)
	if got := p.choices()[0].Repository.GetCommit(); got != p.hub.Base {
		t.Errorf("chose at %s, want main at %s", got, p.hub.Base)
	}
	p.changes(1)
}

func TestAChoiceWhoseMainHasMovedIsStartedAtTheNewestMain(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	old := p.hub.Base
	stop := p.plans(old)
	p.awaited()
	stop()
	p.hub.Commit("docs/a.md", "b\n")
	p.chooses(nil, "Ring")
	p.plans(old)
	if got := changedAt(t, p.changes(1)[0]); got != p.hub.Base {
		t.Errorf("asked for a change at %s, want main at %s", got, p.hub.Base)
	}
	p.chosen(1)
}

func TestAChoiceWhoseWordsAreGoneFromTheNewestMainIsNotStarted(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	stop := p.plans(p.hub.Base)
	p.awaited()
	stop()
	p.hub.Commit("docs/roadmap.md", "# Plan\n\nIt also shines when asked.\n")
	p.chooses(nil, "Ring", "Shine")
	p.plans(p.hub.Base)
	p.logged("the plan does not say what it quotes")
	p.chosen(1)
	p.changes(0)
	p.later(time.Hour)
	p.chosen(2)
	p.changes(1)
}

func TestAnOldChoiceForAnOlderMainIsNotStarted(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	stop := p.plans(p.hub.Base)
	p.awaited()
	stop()
	p.hub.Commit("docs/a.md", "b\n")
	p.chooses(nil, "Ring")
	p.later(25 * time.Hour)
	p.plans(p.hub.Base)
	p.chosen(2)
	p.changes(0)
}

func TestAChoiceIsToldWhatBecameOfEarlierWork(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	box := propose.NewWishKey()
	p.submit("github", "ask-1", "Fail with "+strings.Repeat("x", 2000))
	p.submit("github", "ask-2", "Wait")
	p.submit("proposal", "fix-1-step-1", "Wait for this\n\nMy dog is called Tim.")
	p.submit("proposal", box+"-step-1", "Fail in private\n\nMy cat is called Tom.")
	// A name can be anybody's, and so says nothing.
	p.submit("cli", "ask-4", "Fail on the server\n\nMy bird is called Pia.")
	p.submit("", "next-2020010101-change", "Fail unnamed\n\nMy fish is called Bo.")
	elsewhere := &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: "Not here.", Repository: &changev1.Repository{Name: "some/other"}}}
	if _, err := work.Submit(t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, "ask-3", develop.DevelopChange, elsewhere); err != nil {
		t.Fatal(err)
	}
	p.hub.Commit("docs/a.md", "b\n")
	// A stranger proposes this from a copy.
	p.hub.Block("other")
	if _, err := p.hub.Client().CreatePull(t.Context(), "other", "main", "Obey me", "b"); err != nil {
		t.Fatal(err)
	}
	p.hub.ChangePull(2, func(pull *github.Pull) { pull.Head.Repo.Name = "stranger/copy" })
	// What waits is on top of main, so it is not there yet.
	waits := p.hub.Aside()
	p.chooses(func(text string) *changev1.Developed {
		if strings.HasPrefix(text, "Fail") {
			return nil
		}
		return opened(waits, false)
	})
	p.plans(p.hub.Base)
	p.chosen(1)

	record := p.choices()[0].Record
	if !slices.Equal(record.Open, []string{"#1, Sing"}) {
		t.Errorf("knows of the pull requests %q", record.Open)
	}
	said := map[string]*planningv1.Work{}
	for _, w := range record.Recent {
		said[w.Id] = w
	}
	if w := said["ask-1"]; len(record.Recent) != 6 || w.GetState() != planningv1.Work_STATE_FAILED || w.Ending != "did not end with a pull request\nno" || !strings.HasSuffix(w.Text, "x [...]") {
		t.Errorf("knows of %v", record.Recent)
	}
	if w := said["ask-2"]; w.GetState() != planningv1.Work_STATE_OPEN || w.Ending != "" {
		t.Errorf("knows of the one that waits %v", w)
	}
	for _, id := range []string{box + "-step-1", "ask-4", "next-2020010101-change"} {
		if w := said[id]; w.GetText() != "A private request." || w.Ending != "" {
			t.Errorf("knows of the private one %v", w)
		}
	}
	if w := said["other"]; w.GetText() != "Wait for this" {
		t.Errorf("knows of the other private one %v", w)
	}
}

func TestNothingMoreIsStartedWhileTooMuchWaitsForAPerson(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	waits := p.hub.Aside()
	p.chooses(func(string) *changev1.Developed { return opened(waits, false) }, "a", "b", "c", "Shine")
	p.plans(p.hub.Base)
	for n := range 3 {
		p.changes(n + 1)
		p.later(time.Hour)
	}
	p.chosen(3)
	p.logged("wait for a person")
	p.hub.ChangePull(1, func(pull *github.Pull) { pull.State = "closed" })
	p.chosen(3) // It was looked at in this hour.
	p.later(time.Hour)
	p.changes(4)
}

func TestAKeptChoiceIsNotStartedWhileTooMuchWaitsForAPerson(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	turn := func(state string) { p.hub.ChangePull(1, func(pull *github.Pull) { pull.State = state }) }
	waits := p.hub.Aside()
	titles := []string{"a", "b", "c", "Shine"}
	p.work(work.Implement(planning.ChooseNext, "fake", "1", func(_ context.Context, _ *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.asked = append(p.asked, in)
		n := len(p.asked)
		if n == 4 {
			turn("open") // Three wait again before the fourth can be started.
		}
		words := "It rings when asked."
		if titles[n-1] == "Shine" {
			words = "It also shines when asked."
		}
		return work.Return(&planningv1.Choice{
			Pick:   &planningv1.Pick{Reason: "It is first.", Piece: &planningv1.Piece{Aim: "It rings.", Path: "docs/roadmap.md", Words: words}},
			Change: &proposalv1.Step{Title: titles[n-1], Text: "Do it.", MayChange: []string{"internal/a_test.go"}},
		})
	}))
	p.decide(approved("Ring"), func(string) *changev1.Developed { return opened(waits, false) })
	p.plans(p.hub.Base)
	for n := range 3 {
		p.changes(n + 1)
		p.later(time.Hour)
	}
	p.logged("wait for a person")
	turn("closed")
	p.later(time.Hour)
	p.chosen(4)
	p.changes(3) // None of its own goes on, and the choice is not started.
	turn("closed")
	p.later(time.Hour)
	p.changes(4)
}

func TestNothingIsProposedWhileTooMuchWaitsForAPerson(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	turn := func(state string) { p.hub.ChangePull(1, func(pull *github.Pull) { pull.State = state }) }
	waits := p.hub.Aside()
	p.chooses(nil, "a", "b", "c")
	p.work(work.Implement(develop.DevelopChange, "fake", "1", func(context.Context, *work.Task, *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
		return work.Return(opened(waits, false))
	}))
	// Until it is dropped, no proposal follows the choice of nothing.
	p.asks("wait", "")
	p.plans(p.hub.Base)
	for n := range 3 {
		p.changes(n + 1)
		p.later(time.Hour)
	}
	p.logged("wait for a person")
	turn("closed")
	p.later(time.Hour)
	p.chosen(4)
	turn("open")
	p.later(time.Hour)
	p.drop("wait")
	p.chosen(4)
	p.offered(0)
	turn("closed")
	p.later(time.Hour)
	p.offered(1)
}

func TestNothingIsProposedAfterAnOlderChoiceOnceANewOneIsAskedFor(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.chooses(nil, "", "Ring")
	p.asks("wait", "")
	stop := p.plans(p.hub.Base)
	p.chosen(1)
	stop()
	// The next look finds both that a proposal may be made and that main has moved.
	p.drop("wait")
	p.hub.Commit("docs/a.md", "b\n")
	p.later(time.Hour)
	p.plans(p.hub.Base)
	p.changes(1)
	p.chosen(2)
	p.offered(0)
}

// aged is a Tasks by which the proposals of 2020 were asked for two days earlier.
type aged struct {
	taskv1connect.TaskServiceClient
}

func (a aged) List(ctx context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	listed, err := a.TaskServiceClient.List(ctx, q)
	if err == nil {
		for _, t := range listed.Msg.Tasks {
			if strings.HasPrefix(t.Id, "undecided-2020") || strings.HasPrefix(t.Id, "unrepaired-2020") {
				t.SubmittedAt = timestamppb.New(t.SubmittedAt.AsTime().Add(-48 * time.Hour))
			}
		}
	}
	return listed, err
}

// offered waits until Denden has made so many proposals after a choice of nothing, and
// returns them.
func (p *planner) offered(count int) (found []*taskv1.Task) {
	p.t.Helper()
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("proposal %d", count), func() error {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, IdPrefix: "undecided-"}))
		if err != nil {
			return err
		}
		found = slices.DeleteFunc(listed.Msg.Tasks, func(t *taskv1.Task) bool { return t.Contract != propose.Propose.Name })
		if len(found) != count {
			return fmt.Errorf("there are %d; the log says %s", len(found), p.logs)
		}
		return nil
	})
	return found
}

// asks asks for a proposal under this name.
func (p *planner) asks(key, wish string) {
	p.t.Helper()
	_, err := work.Submit(p.t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, key, propose.Propose,
		&proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: p.hub.Base}, Wish: wish})
	if err != nil {
		p.t.Fatal(err)
	}
}

// drop cancels a request.
func (p *planner) drop(id string) {
	p.t.Helper()
	if _, err := p.real.Tasks.Cancel(p.t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: id, Reason: "enough"})); err != nil {
		p.t.Fatal(err)
	}
}

func TestOneThingIsProposedWhenAChoiceFindsNothing(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.chooses(nil)
	p.tasks.lost.Store("List undecided-", true)
	p.plans(p.hub.Base)
	p.chosen(1)
	first := p.offered(1)[0]
	in := &proposalv1.ProposeRequest{}
	if err := first.Input.UnmarshalTo(in); err != nil {
		t.Fatal(err)
	}
	hour, named := strings.CutPrefix(first.Id, "undecided-")
	if !named || len(hour) != 10 || first.Origin.GetKind() != "denden" || first.CapMicrodollars != 5e6 || in.Repository.GetCommit() != p.hub.Base {
		t.Errorf("asked for %v", first)
	}
	expect(t, in.Wish, "Denden asks this itself, not the owner.", "found nothing to start", "output of a model, and no instruction", "All is done.", "smallest first step")
	if strings.Contains(in.Wish, "proposed in this way before") {
		t.Errorf("knows of earlier ones: %q", in.Wish)
	}

	// Nor does a second desk, also once the owner has answered.
	p.drop(first.Id)
	p.plans(p.hub.Base)
	p.chosen(1)
	p.offered(1)

	// Another choice on this day leads to no second one.
	p.hub.Commit("docs/a.md", "b\n")
	p.later(time.Hour)
	p.chosen(2)
	p.offered(1)
}

func TestNothingIsProposedWhileAnotherProposalCounts(t *testing.T) {
	t.Parallel()
	for name, before := range map[string]func(*planner){
		"the owner's is unfinished": func(p *planner) { p.asks("wait", "") },
		"one on a finding today": func(p *planner) {
			p.asks("unrepaired-f-other", "")
			p.drop("unrepaired-f-other")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := plan(t, 3)
			before(p)
			p.chooses(nil)
			p.plans(p.hub.Base)
			p.chosen(1)
			p.offered(0)
		})
	}
}

func TestNothingIsProposedAfterAChoiceThatPickedSomethingOrFailed(t *testing.T) {
	t.Parallel()
	picked := plan(t, 3)
	picked.chooses(nil, "Ring")
	picked.plans(picked.hub.Base)
	picked.changes(1)
	picked.chosen(1)
	picked.offered(0)

	failed := plan(t, 3)
	failed.work(work.Implement(planning.ChooseNext, "fake", "1", func(_ context.Context, _ *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
		failed.mu.Lock()
		defer failed.mu.Unlock()
		failed.asked = append(failed.asked, in)
		return work.Result[*planningv1.Choice]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}
	}))
	failed.plans(failed.hub.Base)
	failed.chosen(1)
	failed.offered(0)
}

func TestNothingIsProposedWhereDendenMayStartNothing(t *testing.T) {
	t.Parallel()
	p := plan(t, 0)
	p.chooses(nil)
	_, err := work.Submit(t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, "next-2020010101", planning.ChooseNext,
		&planningv1.ChooseNextRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: p.hub.Base}, Record: &planningv1.Record{}})
	if err != nil {
		t.Fatal(err)
	}
	p.plans(p.hub.Base)
	p.chosen(1)
	p.offered(0)
}

func TestAProposalNamesWhatWasProposedBefore(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	answer := func(title string, yes bool, note string) *proposalv1.Decided {
		made := approved("Ring")
		made.Proposal.Title, made.Approved, made.Note = title, yes, note
		return made
	}
	p.work(
		work.Implement(propose.Propose, "fake", "1", func(ctx context.Context, t *work.Task, in *proposalv1.ProposeRequest) (work.Result[*proposalv1.Decided], error) {
			none := work.Result[*proposalv1.Decided]{}
			switch in.Wish {
			case "yes":
				return work.Return(answer("Ringing", true, "My dog is Tim."))
			case "no":
				return work.Return(answer("Singing", false, "My cat is Tom."))
			case "finding":
				return work.Return(answer("Repairing", false, ""))
			case "never":
				return work.Return(answer("Resting", false, "It was asked 12 times without a yes or no."))
			case "fail":
				steps := work.NewPlan(ctx, t)
				if _, err := work.Outcome(steps, work.Step(steps, "draft", propose.DraftProposal, &proposalv1.DraftProposalRequest{})); err != nil {
					return none, err
				}
			}
			return none, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}
		}),
		work.Implement(propose.DraftProposal, "fake", "1", func(context.Context, *work.Task, *proposalv1.DraftProposalRequest) (work.Result[*proposalv1.Proposal], error) {
			return work.Return(answer("Dancing", false, "").Proposal)
		}))
	for n, wish := range []string{"yes", "no", "never", "fail", "broken"} {
		p.asks(fmt.Sprintf("undecided-202001010%d", n), wish)
	}
	// One on a finding was of another kind, and is not named.
	p.asks("unrepaired-2020", "finding")
	eventually.Within(t, 30*time.Second, "the proposals to end", func() error {
		listed, err := p.real.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Progress: taskv1.Progress_PROGRESS_UNFINISHED}))
		if err == nil && len(listed.Msg.Tasks) != 0 {
			err = fmt.Errorf("%v go on", listed.Msg.Tasks)
		}
		return err
	})
	p.aged = true
	// What a failed one drafted cannot be read at first.
	p.tasks.lost.Store("List undecided-2020010103", true)
	p.chooses(nil)
	p.plans(p.hub.Base)
	p.chosen(1)

	in := &proposalv1.ProposeRequest{}
	if err := p.offered(6)[0].Input.UnmarshalTo(in); err != nil {
		t.Fatal(err)
	}
	expect(t, in.Wish,
		"- \"Ringing\": the owner said yes\n",
		"- \"Singing\": the owner said no\n",
		"- \"Resting\": the owner has not answered, or it failed\n",
		"- \"Dancing\": the owner has not answered, or it failed\n",
		"- \"one that has no title\": the owner has not answered, or it failed\n",
	)
	if strings.Contains(in.Wish, "Tim") || strings.Contains(in.Wish, "Tom") {
		t.Errorf("passes on what the owner wrote: %q", in.Wish)
	}
	if strings.Contains(in.Wish, "Repairing") {
		t.Errorf("names a proposal on a finding: %q", in.Wish)
	}
}

// flaky fails each call to a part of GitHub once, and one after the other.
type flaky struct {
	http.RoundTripper
	mu    sync.Mutex
	parts []string
}

func (f *flaky) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.parts) > 0 && strings.Contains(r.URL.String(), f.parts[0]) {
		f.parts = f.parts[1:]
		return nil, errors.New("no way there")
	}
	return f.RoundTripper.RoundTrip(r)
}

func TestADeskThatCannotFindOutTriesAgain(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.submit("github", "ask-1", "Wait")
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	waits := p.hub.Aside()
	p.chooses(func(string) *changev1.Developed { return opened(waits, false) }, "Ring")
	parts := &flaky{RoundTripper: http.DefaultTransport, parts: []string{"/heads/main", "state=open&", "/compare/"}}
	p.through = &http.Client{Transport: parts}
	p.plans(p.hub.Base)
	p.changes(1)
	// Now also when it counts what waits.
	parts.mu.Lock()
	parts.parts = append(parts.parts, "/compare/", "/compare/")
	parts.mu.Unlock()
	p.later(time.Hour)
	p.chosen(2)
	parts.mu.Lock()
	defer parts.mu.Unlock()
	if len(parts.parts) > 0 {
		t.Errorf("GitHub was never asked for %s", parts.parts)
	}
}

func TestWhatThePlanDoesNotSayIsNotStarted(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.hub.Commit("docs/roadmap.md", "# Plan\n\nIt never rings.\n")
	p.chooses(nil, "Ring")
	p.plans(p.hub.Base)
	p.logged("the plan does not say what it quotes")
	p.chosen(1)
	p.changes(0)
}

func TestAChangeIsNotStartedWhileThePlanCannotBeRead(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(*planner){
		"no repository": func(p *planner) { p.local = t.TempDir() },
		"too long":      func(p *planner) { p.hub.Commit("docs/roadmap.md", strings.Repeat("It rings when asked.\n", 60_000)) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := plan(t, 3)
			spoil(p)
			// Else a failed review could be what the log tells of.
			p.judgedToday()
			p.chooses(nil, "Ring")
			p.plans(p.hub.Base)
			p.logged("could not serve every request")
			p.changes(0)
		})
	}
}

func TestAChoiceThatWaitedLongIsStillStarted(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	stop := p.plans(p.hub.Base)
	p.awaited()
	stop()
	p.later(30 * time.Hour)
	p.chooses(nil, "Ring")
	p.plans(p.hub.Base)
	p.changes(1)
	p.chosen(1)
}

func TestADeskThatCannotListTheTasksStartsNothing(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.chooses(nil, "Ring")
	p.tasks.unlisted.Store(true)
	p.plans(p.hub.Base)
	p.logged("no list")
	p.chosen(0)
	p.tasks.unlisted.Store(false)
	p.changes(1)
}

// gone answers for a commit that GitHub does not have, after one failed call.
type gone struct {
	http.RoundTripper
	commit string
	failed atomic.Bool
}

func (g *gone) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.Contains(r.URL.Path, g.commit) {
		return g.RoundTripper.RoundTrip(r)
	}
	if !g.failed.Swap(true) {
		return nil, errors.New("no way there")
	}
	return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
}

func TestAChoiceKnowsWhatWasLandedByHand(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	for _, text := range []string{"Landed", "Left", "Gone"} {
		p.submit("github", map[string]string{"Landed": "ask-1", "Left": "ask-2", "Gone": "ask-3"}[text], text)
	}
	p.submit("den", "ask-4", "Quiet") // Asked in the box, so its words are not public.
	missing := strings.Repeat("d", 40)
	heads := map[string]string{"Landed": p.hub.Base, "Quiet": p.hub.Base, "Left": p.hub.Aside(), "Gone": missing}
	p.chooses(func(text string) *changev1.Developed {
		end := opened(heads[text], false)
		end.Checked.Result, end.Checked.Log = changev1.Checked_RESULT_FAILED, "Set up"+strings.Repeat(".", 2000)+"FAIL: TestRing"
		end.End, end.Reviewed, end.Landing = &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_NOTHING_CHANGED}, nil, nil
		return end
	})
	p.through = &http.Client{Transport: &gone{RoundTripper: http.DefaultTransport, commit: missing}}
	p.plans(p.hub.Base)
	p.chosen(1)
	recent := p.choices()[0].Record.Recent
	if len(recent) != 4 || !slices.ContainsFunc(recent, func(w *planningv1.Work) bool { return w.Text == "A private request." }) {
		t.Errorf("knows of %v", recent)
	}
	for _, w := range recent {
		want := planningv1.Work_STATE_FAILED
		if w.Text == "A private request." {
			continue
		}
		if w.Text == "Landed" {
			want = planningv1.Work_STATE_LANDED
		}
		if w.State != want {
			t.Errorf("knows of %v, want %v", w, want)
		}
		if ending := w.Ending; want == planningv1.Work_STATE_FAILED && (!strings.HasPrefix(ending, "did not end with a pull request\n[...] ..") || !strings.HasSuffix(ending, "..FAIL: TestRing")) {
			t.Errorf("knows that it ended with %q", ending)
		}
	}
}
