//go:build integration

package ask_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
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
// database's clock is moved by hand.
type planner struct {
	office
	daily int
	// looks counts how often the desk has looked.
	looks atomic.Int64
	// through is the way to GitHub, if it is not the usual one.
	through *http.Client
	// local is where the desk finds the repository, if it is not the usual place.
	local string
	mu    sync.Mutex
	// asked holds what each choice was asked with.
	asked []*planningv1.ChooseNextRequest
}

func plan(t *testing.T, daily int) *planner {
	t.Helper()
	p := &planner{office: open(t), daily: daily}
	p.hub = githubtest.New(t, map[string]string{
		"docs/a.md": "a\n", "docs/roadmap.md": "# Plan\n\nIt rings\nwhen asked.\n\nIt also shines when asked.\n",
	})
	return p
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
	hub.HTTP = cmp.Or(p.through, &http.Client{Transport: p.history()})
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
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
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

// history answers for single commits and for the commits of a range, which the fake
// GitHub does not, from its repository.
type history struct {
	next http.RoundTripper
	dir  string
}

func (p *planner) history() history {
	return history{next: http.DefaultTransport, dir: filepath.Join(p.hub.Repositories, githubtest.Name)}
}

func (h history) RoundTrip(r *http.Request) (*http.Response, error) {
	_, sha, one := strings.Cut(r.URL.Path, "/commits/")
	_, span, compared := strings.Cut(r.URL.Path, "/compare/")
	commit := func(id string, parents ...string) map[string]any {
		listed := []map[string]string{}
		for _, parent := range parents {
			listed = append(listed, map[string]string{"sha": parent})
		}
		return map[string]any{"sha": id, "parents": listed}
	}
	var answer any
	switch {
	case one:
		out, err := gitIn(r.Context(), h.dir, "rev-list", "--parents", "-n", "1", sha)
		if err != nil {
			return nil, err
		}
		ids := strings.Fields(out)
		answer = commit(ids[0], ids[1:]...)
	// A merge base is asked for with one commit to a page, and a range with a hundred.
	case compared && r.URL.Query().Get("per_page") == "100":
		base, head, _ := strings.Cut(span, "...")
		out, err := gitIn(r.Context(), h.dir, "rev-list", "--reverse", base+".."+head)
		page, pageErr := strconv.Atoi(r.URL.Query().Get("page"))
		if err := errors.Join(err, pageErr); err != nil {
			return nil, err
		}
		ids := strings.Fields(out)
		from := min((page-1)*100, len(ids))
		commits := []map[string]any{}
		for _, id := range ids[from:min(from+100, len(ids))] {
			commits = append(commits, commit(id))
		}
		answer = map[string]any{"total_commits": len(ids), "commits": commits}
	default:
		return h.next.RoundTrip(r)
	}
	body, err := json.Marshal(answer)
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, err
}

func gitIn(ctx context.Context, dir string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := command.Output()
	return strings.TrimSpace(string(out)), err
}

// land adds so many commits to main, which change no file, and returns them, the oldest
// first.
func (p *planner) land(count int) (landed []string) {
	p.t.Helper()
	git := func(args ...string) string {
		out, err := gitIn(p.t.Context(), p.history().dir, args...)
		if err != nil {
			p.t.Fatal(err)
		}
		return out
	}
	head := p.hub.Base
	for range count {
		head = git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit-tree", "-p", head, "-m", "landed", head+"^{tree}")
		landed = append(landed, head)
	}
	git("update-ref", "refs/heads/main", head)
	p.hub.Base = head
	return landed
}

// looked waits until the desk has looked again, a few times.
func (p *planner) looked() {
	p.t.Helper()
	looked := p.looks.Load()
	eventually.Within(p.t, 30*time.Second, "the desk to look again", func() error {
		if p.looks.Load() < looked+4 {
			return errors.New("not yet")
		}
		return nil
	})
}

// reviews waits until so many reviews of alignment were asked for, checks that no more
// follow, and returns them, the oldest first.
func (p *planner) reviews(count int) []*taskv1.Task {
	p.t.Helper()
	list := func() ([]*taskv1.Task, error) {
		listed, err := p.real.Tasks.List(p.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "upkeep-"}))
		if err != nil {
			return nil, err
		}
		slices.SortFunc(listed.Msg.Tasks, func(a, b *taskv1.Task) int { return strings.Compare(a.Id, b.Id) })
		return listed.Msg.Tasks, nil
	}
	eventually.Within(p.t, 30*time.Second, fmt.Sprintf("review %d", count), func() error {
		found, err := list()
		if err == nil && len(found) < count {
			err = fmt.Errorf("there are %d; the log says %s", len(found), p.logs)
		}
		return err
	})
	p.looked()
	found, err := list()
	if err != nil || len(found) != count {
		p.t.Fatalf("%d reviews were asked for, want %d: %v", len(found), count, err)
	}
	return found
}

// reviewed checks what a review was asked about.
func reviewed(t *testing.T, task *taskv1.Task, base, head string) {
	t.Helper()
	asked := &upkeepv1.ReviewAlignmentRequest{}
	if err := task.Input.UnmarshalTo(asked); err != nil {
		t.Fatal(err)
	}
	if asked.Repository != githubtest.Name || asked.Base != base || asked.Head != head {
		t.Errorf("asked about %v, want from %s to %s", asked, base, head)
	}
}

