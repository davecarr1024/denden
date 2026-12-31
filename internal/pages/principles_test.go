package pages_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
)

// principled is a scheduler that also holds the check of what is on a shelf.
type principled struct {
	filtering
	shelf *shelf
}

func (p principled) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return checked{shelf: p.shelf}.Get(ctx, r)
}

const judgmentsText = "# Reviews\n\n### Judgment Of The Principles\n\nIt is an opinion.\n\n" +
	"*30 December 2026, by a made-up model.*\n\n" +
	"- **Observability:** seen [a little](x.md).\n" +
	"- **Controllability:** steered <coarsely>.\n" +
	"- **Graceful degradation:** it goes on,\n  mostly.\n" +
	"- **Scalability:** one writer.\n" +
	"- **Replication:** one machine.\n\n## Later\n\nNot of the list.\n"

// principlesPage returns the part of the page of changes about the principles.
func principlesPage(t *testing.T, scheduler filtering, document string) string {
	t.Helper()
	knowledge := shelved(t, map[string]any{"docs/design-reviews.md": document})
	api := around(principled{scheduler, knowledge})
	api.Knowledge = knowledge
	answer := httptest.NewRecorder()
	log := slog.New(slog.DiscardHandler)
	pages.Handler(api, "denden", "", log).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/bootstrap", nil))
	_, after, found := strings.Cut(answer.Body.String(), `<div id="principles">`)
	part, _, ended := strings.Cut(after, "</ol>")
	if answer.Code != http.StatusOK || !found || !ended {
		t.Fatalf("status = %d, want the principles:\n%s", answer.Code, answer.Body)
	}
	return part
}

// planAttempt is one that drew on a plan, and began and ended some time before
// noon. One that ends at zero still runs.
func planAttempt(started, ended time.Duration) *taskv1.Attempt {
	a := &taskv1.Attempt{Quota: "claude-plan", StartedAt: timestamppb.New(noon.Add(-started))}
	if ended != 0 {
		a.EndedAt = timestamppb.New(noon.Add(-ended))
	}
	return a
}

// readied is a task that became ready some time before noon.
func readied(id string, from taskv1.State, before time.Duration) *taskv1.Transition {
	return &taskv1.Transition{Task: id, From: from, To: taskv1.State_STATE_READY, At: timestamppb.New(noon.Add(-before))}
}

// waitedFor is a scheduler with one ended request, whose attempts waited for 10,
// 1, 2, 1 and 3 minutes and ran for 10, 2, 3, 1 and 17.
func waitedFor(t *testing.T) filtering {
	t.Helper()
	const m, days = time.Minute, 24 * time.Hour
	blocked, running := taskv1.State_STATE_BLOCKED, taskv1.State_STATE_RUNNING
	f := newFiltering()
	root := asking(t, "job", "Job", taskv1.State_STATE_SUCCEEDED)
	root.Attempts = []*taskv1.Attempt{planAttempt(50*m, 40*m)}
	person := planAttempt(5*m, 4*m)
	person.Quota = ""
	f.tasks = []*taskv1.Task{
		root,
		{Id: "job/a", Attempts: []*taskv1.Attempt{planAttempt(39*m, 37*m)}},
		{Id: "job/b", Attempts: []*taskv1.Attempt{planAttempt(36*m, 33*m)}},
		// It was postponed, and went on 20 minutes later.
		{Id: "job/c", Attempts: []*taskv1.Attempt{planAttempt(29*m, 28*m), planAttempt(8*m, 4*m)}},
		{Id: "job/running", Attempts: []*taskv1.Attempt{planAttempt(17*m, 0)}},
		{Id: "job/old", Attempts: []*taskv1.Attempt{planAttempt(8*days, 8*days-m)}},
		{Id: "job/person", Attempts: []*taskv1.Attempt{person}},
	}
	f.history["job"] = []*taskv1.Transition{
		readied("job/old", blocked, 9*days),
		readied("job", blocked, 60*m),
		readied("job/a", blocked, 40*m),
		readied("job/b", blocked, 38*m),
		readied("job/c", blocked, 30*m),
		readied("job/c", running, 28*m),
		readied("job/running", blocked, 20*m),
		{Task: "job", To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon.Add(-m))},
	}
	return f
}

// another adds an ended request behind the others, with one attempt.
func another(t *testing.T, f *filtering, id string) {
	t.Helper()
	root := asking(t, id, id, taskv1.State_STATE_SUCCEEDED)
	root.Attempts = []*taskv1.Attempt{planAttempt(10*24*time.Hour, 9*24*time.Hour)}
	f.tasks = append(f.tasks, root)
}

