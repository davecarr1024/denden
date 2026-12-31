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
	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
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
	expectSection(t, section, "1 request waits for a free writer", "<p>a free writer: 3 h 0 min, in 1 request</p>",
		"One more writer could have saved up to 3 h 0 min. About 69% of the plan goes unused. The server needs room for it.")
	saysNot(t, section, partial, "nothing was asked")

	for name, plans := range map[string]planned{"the reset is not known": {}, "the plans cannot be read": {calls: new(int)}} {
		api.Plans = plans
		section := bootstrapOf(t, api)()
		expectSection(t, section, "a free writer: 3 h 0 min")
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
	expectSection(t, bootstrapOf(t, around(h))(), "<p>you: 3 h 0 min, in 1 request</p>", `<a href="/for-you">1 question waits for you</a>`)
	h.since("too", time.Hour, true)
	expectSection(t, bootstrapOf(t, around(h))(), "in 2 requests</p>", `<a href="/for-you">2 questions wait for you</a>`)
}

func TestBootstrapSaysThatNothingWasAskedOrLost(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.over("old", 25*time.Hour, 23*time.Hour)
	expectSection(t, bootstrapOf(t, around(h))(), "Nothing is asked of Denden.", "<p>nothing was asked: 23 h 0 min</p>",
		`Ask for something. <a href="#next">What comes next is below</a>`)

	h = holding{}
	h.over("long", 30*time.Hour, 0)
	section := bootstrapOf(t, around(h))()
	expectSection(t, section, "No cause cost ten minutes in the last 24 hours.")
	saysNot(t, section, partial, `class="advice"`)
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
	expectSection(t, section, partial)
	saysNot(t, section, "nothing was asked", "No cause cost", `class="advice"`)
	read()
	section = read()
	expectSection(t, section, "nothing was asked: 23 h 0 min")
	saysNot(t, section, partial)
	// A day later, what was kept is dropped.
	later = 48 * time.Hour
	expectSection(t, read(), "nothing was asked: 24 h 0 min")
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
	for name, api := range map[string]pages.API{
		"an ended history": around(ended),
		"an open history":  around(open),
		"an end":           around(undated),
		"what ended":       around(shifting{holding: writerDay(), broken: true}),
	} {
		section := bootstrapOf(t, api)()
		if !strings.Contains(section, partial) || strings.Contains(section, "No cause cost") || strings.Contains(section, `class="advice"`) {
			t.Errorf("%s:\n%s", name, section)
		}
	}
}
