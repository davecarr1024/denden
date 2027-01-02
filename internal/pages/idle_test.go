package pages_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	denden "github.com/davecarr1024/denden"
	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// idleWorld is a scheduler that also has choices of next work and the changes
// that came of them, or cannot list them.
type idleWorld struct {
	recorded
	chosen []*taskv1.Task
	broken bool
}

func (w idleWorld) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.IdPrefix != "next-" {
		return w.recorded.List(ctx, r)
	}
	if w.broken {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return connect.NewResponse(&taskv1.ListResponse{ReadAt: timestamppb.New(noon), Tasks: w.chosen}), nil
}

// planReadings are the readings of the plans, or none that can be read.
type planReadings struct {
	planv1connect.PlanServiceClient
	readings []*planv1.Reading
	broken   bool
}

func (p planReadings) ListReadings(context.Context, *connect.Request[planv1.ListReadingsRequest]) (*connect.Response[planv1.ListReadingsResponse], error) {
	if p.broken {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return connect.NewResponse(&planv1.ListReadingsResponse{ReadAt: timestamppb.New(noon), Readings: p.readings}), nil
}

// endedWith is a request for a change that ended so long before noon.
func endedWith(t *testing.T, id string, ago time.Duration, text string, end *changev1.Developed) *taskv1.Task {
	t.Helper()
	made := done(id, ago)
	made.Contract = develop.DevelopChange.Name
	made.Input = packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: text}})
	made.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, end)}}
	return made
}

// madeChoice is a choice of next work that succeeded so long before noon.
func madeChoice(t *testing.T, id string, ago time.Duration, picked bool, open ...string) *taskv1.Task {
	t.Helper()
	choice := &planningv1.Choice{}
	if picked {
		choice.Change = &proposalv1.Step{Title: "Next"}
	}
	return &taskv1.Task{
		Id: id, Contract: planning.ChooseNext.Name, State: taskv1.State_STATE_SUCCEEDED,
		SubmittedAt: timestamppb.New(noon.Add(-ago)),
		Input:       packed(t, &planningv1.ChooseNextRequest{Record: &planningv1.Record{Open: open}}),
		Outcome:     &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, choice)}},
	}
}

// madeChange is a change that Denden started so long before noon. With a number,
// it was left for a person in that pull request.
func madeChange(t *testing.T, id string, ago time.Duration, number int32) *taskv1.Task {
	t.Helper()
	made := endedWith(t, id, 0, "Chosen", &changev1.Developed{})
	if number != 0 {
		made = endedWith(t, id, 0, "Chosen", &changev1.Developed{End: &changev1.Developed_PullRequest{
			PullRequest: &changev1.PullRequest{Number: number},
		}})
	}
	made.SubmittedAt = timestamppb.New(noon.Add(-ago))
	return made
}

// idleSays is what the world says to whoever has this login.
func idleSays(t *testing.T, api pages.API, login string) string {
	t.Helper()
	handler := pages.Handler(api, "denden", "", (&servertest.Logs{}).Logger())
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/world", http.NoBody), httptest.NewRecorder()
	if login != "" {
		handler = authority.Entrance(authority.Only([]string{"ann"}))(handler)
		request.Header.Set("Tailscale-User-Login", login)
	}
	handler.ServeHTTP(answer, request)
	if answer.Code != http.StatusOK || strings.Contains(answer.Body.String(), "secret") {
		t.Fatalf("the world = %d:\n%s", answer.Code, answer.Body)
	}
	return answer.Body.String()
}

func says(t *testing.T, name, body string, want, not []string) {
	t.Helper()
	for _, part := range want {
		if !strings.Contains(body, part) {
			t.Errorf("%s: want %q:\n%s", name, part, body)
		}
	}
	for _, part := range not {
		if strings.Contains(body, part) {
			t.Errorf("%s: do not want %q:\n%s", name, part, body)
		}
	}
}

const (
	nothingOpen = "No request is open."
	beginWork   = "To begin work, send a request from the box at the top of the page."
)

