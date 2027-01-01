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
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/upkeep"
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
			if _, err := work.Outcome(plan, work.Step(plan, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: head})); err != nil {
				return work.Result[*changev1.Developed]{}, err
			}
			// It ends as landed, so that the failed check is all that there is to find.
			return work.Return(opened(aside, true))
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

// fails has three requests of the last main fail, with the log "a".
func (p *planner) fails(round int) {
	p.t.Helper()
	for i := range 3 {
		p.submitAt(p.hub.Base, "github", fmt.Sprintf("ask-%d%d", round, i), "a")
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
	p.fails(1)
	stop := p.plans(p.hub.Base)
	for n := range 2 {
		p.changes(n + 1)
		p.ended()
		if n == 1 {
			// Before the failures, since Denden may ask as soon as they have ended.
			proposal("wait")
		}
		p.fails(n + 2)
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
	// It weighs the plan again on the same day only when main has moved.
	stop()
	cancel("wait")
	p.hub.Commit("docs/a.md", "steadier\n")
	// It asked about something else on this day.
	proposal("unrepaired-f-other")
	cancel("unrepaired-f-other")
	p.plans(p.hub.Base)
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
	for _, part := range []string{"What was found: GitHub's check failed on Test", "ing, in ask-", "too late", "-change is on main, and it was found again after it\nIt was asked for with these words:\nRepair "} {
		if !strings.Contains(in.Wish, part) {
			t.Errorf("asked with %q, want %q in it", in.Wish, part)
		}
	}

	cancel(first.Id)
	p.later(25 * time.Hour)
	asked(6, 2)
}

func TestAFindingIsGivenUpAlsoWhileThePlansRunOut(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	p.repairs(map[string]string{"a": failing("TestRing")}, true)
	p.fails(1)
	p.plans(p.hub.Base)
	for n := range 2 {
		p.changes(n + 1)
		p.ended()
		if n == 1 {
			p.used("claude-plan", "weekly", 60, 0)
		}
		p.fails(n + 2)
		p.later(time.Hour)
	}
	eventually.Within(t, 30*time.Second, "the owner to be asked", func() error {
		listed, err := p.real.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "unrepaired-"}))
		if err == nil && len(listed.Msg.Tasks) != 1 {
			err = fmt.Errorf("there are %v; the log says %s", listed.Msg.Tasks, p.logs)
		}
		return err
	})
	p.waited(1)
	p.chosen(2)
}

func TestAFindingIsLeftAloneWhileItsRepairWaits(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	p.hub.Block("topic")
	if _, err := p.hub.Client().CreatePull(t.Context(), "topic", "main", "Sing", "b"); err != nil {
		t.Fatal(err)
	}
	p.repairs(map[string]string{"a": failing("TestRing")}, false)
	p.fails(1)
	p.plans(p.hub.Base)
	p.changes(1)
	p.ended()
	p.later(time.Hour)
	p.chosen(2)
	record := p.choices()[1].Record
	if len(record.Findings) != 0 || record.Recent[0].State != planningv1.Work_STATE_OPEN {
		t.Errorf("knows of %v", record)
	}
	// That choice found nothing to start, and the owner drops what was then proposed.
	dropped := p.offered(1)[0]
	if _, err := p.real.Tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: dropped.Id, Reason: "enough"})); err != nil {
		t.Fatal(err)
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

// does has a worker do each change as its words say: "break" fails the check, "stop" leaves
// the change to somebody else, and "dear" and "cheap" report what it cost. Another choose
// the repair of what was left, once.
func (p *planner) does(aside, fix string) {
	p.work(
		work.Implement(planning.ChooseNext, "fake", "1", func(_ context.Context, _ *work.Task, in *planningv1.ChooseNextRequest) (work.Result[*planningv1.Choice], error) {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.asked = append(p.asked, in)
			left := slices.IndexFunc(in.Record.Findings, func(f *planningv1.Finding) bool { return strings.HasPrefix(f.What, "stopped: ") })
			if left < 0 || slices.ContainsFunc(in.Record.Recent, func(w *planningv1.Work) bool { return w.Finding != "" }) {
				return work.Return(&planningv1.Choice{Pick: &planningv1.Pick{Reason: "All is well."}})
			}
			return work.Return(&planningv1.Choice{
				Pick:   &planningv1.Pick{Reason: "It wastes work.", Piece: &planningv1.Piece{Aim: "It ends.", Finding: in.Record.Findings[left].Id}},
				Change: &proposalv1.Step{Title: "Repair", Text: "Do it."},
			})
		}),
		work.Implement(publish.CheckChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.CheckChangeRequest) (work.Result[*changev1.Checked], error) {
			return work.Return(&changev1.Checked{Head: in.Head, Result: changev1.Checked_RESULT_FAILED, Log: failing("TestRing")})
		}),
		work.Implement(develop.DevelopChange, "fake", "1", func(ctx context.Context, t *work.Task, in *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
			none, text := work.Result[*changev1.Developed]{}, in.Request.Text
			if strings.HasPrefix(text, "Repair") {
				return work.Return(opened(fix, true))
			}
			// Each attempt reports, or the cost of the request would not be known.
			for word, cost := range map[string]int64{"dear": 250_000, "cheap": 10_000} {
				if strings.Contains(text, word) {
					if err := t.ReportUsage(ctx, &taskv1.Usage{Microdollars: cost}); err != nil {
						return none, err
					}
				}
			}
			done := opened(aside, true)
			if strings.Contains(text, "break") {
				head := &changev1.Head{Repository: &changev1.Repository{Name: githubtest.Name, Commit: aside}, Base: text}
				plan := work.NewPlan(ctx, t)
				if _, err := work.Outcome(plan, work.Step(plan, "check", publish.CheckChange, &changev1.CheckChangeRequest{Head: head})); err != nil {
					return none, err
				}
			}
			if strings.Contains(text, "stop") {
				done.Checked.Result, done.Reviewed, done.Landing = changev1.Checked_RESULT_FAILED, nil, nil
				done.End = &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_ROUND_LIMIT}
			}
			return work.Return(done)
		}))
}

