package pages_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// over adds a request that was asked and ended so long before noon.
func (h *holding) over(id string, asked, ended time.Duration, attempts ...*taskv1.Attempt) {
	h.tasks = append(h.tasks, &taskv1.Task{
		Id: id, Contract: develop.WriteChange.Name, State: taskv1.State_STATE_SUCCEEDED,
		SubmittedAt: timestamppb.New(noon.Add(-asked)), Attempts: attempts,
	})
	h.history = append(h.history, &taskv1.Transition{Task: id, To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon.Add(-ended))})
}

// since adds a write task, or a question, that has been ready for so long.
func (h *holding) since(id string, d time.Duration, human bool) {
	h.ready(&taskv1.Task{Id: id, Contract: develop.WriteChange.Name, Human: human, SubmittedAt: timestamppb.New(noon.Add(-d))}, int(d.Minutes()))
}

// shifting is a scheduler that reads so long after noon, lists more than it
// should, and may not list what ended.
type shifting struct {
	holding
	later  *time.Duration
	extra  *taskv1.Task
	broken bool
}

func (s shifting) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if s.broken && r.Msg.Progress == taskv1.Progress_PROGRESS_ENDED && r.Msg.Limit > 1 {
		return nil, errHolding
	}
	response, err := s.holding.List(ctx, r)
	if err == nil && s.later != nil {
		response.Msg.ReadAt = timestamppb.New(noon.Add(*s.later))
	}
	if err == nil && s.extra != nil && r.Msg.Progress != taskv1.Progress_PROGRESS_UNSPECIFIED {
		response.Msg.Tasks = append(response.Msg.Tasks, s.extra)
	}
	return response, err
}

// planned has one reading of the writers' plan. With calls, it gives it only
// once, to the table of the plans, and then fails.
type planned struct {
	planv1connect.PlanServiceClient
	resets bool
	calls  *int
}

func (p planned) ListReadings(context.Context, *connect.Request[planv1.ListReadingsRequest]) (*connect.Response[planv1.ListReadingsResponse], error) {
	window := &planv1.Window{Name: "weekly", UsedPercent: 10}
	if p.resets {
		window.ResetsAt = timestamppb.New(noon.Add(time.Hour))
	}
	response := &planv1.ListReadingsResponse{ReadAt: timestamppb.New(noon), Readings: []*planv1.Reading{
		{Plan: "codex-plan"},
		{Plan: "claude-plan", ReadAt: timestamppb.New(noon), StopPercent: 80, Windows: []*planv1.Window{window}},
	}}
	if p.calls != nil {
		if *p.calls++; *p.calls > 1 {
			return nil, errHolding
		}
	}
	return connect.NewResponse(response), nil
}

// bootstrapOf is a server whose Bootstrap can be read for its section.
func bootstrapOf(t *testing.T, api pages.API) func() string {
	t.Helper()
	handler := pages.Handler(api, "denden", "", (&servertest.Logs{}).Logger())
	return func() string {
		t.Helper()
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bootstrap", nil))
		_, after, _ := strings.Cut(answer.Body.String(), `<section id="pace"`)
		section, _, _ := strings.Cut(after, "</section>")
		if answer.Code != http.StatusOK || strings.Contains(section, "secret") {
			t.Fatalf("status = %d, want the page and no detail:\n%s", answer.Code, answer.Body)
		}
		return section
	}
}

const partial = "Not all of the last 24 hours is read yet"

func saysNot(t *testing.T, section string, unwanted ...string) {
	t.Helper()
	for _, one := range unwanted {
		if strings.Contains(section, one) {
			t.Errorf("the section says %q:\n%s", one, section)
		}
	}
}

// writerDay is a day on which a request waits for a writer for 3 hours.
func writerDay() holding {
	h := holding{}
	h.since("waits", 3*time.Hour, false)
	h.over("long", 30*time.Hour, 0)
	h.over("wrote", 5*time.Hour, 4*time.Hour, &taskv1.Attempt{
		Number: 1, State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, Quota: "claude-plan",
		StartedAt: timestamppb.New(noon.Add(-5 * time.Hour)), EndedAt: timestamppb.New(noon.Add(-4 * time.Hour)),
	})
	return h
}

