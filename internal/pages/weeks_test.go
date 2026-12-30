package pages_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/project"
)

// The reading is at noon on Sunday, 2026-12-27.
const (
	thisWeek     = "<h3>2026-12-21 to 2026-12-27 UTC, the current week"
	lastWeek     = "<h3>2026-12-14 to 2026-12-20 UTC"
	weekBefore   = "<h3>2026-12-07 to 2026-12-13 UTC"
	noShare      = "Finished: 0. No solo share. No token average: no confirmed finish."
	oneSoloShare = "Finished: 1. Solo: 1 of 1 (100%)."
)

func dayOfDecember(day int) time.Time { return time.Date(2026, 12, day, 12, 0, 0, 0, time.UTC) }

// finished adds a change that Denden landed, with the attempts of one step.
func finished(t *testing.T, s *underWay, id string, pull int32, at time.Time, attempts ...*taskv1.Attempt) *taskv1.Task {
	t.Helper()
	commit := "commit-of-" + id
	root := askedOf(t, project.Repository, id, commit, pull)
	withLanding(t, s, root, "Title of "+id, commit, pull, at)
	s.tasks = append(s.tasks, &taskv1.Task{Id: id + "/write", Attempts: attempts})
	s.history = append(s.history, &taskv1.Transition{Task: id, To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(at)})
	return root
}

func used(number int32, input, output int64) *taskv1.Attempt {
	return &taskv1.Attempt{Number: number, Quota: "codex-plan", Usage: &taskv1.Usage{InputTokens: input, OutputTokens: output}}
}

// weeksPart reads the page of changes, and returns what it says of each week,
// by the start of its heading.
func weeksPart(t *testing.T, scheduler landings) map[string]string {
	t.Helper()
	api := around(scheduler)
	api.Knowledge = scheduler.shelf
	answer := httptest.NewRecorder()
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/changes", nil))
	_, after, found := strings.Cut(answer.Body.String(), `<section id="weeks">`)
	part, _, ends := strings.Cut(after, "</section>")
	if answer.Code != http.StatusOK || !found || !ends {
		t.Fatalf("status = %d, want the weeks:\n%s", answer.Code, answer.Body)
	}
	part, _, _ = strings.Cut(part, `<p class="why">`)
	weeks := map[string]string{}
	for _, week := range strings.Split(part, "<h3>")[1:] {
		heading, _, _ := strings.Cut(week, " UTC")
		key := "<h3>" + heading + " UTC"
		if strings.Contains(week, "the current week") {
			key += ", the current week"
		}
		weeks[key] = "<h3>" + week
	}
	return weeks
}

func weeksOfTasks(t *testing.T, s underWay) map[string]string {
	t.Helper()
	return weeksPart(t, landings{underWay: s, shelf: roadmapOf(t, ""), lists: new(int), histories: new(int)})
}

func TestAWeekRunsFromMondayToSundayAndCountsEachAttemptOnce(t *testing.T) {
	t.Parallel()
	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	s := underWay{}
	// A retry that reported nothing used, one with cached and reasoning parts,
	// and a step that asks no model.
	cached := used(2, 100, 20)
	cached.Usage.CachedInputTokens, cached.Usage.ReasoningTokens = new(int64(90)), new(int64(5))
	finished(t, &s, "early", 1, monday.Add(-time.Second), used(1, 0, 0), cached)
	s.tasks = append(s.tasks, s.tasks[len(s.tasks)-1],
		&taskv1.Task{Id: "early/review", Attempts: []*taskv1.Attempt{used(1, 10, 5)}},
		&taskv1.Task{Id: "early/publish", Attempts: []*taskv1.Attempt{{Number: 1}}})
	finished(t, &s, "late", 2, monday, used(1, 7, 3), &taskv1.Attempt{Number: 2, Quota: "codex-plan"})
	weeks := weeksOfTasks(t, s)

	shows(t, weeks[lastWeek], oneSoloShare, "Average: 135 tokens per finish (finishes: 1).", "Title of early</a>: 135 tokens")
	shows(t, weeks[thisWeek], oneSoloShare, "Tokens are known for 0 of 1 confirmed finishes.", "Title of late</a>: tokens not known")
	if len(weeks) != 2 {
		t.Errorf("weeks = %q, want two", weeks)
	}
}