func TestTheDeskAsksOnceADayWhetherTheDesignStillHolds(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.work(work.Implement(upkeep.ReviewAlignment, "fake", "1", func(context.Context, *work.Task, *upkeepv1.ReviewAlignmentRequest) (work.Result[*upkeepv1.Alignment], error) {
		return work.Result[*upkeepv1.Alignment]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}
	}))
	root := p.hub.Base
	p.land(19)
	p.plans(root)
	p.reviews(0)
	first := p.land(1)[0]
	p.later(time.Hour)
	task := p.reviews(1)[0]
	reviewed(t, task, root, first)
	if !strings.HasPrefix(task.Id, "upkeep-") || task.CapMicrodollars != 3e6 || task.Origin.GetKind() != "denden" {
		t.Errorf("asked for %v", task)
	}

	// Enough, but not twice in a day.
	second := p.land(20)[19]
	p.later(time.Hour)
	p.reviews(1)
	p.later(23 * time.Hour)
	// The first one failed, and the next goes on from its head.
	reviewed(t, p.reviews(2)[1], first, second)

	// Too few since then, also a day later. A task is as old as the moved clock is ahead
	// of its submission, so that day has passed for the second one already.
	p.land(19)
	p.later(25 * time.Hour)
	p.reviews(2)
	third := p.land(1)[0]
	p.later(time.Hour)
	reviewed(t, p.reviews(3)[2], second, third)
}

func TestAReviewCoversNoMoreThanAHundredCommits(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	first := p.land(130)
	p.plans(p.hub.Base)
	reviewed(t, p.reviews(1)[0], first[29], first[129])
	// More than GitHub shows at once.
	then := p.land(150)
	p.later(25 * time.Hour)
	reviewed(t, p.reviews(2)[1], then[49], then[149])
}

func TestNoReviewIsStartedWhereDendenMayStartNothing(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		daily   int
		unknown bool
	}{"nothing in a day": {0, false}, "built from no commit": {1, true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := plan(t, test.daily)
			p.land(30)
			built := p.hub.Base
			if test.unknown {
				built = "unknown"
			}
			p.plans(built)
			p.reviews(0)
		})
	}
}

func TestAReviewIsTriedAgainAfterNothingCouldBeRead(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	root := p.hub.Base
	first := p.land(20)[19]
	// Planning asks for main before the review does, so it takes some of these.
	parts := &flaky{RoundTripper: p.history(), parts: []string{"/heads/main", "/heads/main", "/heads/main", "/commits/"}}
	p.through = &http.Client{Transport: parts}
	p.tasks.lost.Store("List upkeep-", true)
	p.plans(first)
	reviewed(t, p.reviews(1)[0], root, first)

	second := p.land(20)[19]
	parts.mu.Lock()
	parts.parts = append(parts.parts, "/compare/")
	parts.mu.Unlock()
	p.later(25 * time.Hour)
	reviewed(t, p.reviews(2)[1], first, second)
	parts.mu.Lock()
	defer parts.mu.Unlock()
	if len(parts.parts) > 0 {
		t.Errorf("GitHub was never asked for %s", parts.parts)
	}
}

func TestTheFirstReviewDoesNotGoBackAnewAfterAnError(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	root := p.hub.Base
	landed := p.land(30)
	// The head is read first, and this one late in the walk back from it.
	parts := &flaky{RoundTripper: p.history(), parts: []string{"/commits/" + landed[5]}}
	head := &counted{next: parts, suffix: "/commits/" + landed[29]}
	p.through = &http.Client{Transport: head}
	p.plans(p.hub.Base)
	reviewed(t, p.reviews(1)[0], root, landed[29])
	if got := head.count.Load(); got != 1 {
		t.Errorf("GitHub was asked for the head %d times, want once", got)
	}
}

func TestTheDeskStartsWhatWasChosenAndThenHasTheNextChosen(t *testing.T) {
	t.Parallel()
	p := plan(t, 3)
	p.chooses(func(string) *changev1.Developed { return opened(p.hub.Base, true) }, "Ring", "Shine")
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
		asked.Request.Repository.Commit != p.hub.Base || len(asked.Request.MayChange) != 1 || task.CapMicrodollars != 10e6 || task.Origin.GetKind() != "denden" {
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

func TestOnlySoManyChangesAreStartedInADay(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.chooses(func(string) *changev1.Developed { return opened(p.hub.Base, true) }, "Ring", "Shine")
	p.plans(p.hub.Base)
	p.changes(1)
	p.later(20 * time.Hour)
	p.chosen(1)
	p.later(5 * time.Hour)
	p.changes(2)
}

func TestOnlySoManyChoicesComeToNothingInADay(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.chooses(nil)
	for n := range 5 {
		p.hub.Commit("docs/a.md", strings.Repeat("b", n+2))
		stop := p.plans(p.hub.Base)
		p.chosen(min(n+1, 2))
		stop()
		p.later(time.Hour)
	}
}

func TestTheLastChoiceOfADayIsStillStarted(t *testing.T) {
	t.Parallel()
	p := plan(t, 1)
	p.chooses(func(string) *changev1.Developed { return opened(p.hub.Base, true) }, "", "Ring")
	for n := range 2 {
		p.hub.Commit("docs/a.md", strings.Repeat("b", n+2))
		stop := p.plans(p.hub.Base)
		p.chosen(n + 1)
		if n == 1 {
			p.changes(1)
		}
		stop()
		p.later(time.Hour)
	}
	p.hub.Commit("docs/a.md", "c\n")
	p.plans(p.hub.Base)
	p.chosen(2)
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
	parts := &flaky{RoundTripper: p.history(), parts: []string{"/heads/main", "state=open&", "/compare/"}}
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
	p.through = &http.Client{Transport: &gone{RoundTripper: p.history(), commit: missing}}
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