func TestBootstrapSaysWhatCostTimeAndSuggestsOneMoreWriter(t *testing.T) {
	t.Parallel()
	api := around(writerDay())
	api.Plans = planned{resets: true}
	section := bootstrapOf(t, api)()
	expectSection(t, section, "1 request waits for a free writer",
		"<h2>Time lost in the last 24 hours, added up over all requests</h2>", "<p>a free writer: 3 h 0 min in 1 request</p>",
		"One more writer could have shortened these waits. About 69% of the plan goes unused. The server needs room for it.")
	saysNot(t, section, partial, "Nothing was asked")

	for name, plans := range map[string]planned{"the reset is not known": {}, "the plans cannot be read": {calls: new(int)}} {
		api.Plans = plans
		section := bootstrapOf(t, api)()
		expectSection(t, section, "a free writer: 3 h 0 min in 1 request")
		if strings.Contains(section, "One more writer") {
			t.Errorf("%s:\n%s", name, section)
		}
	}
	api.Plans = stored{call: func() error { return nil }}
	saysNot(t, bootstrapOf(t, api)(), "One more writer")
}

func TestBootstrapPointsToWhatWaitsForYou(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.since("ask", 3*time.Hour, true)
	h.over("long", 30*time.Hour, 0)
	expectSection(t, bootstrapOf(t, around(h))(), "<p>you: 3 h 0 min in 1 request</p>", `<a href="/for-you">1 question waits for you</a>`)
	h.since("too", time.Hour+time.Minute, true)
	// The mean is 2 h and half a minute, which is said to the nearest minute.
	expectSection(t, bootstrapOf(t, around(h))(), "<p>you: 4 h 1 min in 2 requests, about 2 h 1 min each</p>",
		`<a href="/for-you">2 questions wait for you</a>`)
}

func TestBootstrapSaysNoMeanOfUnderAMinuteAsAboutOne(t *testing.T) {
	t.Parallel()
	h := holding{}
	for i := range 40 {
		h.since(fmt.Sprintf("ask-%d", i), 0, true)
		at := timestamppb.New(noon.Add(-20 * time.Second))
		h.tasks[i].SubmittedAt, h.history[i].At = at, at
	}
	expectSection(t, bootstrapOf(t, around(h))(), "<p>you: 13 min in 40 requests, under 1 min each</p>")
}

func TestBootstrapDoesNotCompareTheTimeNothingWasAskedWithTheCauses(t *testing.T) {
	t.Parallel()
	h := holding{}
	// Nothing was asked for much longer than the question has waited.
	h.since("ask", 3*time.Hour, true)
	section := bootstrapOf(t, around(h))()
	expectSection(t, section, "<p>you: 3 h 0 min in 1 request</p>", `<a href="/for-you">1 question waits for you</a>`,
		"<p>Nothing was asked for 21 h 0 min of these 24 hours.</p>")
	// A request is open, so it does not suggest to ask for one.
	saysNot(t, section, "Ask for something.", "nothing was asked:")
}

func TestBootstrapSaysThatNothingWasAskedOrLost(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.over("old", 25*time.Hour, 23*time.Hour)
	section := bootstrapOf(t, around(h))()
	expectSection(t, section, "Nothing is asked of Denden.", "No cause cost ten minutes in the last 24 hours.",
		"<p>Nothing was asked for 23 h 0 min of these 24 hours.</p>",
		`Ask for something. <a href="#next">What comes next is below</a>`)
	saysNot(t, section, "added up over all requests")

	h = holding{}
	h.over("long", 30*time.Hour, 0)
	section = bootstrapOf(t, around(h))()
	expectSection(t, section, "No cause cost ten minutes in the last 24 hours.")
	saysNot(t, section, partial, "Nothing was asked", `class="advice"`)
}

