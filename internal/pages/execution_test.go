package pages_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
)

// ran is an attempt that started and ended so long before noon. One that has not
// ended holds its lease for a while yet.
func ran(number int32, worker string, state taskv1.AttemptState, started, ended time.Duration) *taskv1.Attempt {
	a := &taskv1.Attempt{
		Number: number, Worker: worker, State: state,
		StartedAt: timestamppb.New(noon.Add(-started)), Deadline: timestamppb.New(noon.Add(time.Minute)),
		Build: "0123456789ab",
	}
	if state != taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
		a.EndedAt = timestamppb.New(noon.Add(-ended))
	}
	return a
}

// attempted is a request for a change with these attempts.
func attempted(t *testing.T, id, title string, state taskv1.State, attempts ...*taskv1.Attempt) *taskv1.Task {
	t.Helper()
	task := asking(t, id, title, state)
	task.SubmittedAt, task.Attempts = timestamppb.New(noon.Add(-48*time.Hour)), attempts
	return task
}

// flat is a page with every run of space as one.
func flat(body string) string { return strings.Join(strings.Fields(body), " ") }

// busyDay is what several workers did before noon.
func busyDay(t *testing.T) []*taskv1.Task {
	t.Helper()
	const (
		active    = taskv1.AttemptState_ATTEMPT_STATE_ACTIVE
		done      = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
		handed    = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
		broke     = taskv1.AttemptState_ATTEMPT_STATE_FAILED
		expired   = taskv1.AttemptState_ATTEMPT_STATE_EXPIRED
		postponed = taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
		cancelled = taskv1.AttemptState_ATTEMPT_STATE_CANCELLED
		running   = taskv1.State_STATE_RUNNING
		ready     = taskv1.State_STATE_READY
		failed    = taskv1.State_STATE_FAILED
		m         = time.Minute
	)
	last := ran(3, "cid", broke, 60*m, 59*m)
	last.Explanation = "no <disk>"
	return []*taskv1.Task{
		attempted(t, "ring", "Ring", running, ran(1, "ann", active, 5*m, 0)),
		attempted(t, "bell", "Bell", running, ran(1, "ann", active, 30*time.Second, 0)),
		attempted(t, "off", "Off", ready, ran(1, "bob", postponed, 11*m, 10*m)),
		attempted(t, "again", "Again", ready, ran(1, "bob", broke, 21*m, 20*m)),
		attempted(t, "dead", "Dead", failed, ran(1, "bob", broke, 31*m, 30*m)),
		attempted(t, "thrice", "Thrice", failed, ran(1, "cid", expired, 62*m, 61*m), ran(2, "cid", broke, 61*m, 60*m), last),
		attempted(t, "mixed", "Mixed", taskv1.State_STATE_SUCCEEDED, ran(1, "dot", broke, 42*m, 41*m), ran(2, "dot", done, 41*m, 40*m)),
		attempted(t, "more", "More", ready, ran(1, "dot", broke, 39*m, 38*m)),
		attempted(t, "passed", "Passed", ready, ran(1, "eve", handed, 51*m, 50*m)),
		attempted(t, "dropped", "Dropped", taskv1.State_STATE_CANCELLED, ran(1, "eve", cancelled, 53*m, 52*m)),
		attempted(t, "old", "Old", failed, ran(1, "eve", broke, 26*time.Hour, 25*time.Hour)),
	}
}