func TestAChoiceIsShownWhatWentWrongBecameDearerOrWasLeft(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	old, aside := p.hub.Base, p.hub.Aside()
	p.hub.Commit("docs/a.md", "steady\n")
	fix := p.hub.Base
	p.does(aside, fix)
	n := 0
	submit := func(base, origin string, count int, text string) {
		t.Helper()
		for range count {
			n++
			p.submitAt(base, origin, fmt.Sprintf("ask-%d", n), text)
		}
	}
	submit(old, "github", 5, "cheap")
	submit(old, "github", 3, "dear break")
	submit(old, "github", 5, "dear stop")
	// What is private takes part in nothing.
	submit(old, "den", 3, "dear break stop")
	p.ended()
	// Nor can GitHub say at first whether what was left began with the repair.
	p.through = &http.Client{Transport: &flaky{RoundTripper: http.DefaultTransport, parts: []string{"/compare/" + fix}}}
	p.plans(fix)
	p.changes(1)

	const (
		costs = "change.DevelopChange costs much more than before"
		ring  = "GitHub's check failed on TestRing"
		left  = "stopped: the last round that was allowed still failed the check"
	)
	// shown says which requests each finding of a choice has.
	shown := func(choice int) (order []string, requests map[string][]string) {
		requests = map[string][]string{}
		for _, f := range p.choices()[choice-1].Record.Findings {
			order = append(order, f.What)
			requests[f.What] = slices.Sorted(slices.Values(f.Requests))
		}
		return order, requests
	}
	named := func(numbers ...int) (names []string) {
		for _, number := range numbers {
			names = append(names, fmt.Sprintf("ask-%d", number))
		}
		slices.Sort(names)
		return names
	}
	order, requests := shown(1)
	if !slices.Equal(order, []string{costs, left, ring}) || !slices.Equal(requests[costs], named(6, 7, 8, 9, 10, 11, 12, 13)) ||
		!slices.Equal(requests[left], named(9, 10, 11, 12, 13)) || !slices.Equal(requests[ring], named(6, 7, 8)) {
		t.Errorf("shown %v with %v", order, requests)
	}

	p.later(time.Hour)
	p.chosen(2)
	if order, _ := shown(2); !slices.Equal(order, []string{costs, ring}) {
		t.Errorf("after the repair shown %v", order)
	}

	submit(fix, "github", 2, "dear stop")
	p.ended()
	p.later(25 * time.Hour)
	p.chosen(3)
	if order, _ := shown(3); !slices.Equal(order, []string{costs, ring}) {
		t.Errorf("after two requests with the repair shown %v", order)
	}

	submit(fix, "github", 1, "dear stop")
	p.ended()
	p.later(25 * time.Hour)
	p.chosen(4)
	// The private ones were asked as 14 to 16.
	if _, requests := shown(4); len(requests) != 3 || !slices.Equal(requests[left], named(17, 18, 19)) {
		t.Errorf("after three requests with the repair shown %v", requests)
	}
}

// judges has a worker answer each review as is given for its base, and fail any other.
func (p *planner) judges(answers map[string][]*upkeepv1.Answer) {
	p.work(work.Implement(upkeep.ReviewAlignment, "fake", "1", func(_ context.Context, _ *work.Task, in *upkeepv1.ReviewAlignmentRequest) (work.Result[*upkeepv1.Alignment], error) {
		given, ok := answers[in.Base]
		if !ok {
			return work.Result[*upkeepv1.Alignment]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}
		}
		return work.Return(&upkeepv1.Alignment{Answers: given})
	}))
}