func TestBootstrapReadsTenEndedRequestsAtATime(t *testing.T) {
	t.Parallel()
	h := holding{}
	for i := range 11 {
		h.over(fmt.Sprintf("job-%d", i), 2*time.Hour, time.Hour)
	}
	h.over("before", 40*time.Hour, 30*time.Hour)
	later := time.Duration(0)
	// What still goes on, listed with what ended, and what ended with what goes on.
	for _, extra := range []*taskv1.Task{{Id: "open", State: taskv1.State_STATE_BLOCKED}, {Id: "job-0", State: taskv1.State_STATE_SUCCEEDED}} {
		read := bootstrapOf(t, around(shifting{holding: h, extra: extra}))
		read()
		read()
	}
	read := bootstrapOf(t, around(shifting{holding: h, later: &later}))
	section := read()
	// The one before the day is left too, and is not counted.
	expectSection(t, section, "<p>1 request of the last 24 hours is not read yet.</p>")
	saysNot(t, section, "Nothing was asked", "No cause cost", `class="advice"`)
	read()
	section = read()
	expectSection(t, section, "Nothing was asked for 23 h 0 min of these 24 hours.")
	saysNot(t, section, partial, notReadYet)
	// A day later, what was kept is dropped.
	later = 48 * time.Hour
	expectSection(t, read(), "Nothing was asked for 24 h 0 min of these 24 hours.")
}

// changed adds a request for a change, asked and ended so long before noon.
func (h *holding) changed(id string, asked, ended time.Duration) {
	h.over(id, asked, ended)
	h.tasks[len(h.tasks)-1].Contract = develop.DevelopChange.Name
}

// landedFrom is a change that the record says landed for a request, so long before
// noon.
func landedFrom(number int32, request string, ago time.Duration) *reviewv1.LandedChange {
	change := landedChange(number, noon.Add(-ago), wording(byPerson, request))
	change.Commit = "abc"
	return change
}

// threeChanges has three changes: one that landed after its request ended, one that
// waited less, and one that its request landed.
func threeChanges() (holding, []*reviewv1.LandedChange) {
	h := holding{}
	h.changed("wish-a", 2*time.Hour, time.Hour)
	h.changed("wish-b", 65*time.Minute, 15*time.Minute)
	h.changed("wish-c", 40*time.Minute, 10*time.Minute)
	return h, []*reviewv1.LandedChange{
		landedFrom(1, "wish-a", 30*time.Minute), landedFrom(2, "wish-b", 0), landedFrom(3, "wish-c", 20*time.Minute),
	}
}

// sectionWith is the section of a Bootstrap whose record has the changes.
func sectionWith(t *testing.T, scheduler taskv1connect.TaskServiceClient, changes []*reviewv1.LandedChange) string {
	t.Helper()
	api := around(scheduler)
	api.Knowledge = &ledger{versions: []*anypb.Any{helpVersion(t, changes...)}}
	return bootstrapOf(t, api)()
}

func TestBootstrapSaysHowLongAChangeTakes(t *testing.T) {
	t.Parallel()
	h, changes := threeChanges()
	// None of these counts: no request for a change, not in the record, no time
	// of submission, and landed more than a day ago.
	h.over("wish-proposal", 10*time.Hour, 9*time.Hour)
	h.changed("wish-unrecorded", 10*time.Hour, 9*time.Hour)
	h.changed("wish-undated", 10*time.Hour, 9*time.Hour)
	h.tasks[len(h.tasks)-1].SubmittedAt = nil
	h.changed("wish-before", 40*time.Hour, 30*time.Hour)
	changes = append(changes, landedFrom(4, "wish-proposal", time.Hour), landedFrom(5, "wish-undated", time.Hour),
		landedFrom(6, "wish-before", 25*time.Hour))
	expectSection(t, sectionWith(t, h, changes), "of these 24 hours.</p>",
		"<p>Typically 1 h 5 min from request to main (3 changes): about 50 min until the request ended, and about 15 min from then until main.</p>")

	h, changes = threeChanges()
	h.changed("wish-d", 100*time.Minute, 30*time.Minute)
	expectSection(t, sectionWith(t, h, append(changes, landedFrom(4, "wish-d", 5*time.Minute))),
		"<p>Typically 1 h 17 min from request to main (4 changes): about 55 min until the request ended, and about 20 min from then until main.</p>")
}