func TestExecutionBeginsWithWhoWorksOnWhatAndWhatEndedLately(t *testing.T) {
	t.Parallel()
	answer, _ := open(long{tasks: busyDay(t)}, "/execution")
	body := flat(answer.Body.String())
	for _, want := range []string{
		`<summary>ann: Planning the change for “Bell”, under 1m so far</summary>`,
		`<summary>ann: Planning the change for “Ring”, 5m0s so far</summary>`,
		`<a href="/task?id=ring">The task</a>`, `<a href="/world?id=ring">Its place on World</a>`,
		`4 other workers of the latest version were seen in this reading, and did nothing then. Some may have been replaced.`,
		`In the last 24 hours: 11 attempts ended. 2 gave a result, 6 were put off or tried again, and 2 failed. 1 was cancelled.`,
		`The latest three attempts of cid all failed. The last: no &lt;disk&gt;`,
		`<h2>Every worker</h2>`, `<h2>Every attempt</h2>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page does not show %s:\n%s", want, body)
		}
	}
	// Two failures with a result between them are not three in a row.
	if got := strings.Count(body, "all failed"); got != 1 {
		t.Errorf("%d workers are named for failing, want 1:\n%s", got, body)
	}
}

func TestExecutionSaysThatNobodyIsAtWork(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		tasks []*taskv1.Task
		wants []string
	}{
		"nothing yet": {nil, []string{"0 attempts ended.", "No attempts yet."}},
		"one rests": {
			[]*taskv1.Task{attempted(t, "rest", "Rest", taskv1.State_STATE_SUCCEEDED,
				ran(1, "ann", taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, time.Hour, time.Minute))},
			[]string{"1 worker of the latest version was seen in this reading, and did nothing then. It may have been replaced.", "1 attempt ended. 1 gave a result, 0 were put off or tried again, and 0 failed.</p>"},
		},
	} {
		answer, _ := open(long{tasks: test.tasks}, "/execution")
		body := flat(answer.Body.String())
		for _, want := range append(test.wants, "Nobody was at work when this was read.") {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the page does not show %s:\n%s", name, want, body)
			}
		}
	}
}

func TestExecutionNamesAFailingWorkerOnlyWhileThatIsRecent(t *testing.T) {
	t.Parallel()
	const broke = taskv1.AttemptState_ATTEMPT_STATE_FAILED
	const h = time.Hour
	failed := func(id, worker string, ended ...time.Duration) *taskv1.Task {
		var attempts []*taskv1.Attempt
		for i, at := range ended {
			attempts = append(attempts, ran(int32(i+1), worker, broke, at+time.Minute, at))
		}
		return attempted(t, id, id, taskv1.State_STATE_FAILED, attempts...)
	}
	answer, _ := open(long{tasks: []*taskv1.Task{
		failed("gone", "old", 27*h, 26*h, 25*h),
		failed("here", "new", 30*h, 26*h, h),
	}}, "/execution")
	body := flat(answer.Body.String())
	if !strings.Contains(body, "The latest three attempts of new all failed. The last: no reason was recorded") ||
		strings.Count(body, "all failed") != 1 {
		t.Errorf("want only the worker that failed lately to be named:\n%s", body)
	}
}

func TestExecutionSaysThatItDoesNotReachBackADay(t *testing.T) {
	t.Parallel()
	const done = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
	tasks := []*taskv1.Task{
		attempted(t, "new", "New", taskv1.State_STATE_SUCCEEDED,
			ran(1, "ann", done, 4*time.Hour, 3*time.Hour), ran(2, "ann", done, 2*time.Hour, time.Hour)),
		attempted(t, "mid", "Mid", taskv1.State_STATE_SUCCEEDED, ran(1, "ann", done, 150*time.Minute, 2*time.Hour)),
	}
	answer, _ := open(long{tasks: append(tasks, tree("old", 201)...)}, "/execution")
	body := flat(answer.Body.String())
	want := `Since <time datetime="2026-12-27T10:00:00Z">2026-12-27T10:00:00Z</time>, which is as far as this reading reaches and not a whole day: at least 2 attempts ended. At least 2 gave a result, at least 0 were put off or tried again, and at least 0 failed.`
	if !strings.Contains(body, want) || strings.Contains(body, "In the last 24 hours") {
		t.Errorf("the page does not show %s:\n%s", want, body)
	}
	// A step of a request that was left out may run, so nobody is said to rest.
	for _, want := range []string{
		"No step was seen running in this reading, which was cut short.",
		"At least 1 worker of the latest version was seen in this reading. It may have been replaced.",
		// The table of every worker claims no more than the lines above it.
		`<td data-label="Works on"><span class="none">none seen running</span></td><td data-label="Attempts">at least 3</td>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page does not show %s:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"Nobody was at work", "did nothing", ">nothing<"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("the page shows %s:\n%s", unwanted, body)
		}
	}
}

func TestExecutionKeepsFromAReaderWhoDidWhat(t *testing.T) {
	t.Parallel()
	body := readerSees(t, busyDay(t))
	for _, want := range []string{
		`data-fold="now bell Planning the change"`, `data-fold="now ring Planning the change"`,
		"Who made each attempt is not shown to you, so workers are not counted.", "11 attempts ended.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("a reader is not shown %s:\n%s", want, body)
		}
	}
	for _, unwanted := range []string{"ann:", ">ann<", ">cid<", "“Bell”", "disk", "other workers", "all failed"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("a reader is shown %s:\n%s", unwanted, body)
		}
	}
}

// readerSees is the page Execution as somebody gets it who may only read.
func readerSees(t *testing.T, stored []*taskv1.Task) string {
	t.Helper()
	tasks := long{tasks: stored}
	api := around(tasks)
	api.Tasks = authority.ReadTasks{TaskServiceClient: tasks}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/execution", http.NoBody), httptest.NewRecorder()
	request.Header.Set("Tailscale-User-Login", "bob")
	handler.ServeHTTP(answer, request)
	body := flat(answer.Body.String())
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, body)
	}
	return body
}

// runningStep is a step that a worker has run for so long.
func runningStep(id, contract, worker string, started time.Duration) *taskv1.Task {
	return &taskv1.Task{
		Id: id, Contract: contract, State: taskv1.State_STATE_RUNNING,
		Attempts: []*taskv1.Attempt{ran(1, worker, taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, started, 0)},
	}
}