func TestAChangeLeftToAPersonMakesLaterWeeksIncomplete(t *testing.T) {
	t.Parallel()
	for _, left := range []bool{false, true} {
		s := underWay{}
		finished(t, &s, "old", 1, dayOfDecember(8), used(1, 1, 1))
		if left {
			root := askedOf(t, project.Repository, "hand", "", 2)
			root.SubmittedAt = timestamppb.New(dayOfDecember(16))
			s.tasks = append(s.tasks, root)
		}
		weeks := weeksOfTasks(t, s)

		shows(t, weeks[weekBefore], oneSoloShare, "Average: 2 tokens per finish")
		for _, week := range []string{lastWeek, thisWeek} {
			want := noShare
			if left {
				want = "Finished: 0 confirmed. Solo: 0 confirmed, 1 unknown."
			}
			shows(t, weeks[week], want)
			if strings.Contains(weeks[week], "incomplete") != left {
				t.Errorf("want incomplete: %t:\n%s", left, weeks[week])
			}
		}
	}
}

func TestAZeroIsMeasuredAndAMissingReportIsNot(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		attempt *taskv1.Attempt
		want    string
	}{
		"nothing used":        {used(1, 0, 0), "0 tokens"},
		"paid without tokens": {&taskv1.Attempt{Usage: &taskv1.Usage{Microdollars: 5}}, "tokens not known"},
		"reserved":            {&taskv1.Attempt{ReservedMicrodollars: 5}, "tokens not known"},
		"a model answered":    {&taskv1.Attempt{Models: []string{"m"}}, "tokens not known"},
		"no model at all":     {&taskv1.Attempt{}, "tokens not known"},
	} {
		s := underWay{}
		finished(t, &s, "job", 1, dayOfDecember(15), test.attempt)
		if got := weeksOfTasks(t, s)[lastWeek]; !strings.Contains(got, "</a>: "+test.want) {
			t.Errorf("%s: want %s:\n%s", name, test.want, got)
		}
	}
}

func TestTheRequestsOfOneChangeAreSummedOnce(t *testing.T) {
	t.Parallel()
	s := underWay{}
	first := finished(t, &s, "first", 1, dayOfDecember(15), used(1, 10, 0))
	first.SubmittedAt = timestamppb.New(dayOfDecember(1))
	finished(t, &s, "again", 1, dayOfDecember(16), used(1, 5, 0))
	got := weeksOfTasks(t, s)[lastWeek]
	shows(t, got, oneSoloShare, "Title of first</a>: 15 tokens")
}

func TestUnreadChangesLeaveOnlyEarlierWeeksIncomplete(t *testing.T) {
	t.Parallel()
	s := underWay{}
	for i := range 12 {
		day := 15
		if i == 9 {
			day = 9
		}
		// The last, which is not read, asked for the change of the first.
		pull := int32(i + 1)
		if i == 11 {
			pull = 1
		}
		root := finished(t, &s, fmt.Sprintf("job%d", i), pull, dayOfDecember(day), used(1, 1, 0))
		root.SubmittedAt = timestamppb.New(dayOfDecember(1))
	}
	scheduler := landings{underWay: s, shelf: roadmapOf(t, ""), lists: new(int), histories: new(int)}
	weeks := weeksPart(t, scheduler)

	shows(t, weeks[weekBefore], "incomplete", "Solo: 1 confirmed, 1 unknown.", "Tokens are known for 1 of 1")
	shows(t, weeks[lastWeek], "Finished: 9. Solo: 9 of 9 (100%).", "Tokens are known for 8 of 9", "Title of job0</a>: tokens not known")
	shows(t, weeks[thisWeek], noShare)
	if *scheduler.lists != 11 || *scheduler.histories != 10 {
		t.Errorf("%d lists and %d histories, want 11 and 10", *scheduler.lists, *scheduler.histories)
	}
}

func TestOlderRequestsMakeEveryWeekIncomplete(t *testing.T) {
	t.Parallel()
	s := underWay{}
	finished(t, &s, "job", 1, dayOfDecember(15), used(1, 1, 0))
	for i := range 200 {
		s.tasks = append(s.tasks, &taskv1.Task{Id: fmt.Sprintf("other%d", i), State: taskv1.State_STATE_READY})
	}
	weeks := weeksOfTasks(t, s)
	for _, week := range []string{lastWeek, thisWeek} {
		shows(t, weeks[week], "incomplete", "Older requests were not read")
	}
}