func TestBootstrapSaysAboutNoTimeUnderAMinute(t *testing.T) {
	t.Parallel()
	h := holding{}
	var changes []*reviewv1.LandedChange
	// Each request landed its change, and ended after that.
	for i := range 3 {
		id := fmt.Sprintf("wish-%d", i)
		h.changed(id, 2*time.Hour, 30*time.Minute)
		changes = append(changes, landedFrom(int32(1+i), id, time.Hour))
	}
	expectSection(t, sectionWith(t, h, changes),
		"<p>Typically 1 h 0 min from request to main (3 changes): about 1 h 0 min until the request ended, and under 1 min from then until main.</p>")
}

func TestBootstrapSaysAboveTheTimesThatTheyAreTooLow(t *testing.T) {
	t.Parallel()
	section := bootstrapOf(t, around(forgetful{holding: writerDay(), forgot: "wrote"}))()
	expectSection(t, section, "added up over all requests</h2>\n"+
		"<p>1 request of the last 24 hours is not read yet, so these times are too low.</p>\n"+
		"<p>a free writer: 3 h 0 min in 1 request</p>")
	if strings.Count(section, "not read yet") != 1 {
		t.Errorf("the note is not said once:\n%s", section)
	}
}

func TestBootstrapSaysThatTheTimesMayBeTooLowIfNoneIsKnownToBeMissing(t *testing.T) {
	t.Parallel()
	h := writerDay()
	// With the two of the writer's day, these are the ten that one view reads.
	for i := range 8 {
		h.over(fmt.Sprintf("job-%d", i), 2*time.Hour, time.Hour)
	}
	// Not read, and nothing shows that it is of the day.
	h.over("before", 40*time.Hour, 30*time.Hour)
	expectSection(t, bootstrapOf(t, around(h))(), "added up over all requests</h2>\n"+
		"<p>"+partial+", so these times may be too low.</p>\n<p>")
}

func TestBootstrapCountsAChangeWhoseRequestEndedBeforeTheDay(t *testing.T) {
	t.Parallel()
	h, changes := threeChanges()
	// The table of changes measures ten ended requests. These fill it, with the
	// three above and the next one.
	for i := range 6 {
		h.changed(fmt.Sprintf("wish-other-%d", i), 3*time.Hour, 2*time.Hour)
	}
	h.changed("wish-old", 50*time.Hour, 40*time.Hour)
	changes = append(changes, landedFrom(4, "wish-old", time.Hour))
	expectSection(t, sectionWith(t, h, changes),
		"Typically 1 h 17 min from request to main (4 changes): about 55 min until the request ended, and about 22 min from then until main.")

	// The day is read no further back than one such request, and the table does
	// not measure the next one. Its history is read for its end.
	h.changed("wish-older", 60*time.Hour, 45*time.Hour)
	changes = append(changes, landedFrom(5, "wish-older", 2*time.Hour))
	section := sectionWith(t, h, changes)
	expectSection(t, section, "Typically 1 h 30 min from request to main (5 changes): about 1 h 0 min until the request ended, and about 30 min from then until main.")
	saysNot(t, section, partial, "not every end")

	const undivided = "How that divides is not said, as not every end of a request is read.</p>"
	section = sectionWith(t, forgetful{holding: h, forgot: "wish-older"}, changes)
	expectSection(t, section, "<p>Typically 1 h 30 min from request to main (5 changes). "+undivided)
	saysNot(t, section, partial, "until the request ended")

	// Ten such histories are read in one view, and no more.
	for i := range 9 {
		id := fmt.Sprintf("wish-older-%d", i)
		h.changed(id, 60*time.Hour, 45*time.Hour)
		changes = append(changes, landedFrom(int32(6+i), id, 2*time.Hour))
	}
	section = sectionWith(t, h, changes)
	expectSection(t, section, "(14 changes): about ", "from then until main.")
	saysNot(t, section, partial, "not every end")

	h.changed("wish-oldest", 60*time.Hour, 45*time.Hour)
	section = sectionWith(t, h, append(changes, landedFrom(15, "wish-oldest", 2*time.Hour)))
	expectSection(t, section, "(15 changes). "+undivided)
	saysNot(t, section, partial, "until the request ended")
}

// forgetful is a scheduler that cannot read the history of one request.
type forgetful struct {
	holding
	forgot string
}