// nested is a request whose steps that decide what comes next run inside one
// another.
func nested(t *testing.T) []*taskv1.Task {
	t.Helper()
	next := develop.NextStep.Name
	round := func(id string) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: develop.DevelopChange.Name, State: taskv1.State_STATE_BLOCKED}
	}
	return []*taskv1.Task{ // An owner comes before its steps.
		attempted(t, "job", "Job", taskv1.State_STATE_BLOCKED),
		runningStep("job/next", next, "cat", 30*time.Minute),
		round("job/next/round"),
		runningStep("job/next/round/next", next, "ben", 20*time.Minute),
		round("job/next/round/next/round"),
		runningStep("job/next/round/next/round/next", next, "ann", 10*time.Minute),
	}
}

func TestExecutionJoinsStepsOfOneRequestWithTheSameWords(t *testing.T) {
	t.Parallel()
	answer, _ := open(long{tasks: nested(t)}, "/execution")
	body := flat(answer.Body.String())
	rest := body
	// The joined line, and then its steps, the longest running first.
	for _, want := range []string{
		`data-fold="now job Deciding what comes next"`,
		`<summary>Deciding what comes next for “Job”: 3 such steps, the longest 30m0s so far</summary>`,
		`<p>cat, 30m0s so far, depth 1</p>`, `href="/world?id=job%2fnext"`,
		`<p>ben, 20m0s so far, repair round 1, depth 3</p>`,
		`<p>ann, 10m0s so far, repair round 2, depth 5</p>`,
	} {
		_, after, found := strings.Cut(rest, want)
		if !found {
			t.Fatalf("the page does not show %s in its place:\n%s", want, body)
		}
		rest = after
	}
	if got := strings.Count(body, `<details data-fold="now `); got != 1 {
		t.Errorf("%d lines, want 1:\n%s", got, body)
	}
}

func TestExecutionKeepsApartOtherWordsAndOtherRequests(t *testing.T) {
	t.Parallel()
	next, write := develop.NextStep.Name, develop.WriteChange.Name
	for name, tasks := range map[string][]*taskv1.Task{
		"other words": {
			attempted(t, "job", "Job", taskv1.State_STATE_BLOCKED),
			runningStep("job/next", next, "ann", time.Minute),
			runningStep("job/write", write, "ben", time.Minute),
		},
		"other requests": {
			attempted(t, "job", "Job", taskv1.State_STATE_BLOCKED),
			runningStep("job/next", next, "ann", time.Minute),
			attempted(t, "twin", "Job", taskv1.State_STATE_BLOCKED),
			runningStep("twin/next", next, "ben", time.Minute),
		},
	} {
		answer, _ := open(long{tasks: tasks}, "/execution")
		body := flat(answer.Body.String())
		if strings.Count(body, `<details data-fold="now `) != 2 || strings.Contains(body, "such steps") ||
			!strings.Contains(body, "<summary>ann: ") || !strings.Contains(body, "<summary>ben: ") {
			t.Errorf("%s: want a line for each step:\n%s", name, body)
		}
	}
}

func TestExecutionJoinsStepsForAReaderWithoutTellingWorkersApart(t *testing.T) {
	t.Parallel()
	body := readerSees(t, nested(t))
	if !strings.Contains(body, "3 such steps, the longest 30m0s so far") {
		t.Errorf("a reader is not shown the joined line:\n%s", body)
	}
	for _, unwanted := range []string{"<p>ann,", "<p>ben,", "<p>cat,"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("a reader is shown %s:\n%s", unwanted, body)
		}
	}
}

func TestExecutionCountsOnlyWorkersOfTheLatestVersion(t *testing.T) {
	t.Parallel()
	done := func(id, worker, commit string, ago time.Duration) *taskv1.Task {
		a := ran(1, worker, taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, ago+time.Minute, ago)
		a.Build = commit
		return attempted(t, id, id, taskv1.State_STATE_SUCCEEDED, a)
	}
	for name, test := range map[string]struct {
		tasks []*taskv1.Task
		want  string
	}{
		"two versions": {[]*taskv1.Task{
			// A person records no commit, and so names no version.
			done("asked", "owner", "", time.Minute),
			done("one", "ann", "new", 2*time.Minute),
			done("two", "ben", "new", 3*time.Minute),
			done("three", "cat", "old", 4*time.Minute),
		}, "2 workers of the latest version were seen in this reading"},
		"no recorded commit": {[]*taskv1.Task{
			done("one", "ann", "", time.Minute),
			done("two", "cat", build.Unknown, 2*time.Minute),
		}, ""},
	} {
		answer, _ := open(long{tasks: test.tasks}, "/execution")
		body := flat(answer.Body.String())
		if test.want == "" && strings.Contains(body, "seen in this reading") || !strings.Contains(body, test.want) {
			t.Errorf("%s: want %q as the number of workers:\n%s", name, test.want, body)
		}
		// The tables keep all workers.
		if !strings.Contains(body, `<tr data-worker="cat">`) {
			t.Errorf("%s: the table of workers leaves one out:\n%s", name, body)
		}
	}
}