func TestAnIdleWorldSaysWhatEndedLastAndWhyNothingFollows(t *testing.T) {
	t.Parallel()
	landed := &changev1.Developed{Landing: &changev1.Landing{Commit: strings.Repeat("a", 40)}}
	last := endedWith(t, "job", 3*time.Hour, "Add a map", landed)
	upkept := done("kept", time.Hour)
	upkept.Contract = project.ReconcileDocuments.Name
	world := &clocked{}
	world.set(noon, endedWith(t, "old", 5*time.Hour, "Older work", landed), last, upkept)
	api := around(idleWorld{recorded: recorded{clocked: world}})

	says(t, "idle", idleSays(t, api, ""), []string{
		`Last ended, 3 h 0 min ago: <a href="/task?id=job">Add a map</a>: landed as aaaaaaaaaaaa`,
		nothingOpen,
		// A program built from no commit has no box to point at.
	}, []string{"Denden is stopped", beginWork})
	api.Stopping = func(context.Context) (bool, time.Time, error) { return false, time.Time{}, nil }
	says(t, "working", idleSays(t, api, ""), []string{nothingOpen}, []string{"Denden is stopped"})

	api.Stopping = func(context.Context) (bool, time.Time, error) { return true, noon.Add(-time.Hour), nil }
	says(t, "stopped", idleSays(t, api, ""),
		[]string{`<a href="/stop">Denden is stopped</a>, since <time datetime="2026-12-27T11:00:00Z">`}, []string{nothingOpen})

	api.Stopping = func(context.Context) (bool, time.Time, error) { return false, time.Time{}, errors.New("secret detail") }
	says(t, "unread", idleSays(t, api, ""),
		[]string{"Whether Denden is stopped cannot be read.", "Add a map"}, []string{nothingOpen, "is used up"})

	// A reader is not shown the title.
	api.Stopping = nil
	api.Tasks = authority.ReadTasks{TaskServiceClient: api.Tasks}
	says(t, "a reader", idleSays(t, api, "eve"), []string{`<a href="/task?id=job">…</a>`, nothingOpen}, []string{"Add a map"})

	// One whose end is not recorded may have ended last.
	world.set(noon, last, &taskv1.Task{Id: "gone", State: taskv1.State_STATE_CANCELLED})
	says(t, "undated", idleSays(t, around(idleWorld{recorded: recorded{clocked: world}}), ""),
		[]string{nothingOpen}, []string{"Last ended"})

	world.set(noon)
	says(t, "no records", idleSays(t, around(idleWorld{recorded: recorded{clocked: world}}), ""),
		[]string{nothingOpen}, []string{"Last ended"})

	world.set(noon, running("job"))
	says(t, "running", idleSays(t, around(idleWorld{recorded: recorded{clocked: world}}), ""), nil,
		[]string{nothingOpen, beginWork, "of its own"})
}

func TestAnIdleWorldSaysThatAPlanOfTheWritersIsUsedUp(t *testing.T) {
	t.Parallel()
	reading := func(plan string, used int32, resets, age time.Duration) *planv1.Reading {
		return &planv1.Reading{Plan: plan, StopPercent: 80, ReadAt: timestamppb.New(noon.Add(-age)), Windows: []*planv1.Window{
			{Name: "5-hour", UsedPercent: 1, ResetsAt: timestamppb.New(noon.Add(time.Hour))},
			{Name: "weekly", UsedPercent: used, ResetsAt: timestamppb.New(noon.Add(resets))},
		}}
	}
	claude := reading("claude-plan", 90, 50*time.Hour, 0)
	const claudeSaid = "claude-plan is used up: its weekly window resets in 2 d 2 h."
	for name, test := range map[string]struct {
		readings []*planv1.Reading
		want     string
		short    bool
	}{
		"the only one":          {[]*planv1.Reading{claude}, claudeSaid, true},
		"the other has room":    {[]*planv1.Reading{claude, reading("codex-plan", 10, time.Hour, 0)}, nothingOpen, false},
		"the other resets soon": {[]*planv1.Reading{claude, reading("codex-plan", 90, 3*time.Hour, 0)}, "codex-plan is used up: its weekly window resets in 3 h 0 min.", true},
		"the other resets late": {[]*planv1.Reading{claude, reading("codex-plan", 90, 60*time.Hour, 0)}, claudeSaid, true},
		// The writers are not said to be used up, but its own work waits.
		"only the other": {[]*planv1.Reading{reading("codex-plan", 90, time.Hour, 0)}, nothingOpen, true},
		"an old reading": {[]*planv1.Reading{reading("claude-plan", 90, 50*time.Hour, 24*time.Hour)}, nothingOpen, true},
	} {
		world := &clocked{}
		world.set(noon)
		api := around(idleWorld{recorded: recorded{clocked: world}})
		api.Plans = planReadings{readings: test.readings}
		// No other choice is promised while a plan is used up or its own work waits.
		const (
			again = "It may choose again within the hour"
			waits = "Its own work waits because the model plans are heading to run out."
		)
		want, not := []string{test.want, again}, []string{waits}
		switch {
		case test.want != nothingOpen:
			want, not = []string{test.want, "of its own"}, []string{again, waits}
		case test.short:
			want, not = []string{test.want, waits}, []string{again}
		}
		says(t, name, idleSays(t, api, ""), want, not)
	}
	world := &clocked{}
	world.set(noon)
	api := around(idleWorld{recorded: recorded{clocked: world}})
	api.Plans = planReadings{broken: true}
	says(t, "unread", idleSays(t, api, ""), []string{"of its own"}, []string{nothingOpen, "is used up"})
}