func (f forgetful) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if r.Msg.Root == f.forgot {
		return nil, errHolding
	}
	return f.holding.History(ctx, r)
}

func TestBootstrapSaysNoMiddleOfFewChanges(t *testing.T) {
	t.Parallel()
	h, changes := threeChanges()
	section := sectionWith(t, h, changes[:2])
	expectSection(t, section, "<p>Changes that landed from their requests in the last 24 hours: 2, too few to say how long one takes.</p>")
	saysNot(t, section, "Typically")
}

func TestBootstrapSaysNoTimeOfAChangeFromAPartOfTheReading(t *testing.T) {
	t.Parallel()
	h, changes := threeChanges()
	broken := h
	broken.broken = "history"
	section := sectionWith(t, broken, changes)
	expectSection(t, section, "<p>3 requests of the last 24 hours are not read yet.</p>")
	saysNot(t, section, "from request to main", "from their requests")

	for name, knowledge := range map[string]*ledger{
		"a part of the record": {versions: []*anypb.Any{helpVersion(t), helpVersion(t, changes...)}, deadlineAt: 1},
		"no record":            {listFails: true},
	} {
		api := around(h)
		api.Knowledge = knowledge
		section := bootstrapOf(t, api)()
		if strings.Contains(section, "from request to main") || strings.Contains(section, "from their requests") {
			t.Errorf("%s:\n%s", name, section)
		}
	}
}

func TestWhatCannotBeReadIsNotCountedAsNothingLost(t *testing.T) {
	t.Parallel()
	ended := holding{broken: "history"}
	ended.over("job", 2*time.Hour, time.Hour)
	open := holding{broken: "history"}
	open.since("waits", time.Hour, false)
	undated := holding{}
	undated.over("job", 2*time.Hour, time.Hour)
	undated.history = nil
	const one = "1 request of the last 24 hours is not read yet."
	for name, test := range map[string]struct {
		api  pages.API
		want string
	}{
		"an ended history": {around(ended), one},
		"an open history":  {around(open), one},
		"an end":           {around(undated), one},
		"what ended":       {around(shifting{holding: writerDay(), broken: true}), partial},
	} {
		section := bootstrapOf(t, test.api)()
		if !strings.Contains(section, test.want) || strings.Contains(section, "No cause cost") || strings.Contains(section, `class="advice"`) {
			t.Errorf("%s:\n%s", name, section)
		}
	}
}

const notReadYet = "not read yet"

// limiting is a scheduler that lists no more than it is asked for, and reads so
// long after noon. It counts the lists for the time lost.
type limiting struct {
	taskv1connect.TaskServiceClient
	h     *holding
	later *time.Duration
	lists *int
}

func limitingOf(h *holding) limiting {
	return limiting{h: h, later: new(time.Duration), lists: new(int)}
}

func (c limiting) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.Progress == taskv1.Progress_PROGRESS_ENDED && r.Msg.Limit == 1000 {
		*c.lists++
	}
	response, err := c.h.List(ctx, r)
	if err != nil {
		return nil, err
	}
	response.Msg.ReadAt = timestamppb.New(noon.Add(*c.later))
	if limit := int(r.Msg.Limit); limit > 0 && len(response.Msg.Tasks) > limit {
		response.Msg.Tasks = response.Msg.Tasks[:limit]
	}
	return response, nil
}

func (c limiting) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return c.h.History(ctx, r)
}

// upkept adds a request of upkeep that ended so long before noon.
func (h *holding) upkept(id string, ago time.Duration) {
	h.over(id, ago, ago)
	h.tasks[len(h.tasks)-1].Contract = project.RecordHelp.Name
}