// review asks for a review and waits until it has ended.
func (p *planner) review(name, repository, base, head string) {
	p.t.Helper()
	_, err := work.Submit(p.t.Context(), work.Client{Tasks: p.real.Tasks, CapMicrodollars: 1e6}, name, upkeep.ReviewAlignment,
		&upkeepv1.ReviewAlignmentRequest{Repository: repository, Base: base, Head: head})
	if err != nil {
		p.t.Fatal(err)
	}
	p.ended()
}

// answer is an answer of a review. One that finds nothing says no more.
func answer(question string, verdict upkeepv1.Answer_Verdict, evidence string) *upkeepv1.Answer {
	a := &upkeepv1.Answer{Question: question, Verdict: verdict}
	if evidence != "" {
		a.Evidence, a.File, a.Repair = evidence, "a.go", "Take it out."
	}
	return a
}

func TestWhatAReviewSaysBreaksTheIdeaIsAFindingForAWeek(t *testing.T) {
	t.Parallel()
	const breaks = upkeepv1.Answer_VERDICT_BREAKS_THE_IDEA
	p := plan(t, 9)
	p.chooses(nil)
	p.judges(map[string][]*upkeepv1.Answer{
		"one": {
			answer("It rings.", breaks, "It is mute."),
			answer("It is small.", upkeepv1.Answer_VERDICT_HOLDS, ""),
			answer("It shines.", upkeepv1.Answer_VERDICT_ONLY_MISSING, "It is dull."),
			answer("It is quick.", upkeepv1.Answer_VERDICT_CANNOT_TELL, ""),
		},
		"two":   {answer("It rings.", breaks, "It is still mute.")},
		"other": {answer("It is far.", breaks, "It is near.")},
	})
	p.review("upkeep-2026010101", githubtest.Name, "one", p.hub.Base)
	p.review("upkeep-2026010102", githubtest.Name, "two", p.hub.Base)
	p.review("upkeep-2026010103", "davecarr1024/other", "other", p.hub.Base)
	p.review("upkeep-2026010104", githubtest.Name, "failed", p.hub.Base)
	p.plans(p.hub.Base)

	found := p.found(1)
	if len(found) != 1 || found[0].What != "The design no longer holds: It rings." ||
		!slices.Equal(found[0].Requests, []string{"upkeep-2026010102", "upkeep-2026010101"}) ||
		found[0].Latest != "A model judged this from a part of the files, so a repair looks first whether it is true.\n"+
			"It is still mute.\nFile: a.go\nThe smallest repair: Take it out." {
		t.Fatalf("found %v", found)
	}
	p.later(6 * 24 * time.Hour)
	if found := p.found(2); len(found) != 1 {
		t.Errorf("found after six days %v", found)
	}
	p.later(25 * time.Hour)
	if found := p.found(3); len(found) != 0 {
		t.Errorf("found after a week %v", found)
	}
}

func TestARepairEndsWhatAReviewSaidUntilALaterHeadIsSaidToBreakItToo(t *testing.T) {
	t.Parallel()
	p := plan(t, 9)
	old := p.hub.Base
	p.repairs(nil, true)
	fix := p.hub.Base
	p.judges(map[string][]*upkeepv1.Answer{"one": {answer("It rings.", upkeepv1.Answer_VERDICT_BREAKS_THE_IDEA, "It is mute.")}})
	p.review("upkeep-2026010101", githubtest.Name, "one", old)
	// GitHub cannot say at first whether the head that was judged has the repair.
	p.through = &http.Client{Transport: &flaky{RoundTripper: http.DefaultTransport, parts: []string{"/compare/" + fix + "..."}}}
	p.plans(fix)
	p.changes(1)
	p.ended()

	// The repair counts also when it is older than the recent work.
	for n := range 26 {
		p.submitAt(fix, "den", fmt.Sprintf("ask-%d", n+100), "quiet")
	}
	p.ended()
	p.later(time.Hour)
	if found := p.found(2); len(found) != 0 {
		t.Errorf("found after the repair %v", found)
	}

	p.review("upkeep-2026010102", githubtest.Name, "one", fix)
	p.later(25 * time.Hour)
	if found := p.found(3); len(found) != 1 || !slices.Equal(found[0].Requests, []string{"upkeep-2026010102"}) {
		t.Errorf("found once it was said again %v", found)
	}
	repairs := 0
	for _, w := range p.choices()[2].Record.Recent {
		if w.Finding != "" {
			repairs++
		}
	}
	if repairs != 1 {
		t.Errorf("knows of %d repairs", repairs)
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