func TestAnIdleWorldSaysThatItsOwnWorkWaitsForThePlans(t *testing.T) {
	t.Parallel()
	// Six days before its reset, 70 of 80 percent is heading to run out.
	reading := func(plan string, used int32, age time.Duration) *planv1.Reading {
		return &planv1.Reading{Plan: plan, StopPercent: 80, ReadAt: timestamppb.New(noon.Add(-age)), Windows: []*planv1.Window{
			{Name: "weekly", UsedPercent: used, ResetsAt: timestamppb.New(noon.Add(6 * 24 * time.Hour))},
		}}
	}
	const (
		waits  = "Its own work waits because the model plans are heading to run out. A request still starts."
		again  = "It may choose again within the hour"
		nextAt = "It may start the next one after"
	)
	short := []*planv1.Reading{reading("claude-plan", 70, 0), reading("codex-plan", 70, 0)}
	var started, told []*taskv1.Task
	for i := range approval.Daily(denden.Project) {
		started = append(started, madeChange(t, fmt.Sprintf("next-%d-change", i), time.Hour, 0))
	}
	var open []string
	for number := range int32(3) {
		told = append(told, madeChange(t, fmt.Sprintf("next-%d-change", number), 72*time.Hour, number+1))
		open = append(open, fmt.Sprintf("#%d, Chosen", number+1))
	}
	told = append(told, madeChoice(t, "next-1", 48*time.Hour, true, open...))
	for name, test := range map[string]struct {
		readings         []*planv1.Reading
		chosen           []*taskv1.Task
		stopped, waiting bool
	}{
		"all short":             {readings: short, waiting: true},
		"all short, at a limit": {readings: short, chosen: started, waiting: true},
		"one has room":          {readings: []*planv1.Reading{short[0], reading("codex-plan", 10, 0)}},
		"an old one has room":   {readings: []*planv1.Reading{short[0], reading("codex-plan", 70, 24*time.Hour)}},
		"stopped":               {readings: short, stopped: true},
		"a plan is used up":     {readings: []*planv1.Reading{reading("claude-plan", 90, 0)}},
		"changes wait":          {readings: short, chosen: told},
	} {
		world := &clocked{}
		world.set(noon)
		api := around(idleWorld{recorded: recorded{clocked: world}, chosen: test.chosen})
		api.Plans = planReadings{readings: test.readings}
		if test.stopped {
			api.Stopping = func(context.Context) (bool, time.Time, error) { return true, noon, nil }
		}
		want, not := []string{"of its own"}, []string{waits}
		if test.waiting {
			want, not = []string{"of its own", waits}, []string{again, nextAt}
		}
		says(t, name, idleSays(t, api, ""), want, not)
	}
}

// heldRecords are the records by which it is told what holds Denden back.
type heldRecords struct {
	taskv1connect.TaskServiceClient
	chosen, unfinished []*taskv1.Task
	broken             bool
}