func TestADayWithMuchUpkeepBecomesWhole(t *testing.T) {
	t.Parallel()
	h := holding{}
	// The latest changed come first.
	for i := range 250 {
		ago := time.Duration(i) * 5 * time.Minute
		h.upkept(fmt.Sprintf("upkeep-%d", i), ago)
		if i%20 == 0 && i < 240 {
			h.over(fmt.Sprintf("job-%d", i), ago+time.Minute, ago)
		}
	}
	// Submitted before the day, and tried in it.
	h.over("long", 30*time.Hour, 22*time.Hour, &taskv1.Attempt{
		Number: 1, State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED,
		StartedAt: timestamppb.New(noon.Add(-23 * time.Hour)), EndedAt: timestamppb.New(noon.Add(-22 * time.Hour)),
	})
	h.over("before", 40*time.Hour, 30*time.Hour)
	read := bootstrapOf(t, around(limitingOf(&h)))
	// Twelve jobs and the long one are of the day, and ten are read at a time.
	section := read()
	expectSection(t, section, "<p>3 requests of the last 24 hours are not read yet.</p>")
	section = read()
	expectSection(t, section, "of these 24 hours.</p>")
	saysNot(t, section, partial, notReadYet, "not all are read")
}

func TestADayOfWhichOnlyWhatIsBeforeItIsLeftNamesNoNumber(t *testing.T) {
	t.Parallel()
	h := holding{}
	for i := range 10 {
		h.over(fmt.Sprintf("job-%d", i), 2*time.Hour, time.Hour)
	}
	h.over("before", 40*time.Hour, 30*time.Hour)
	read := bootstrapOf(t, around(h))
	expectSection(t, read(), "<p>"+partial+".</p>")
	saysNot(t, read(), partial, notReadYet)
}

func TestAFullListSaysWhetherItReachesBackADay(t *testing.T) {
	t.Parallel()
	const more = "<p>More than 1000 requests ended in the last 24 hours, and not all are read.</p>"
	h := holding{}
	for i := range 1001 {
		h.upkept(fmt.Sprintf("upkeep-%d", i), time.Duration(i)*time.Minute)
	}
	section := bootstrapOf(t, around(limitingOf(&h)))()
	expectSection(t, section, more)
	saysNot(t, section, partial, notReadYet, "Nothing was asked")

	// The thousandth changed before the day.
	h = holding{}
	for i := range 999 {
		h.upkept(fmt.Sprintf("upkeep-%d", i), time.Duration(i)*time.Minute)
	}
	h.over("before", 40*time.Hour, 30*time.Hour)
	section = bootstrapOf(t, around(limitingOf(&h)))()
	expectSection(t, section, "No cause cost ten minutes in the last 24 hours.")
	saysNot(t, section, partial, notReadYet, "not all are read")
}

func TestAWholeDayIsKeptForItsMinute(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.since("ask", 3*time.Hour, true)
	h.over("long", 30*time.Hour, 0)
	scheduler := limitingOf(&h)
	read := bootstrapOf(t, around(scheduler))
	expectSection(t, read(), "1 question waits for you")

	h.since("too", 2*time.Hour, true)
	*scheduler.later = 59 * time.Second
	expectSection(t, read(), "1 question waits for you")
	if *scheduler.lists != 1 {
		t.Errorf("listed %d times in a minute, want once", *scheduler.lists)
	}

	*scheduler.later = time.Minute
	expectSection(t, read(), "2 questions wait for you")
	if *scheduler.lists != 2 {
		t.Errorf("listed %d times in two minutes, want twice", *scheduler.lists)
	}
}

func TestNothingOfADayIsKeptFromAReader(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.since("ask", 3*time.Hour, true)
	h.over("long", 30*time.Hour, 0)
	scheduler := limitingOf(&h)
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(around(scheduler), "denden", "", (&servertest.Logs{}).Logger()))
	read := func(login string) string {
		t.Helper()
		answer := httptest.NewRecorder()
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bootstrap", http.NoBody)
		request.Header.Set("Tailscale-User-Login", login)
		handler.ServeHTTP(answer, request)
		_, after, _ := strings.Cut(answer.Body.String(), `<section id="pace"`)
		section, _, _ := strings.Cut(after, "</section>")
		return section
	}
	// What a reader got is read anew for who may act, and the other way round.
	expectSection(t, read("eve"), "1 question waits for you")
	h.since("too", 2*time.Hour, true)
	expectSection(t, read("ann"), "2 questions wait for you")
	h.since("third", time.Hour, true)
	expectSection(t, read("eve"), "3 questions wait for you")
	expectSection(t, read("ann"), "2 questions wait for you")
}