func TestHowLongWorkWaitedForAWorker(t *testing.T) {
	t.Parallel()
	f := waitedFor(t)
	// Behind one that last changed before the 7 days, none is missed.
	another(t, &f, "ancient")
	f.history["ancient"] = []*taskv1.Transition{readied("ancient", taskv1.State_STATE_BLOCKED, 10*24*time.Hour)}
	another(t, &f, "lost")
	f.broken["history lost"] = true
	part := principlesPage(t, f, judgmentsText)
	shows(t, part,
		"None is a condition for it.",
		"<strong>Scalability</strong>: waited 2m0s, ran 3m0s (medians of 5 attempts). How long work waited for a worker or a plan,",
		"<p>Left out as they went on after a pause or a retry: 1.</p>",
	)
	if strings.Contains(part, "from a part") {
		t.Errorf("all of the days was read:\n%s", part)
	}
	last := -1
	for _, name := range []string{"Observability", "Controllability", "Graceful degradation", "Scalability", "Replication"} {
		at := strings.Index(part, "<strong>"+name+"</strong>")
		if at <= last {
			t.Errorf("%s is missing or out of order:\n%s", name, part)
		}
		last = at
	}
	for _, name := range []string{"Observability", "Controllability", "Graceful degradation", "Replication"} {
		shows(t, part, "<strong>"+name+"</strong>: Not measured yet. ")
	}
}

func TestACountFromAPartIsSaidToBeOne(t *testing.T) {
	t.Parallel()
	f := waitedFor(t)
	another(t, &f, "lost")
	f.broken["history lost"] = true
	shows(t, principlesPage(t, f, judgmentsText),
		"(medians of 5 attempts), counted from a part. ", "<p>Not all requests of the last 7 days were read.</p>")

	// An attempt that the history does not say became ready is not counted.
	f = waitedFor(t)
	f.history["job"] = f.history["job"][6:]
	shows(t, principlesPage(t, f, judgmentsText), "<strong>Scalability</strong>: Too few to say, counted from a part. ")
}

func TestTooFewAttemptsSayNothingOfTheWait(t *testing.T) {
	t.Parallel()
	f := waitedFor(t)
	f.tasks = f.tasks[:3]
	part := principlesPage(t, f, judgmentsText)
	shows(t, part, "<strong>Scalability</strong>: Too few to say. ")
	if strings.Contains(part, "(medians of") || strings.Contains(part, "from a part") {
		t.Errorf("want no number:\n%s", part)
	}
}

func TestAModelsJudgmentStandsApart(t *testing.T) {
	t.Parallel()
	part := principlesPage(t, newFiltering(), judgmentsText)
	shows(t, part,
		`<div class="judgment"><p><strong>Judgment by a model, not a measurement</strong><br>30 December 2026, by a made-up model.</p><p>seen a little.</p></div>`,
		"<p>steered &lt;coarsely&gt;.</p>", "<p>it goes on, mostly.</p>", "<p>one machine.</p>",
	)
	if strings.Count(part, "Judgment by a model") != 5 || strings.Contains(part, "Not of the list") {
		t.Errorf("want five judgments:\n%s", part)
	}

	for name, document := range map[string]string{
		"no section":    "# Reviews\n",
		"no date":       strings.Replace(judgmentsText, "*30 December 2026, by a made-up model.*", "", 1),
		"no year":       strings.Replace(judgmentsText, "30 December 2026", "today", 1),
		"one missing":   strings.Replace(judgmentsText, "- **Replication:** one machine.\n", "", 1),
		"not a list":    strings.Replace(judgmentsText, "- **Replication:**", "Replication:", 1),
		"an empty one":  strings.Replace(judgmentsText, " one machine.", "", 1),
		"text after it": strings.Replace(judgmentsText, "## Later\n\n", "", 1),
	} {
		part := principlesPage(t, newFiltering(), document)
		if !strings.Contains(part, "is missing or in another form, so no judgment is shown.") || strings.Contains(part, "Judgment by") ||
			!strings.Contains(part, "Too few to say") {
			t.Errorf("%s: want one line that says so, and the numbers:\n%s", name, part)
		}
	}
	shows(t, principlesPage(t, newFiltering(), ""), "The project documents hold no docs/design-reviews.md.", "Too few to say")
}

func TestTheRealJudgmentHasAllFivePrinciples(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../docs/design-reviews.md")
	if err != nil {
		t.Fatal(err)
	}
	part := principlesPage(t, newFiltering(), string(text))
	if strings.Count(part, "Judgment by a model") != 5 {
		t.Errorf("Changes shows no judgment. docs/design-reviews.md wants a section \"Judgment Of The Principles\" with a line "+
			"in italics that has the date, and below it a list with an entry in bold for each of the five principles:\n%s", part)
	}
}

// timed notes how long the first listing and the first tree may take at most,
// or zero without a limit.
type timed struct {
	filtering
	left map[bool]time.Duration
}

func (s timed) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	tree := r.Msg.Root != ""
	if _, noted := s.left[tree]; !noted {
		s.left[tree] = 0
		if until, ok := ctx.Deadline(); ok {
			s.left[tree] = time.Until(until)
		}
	}
	return s.filtering.List(ctx, r)
}

func TestThePageOfChangesDoesNotWaitLongerThanItsFactsLast(t *testing.T) {
	t.Parallel()
	s := timed{waitedFor(t), map[bool]time.Duration{}}
	answer, _ := open(s, "/changes")
	// The first listing has all the time of the page, and a tree that of the rows.
	whole, rows := s.left[false], s.left[true]
	if answer.Code != http.StatusOK || whole == 0 || whole > 4*time.Second || rows == 0 || rows > time.Second {
		t.Errorf("status = %d, a listing may take %v and a tree %v", answer.Code, whole, rows)
	}
}