func (r heldRecords) List(_ context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.broken {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	tasks := r.unfinished
	if q.Msg.IdPrefix == "next-" {
		tasks = r.chosen
	}
	return connect.NewResponse(&taskv1.ListResponse{ReadAt: timestamppb.New(noon), Tasks: tasks}), nil
}

func TestTheRecordsSayWhatHoldsDendenBack(t *testing.T) {
	t.Parallel()
	change := func(id string) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: develop.DevelopChange.Name}
	}
	// Six days before its reset, 70 of 80 percent is heading to run out.
	short := []*planv1.Reading{{
		Plan: "claude-plan", StopPercent: 80, ReadAt: timestamppb.New(noon),
		Windows: []*planv1.Window{{Name: "weekly", UsedPercent: 70, ResetsAt: timestamppb.New(noon.Add(6 * 24 * time.Hour))}},
	}}
	choosing := &taskv1.Task{Id: "next-9", Contract: planning.ChooseNext.Name}
	failed := madeChoice(t, "next-1", time.Hour, false)
	failed.State = taskv1.State_STATE_FAILED
	for name, test := range map[string]struct {
		readings           []*planv1.Reading
		chosen, unfinished []*taskv1.Task
		held               string // The request that is held.
		want               plans.Held
	}{
		"nothing":          {},
		"a plan":           {readings: short, want: plans.HeldByPlan},
		"a choice goes on": {unfinished: []*taskv1.Task{choosing}, want: plans.HeldByWork},
		"its own change":   {unfinished: []*taskv1.Task{change("next-9-change")}, want: plans.HeldByWork},
		"its own, held":    {unfinished: []*taskv1.Task{change("next-9-change")}, held: "next-9-change"},
		"others' changes":  {unfinished: []*taskv1.Task{change("ask-1"), change("ask-2")}, want: plans.HeldByWork},
		"no change":        {unfinished: []*taskv1.Task{{Id: "a"}, {Id: "b"}}},
		// The name says the hour of a choice, whenever it was stored.
		"this hour":         {chosen: []*taskv1.Task{madeChoice(t, "next-2026122712", time.Minute, true)}, want: plans.HeldByHour},
		"the hour before":   {chosen: []*taskv1.Task{madeChoice(t, "next-2026122711", 0, true)}},
		"nothing to choose": {chosen: []*taskv1.Task{madeChoice(t, "next-1", time.Hour, false)}, want: plans.HeldByNothing},
		"a kept choice":     {chosen: []*taskv1.Task{madeChoice(t, "next-1", time.Hour, true)}},
		"a failed choice":   {chosen: []*taskv1.Task{failed}},
	} {
		api := pages.API{
			Tasks: heldRecords{chosen: test.chosen, unfinished: test.unfinished},
			Plans: planReadings{readings: test.readings},
			Holdings: func(context.Context) (map[string][]scheduler.Holding, error) {
				return map[string][]scheduler.Holding{test.held: {{Number: 1}}}, nil
			},
		}
		if got, err := pages.HeldBack(t.Context(), api); err != nil || got != test.want {
			t.Errorf("%s: held by %q, %v, want %q", name, got, err, test.want)
		}
	}

	api := pages.API{Tasks: heldRecords{broken: true}, Plans: planReadings{readings: short}}
	if got, err := pages.HeldBack(t.Context(), api); err == nil || got != "" {
		t.Errorf("with no list, held by %q, %v", got, err)
	}
	// While Denden is stopped, no limit of its planning holds it back.
	api.Stopping = func(context.Context) (bool, time.Time, error) { return true, noon, nil }
	if got, err := pages.HeldBack(t.Context(), api); err != nil || got != "" {
		t.Errorf("stopped, held by %q, %v", got, err)
	}
}

func TestAnIdleWorldSaysWhatDendenChose(t *testing.T) {
	t.Parallel()
	daily := approval.Daily(denden.Project)
	if daily < 2 {
		t.Fatalf("the cases are for at least 2 changes a day, and the project allows %d", daily)
	}
	const (
		again  = "It may choose again within the hour when something new is on main."
		waits  = "At its last choice, 3 of its changes waited for a person."
		left   = "3 of its changes were left for a person."
		nextAt = `It may start the next one after <time datetime="`
	)
	failed := madeChoice(t, "next-1", time.Hour, false)
	failed.State = taskv1.State_STATE_FAILED
	ready := madeChoice(t, "next-1", time.Hour, false)
	ready.State = taskv1.State_STATE_READY
	unread := madeChoice(t, "next-1", time.Hour, false)
	unread.Outcome = nil
	// The change 9 was still under way at this choice, and left for a person since.
	beside := madeChoice(t, "next-1", 48*time.Hour, true)
	beside.Input = packed(t, &planningv1.ChooseNextRequest{Record: &planningv1.Record{
		Open: []string{"#7, Chosen", "#8, Chosen"}, UnderWay: []string{"Held, so it waits, and is still under way.\n\nChosen"},
	}})
	// Without its request, it cannot be found among those that were under way.
	unasked := madeChange(t, "next-c-change", 50*time.Hour, 9)
	unasked.Input = nil
	// One more change left the day already. The number of the setting holds nothing back.
	started := []*taskv1.Task{madeChange(t, "next-a-change", 23*time.Hour, 0), madeChange(t, "next-b-change", 25*time.Hour, 0)}
	for i := 1; i < daily; i++ {
		started = append(started, madeChange(t, fmt.Sprintf("next-%d-change", i), time.Hour, 0))
	}
	for name, test := range map[string]struct {
		chosen []*taskv1.Task
		want   []string
	}{
		"no choice": {nil, []string{"Denden started 0 changes of its own in the last 24 hours. No choice of its own is recorded.", again}},
		"picked nothing": {
			[]*taskv1.Task{madeChoice(t, "next-1", 2*time.Hour, false), madeChoice(t, "next-0", 30*time.Hour, true)},
			[]string{"Its last choice, 2 h 0 min ago, found nothing to do.", again},
		},
		"picked": {
			[]*taskv1.Task{madeChoice(t, "next-1", time.Hour, true), madeChange(t, "next-1-change", time.Hour, 0)},
			[]string{"Denden started 1 change of its own", "Its last choice, 1 h 0 min ago, picked something.", again},
		},
		"failed":    {[]*taskv1.Task{failed}, []string{"ago, ended without picking anything."}},
		"not ended": {[]*taskv1.Task{ready}, []string{"ago, has not ended."}},
		"unread":    {[]*taskv1.Task{unread}, []string{"Its last choice was 1 h 0 min ago."}},
		"as many changes as a day has": {
			started,
			[]string{fmt.Sprintf("Denden started %d changes", daily), again},
		},
		"three wait": {
			[]*taskv1.Task{
				madeChoice(t, "next-1", 48*time.Hour, true, "#7, Chosen"),
				madeChange(t, "next-old-change", 72*time.Hour, 7), madeChange(t, "next-closed-change", 72*time.Hour, 70),
				madeChange(t, "next-a-change", 30*time.Hour, 8), madeChange(t, "next-b-change", 30*time.Hour, 9),
			},
			// The last choice was told of only one of them.
			[]string{left + "</p>"},
		},
		"told that three wait": {
			[]*taskv1.Task{
				madeChoice(t, "next-1", 48*time.Hour, true, "#7, Chosen", "#8, Chosen", "#9, Chosen"),
				madeChange(t, "next-a-change", 72*time.Hour, 7),
				madeChange(t, "next-b-change", 72*time.Hour, 8), madeChange(t, "next-c-change", 72*time.Hour, 9),
			},
			[]string{waits + "</p>"},
		},
		"one of three was under way at the last choice": {
			[]*taskv1.Task{
				beside, madeChange(t, "next-a-change", 72*time.Hour, 7),
				madeChange(t, "next-b-change", 72*time.Hour, 8), madeChange(t, "next-c-change", 50*time.Hour, 9),
			},
			[]string{left + "</p>"},
		},
		"one of three has no request to be found by": {
			[]*taskv1.Task{
				beside, madeChange(t, "next-a-change", 72*time.Hour, 7),
				madeChange(t, "next-b-change", 72*time.Hour, 8), unasked,
			},
			[]string{again},
		},
		"two wait": {
			[]*taskv1.Task{
				madeChoice(t, "next-1", 48*time.Hour, true), madeChange(t, "next-old-change", 72*time.Hour, 7),
				madeChange(t, "next-a-change", 30*time.Hour, 8), madeChange(t, "next-b-change", 30*time.Hour, 9),
			},
			[]string{again},
		},
	} {
		world := &clocked{}
		world.set(noon)
		says(t, name, idleSays(t, around(idleWorld{recorded: recorded{clocked: world}, chosen: test.chosen}), ""), test.want, nil)
	}
	world := &clocked{}
	world.set(noon)
	says(t, "choices that cannot be read", idleSays(t, around(idleWorld{recorded: recorded{clocked: world}, broken: true}), ""),
		[]string{nothingOpen}, []string{"of its own"})

	// Nothing is promised while Denden is stopped, or may be.
	api := around(idleWorld{recorded: recorded{clocked: world}})
	for name, stop := range map[string]error{"stopped": nil, "stop unread": errors.New("secret detail")} {
		api.Stopping = func(context.Context) (bool, time.Time, error) { return true, noon, stop }
		says(t, name, idleSays(t, api, ""), []string{"of its own"}, []string{again, nextAt})
	}

	// A reader cannot tell whether older changes still wait, and three may.
	for changes, want := range map[int32]bool{2: true, 3: false} {
		chosen := []*taskv1.Task{madeChoice(t, "next-1", 48*time.Hour, true, "#1, Chosen")}
		for number := range changes {
			chosen = append(chosen, madeChange(t, fmt.Sprintf("next-%d-change", number), 72*time.Hour, number+1))
		}
		api := around(idleWorld{recorded: recorded{clocked: world}, chosen: chosen})
		api.Tasks = authority.ReadTasks{TaskServiceClient: api.Tasks}
		body := idleSays(t, api, "eve")
		says(t, "a reader", body, []string{"of its own"}, []string{waits, left, nextAt})
		if strings.Contains(body, again) != want {
			t.Errorf("a reader with %d changes left, promised another choice = %t:\n%s", changes, !want, body)
		}
	}
}
