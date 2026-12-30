package pages_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/project"
)

// weeklyPart reads the page of changes, and returns its weekly pace.
func weeklyPart(t *testing.T, s underWay) string {
	t.Helper()
	answer, _ := open(s, "/changes")
	_, after, found := strings.Cut(answer.Body.String(), `<section id="weekly">`)
	part, _, ends := strings.Cut(after, "</section>")
	if answer.Code != http.StatusOK || !found || !ends {
		t.Fatalf("status = %d, want the weekly pace:\n%s", answer.Code, answer.Body)
	}
	return part
}

func endedAt(s *underWay, root *taskv1.Task, at time.Time) {
	s.history = append(s.history, &taskv1.Transition{Task: root.Id, To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(at)})
}

// The page is read on Sunday 2026-12-27.
var thisMonday = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

func TestTheWeeklyPaceTurnsFromSundayToMonday(t *testing.T) {
	t.Parallel()
	s := underWay{}
	sunday := askedOf(t, project.Repository, "sunday", "c1", 1)
	withLanding(t, &s, sunday, "Sunday", "c1", 1, thisMonday.Add(-time.Second))
	sunday.Attempts = []*taskv1.Attempt{{Quota: "claude-plan", Usage: &taskv1.Usage{InputTokens: 100, OutputTokens: 20}}}
	withLanding(t, &s, askedOf(t, project.Repository, "monday", "c2", 2), "Monday", "c2", 2, thisMonday)
	hand := askedOf(t, project.Repository, "hand", "", 3)
	hand.Attempts = []*taskv1.Attempt{{Quota: "claude-plan"}}
	s.tasks = append(s.tasks, hand, askedOf(t, project.Repository, "nowhen", "", 4))
	endedAt(&s, hand, thisMonday)

	part := weeklyPart(t, s)
	shows(t, part,
		"<li>2026-12-21 to 2026-12-27 UTC: 1 landed by Denden, 1 left for a person to land</li>",
		"<li>2026-12-14 to 2026-12-20 UTC: 1 landed by Denden, 0 left for a person to land</li>",
		"Changes without a day, which count in no week: 1.",
		"with model attempts: 2. Tokens they used, input plus output: at least 120.",
	)
	if strings.Count(part, "<li>") != 8 || strings.Contains(part, "incomplete") ||
		strings.Index(part, "2026-12-21") > strings.Index(part, "2026-12-14") {
		t.Errorf("want eight complete weeks, the newest first:\n%s", part)
	}
}

func TestAWeekThatWasNotAllReadIsIncomplete(t *testing.T) {
	t.Parallel()
	s := underWay{}
	for i := range 11 {
		root := askedOf(t, project.Repository, fmt.Sprintf("job%d", i), "", int32(i+1))
		s.tasks = append(s.tasks, root)
		endedAt(&s, root, noon.Add(-7*24*time.Hour))
	}
	part := weeklyPart(t, s)
	shows(t, part,
		"2026-12-21 to 2026-12-27 UTC: 0 landed by Denden, 0 left for a person to land</li>",
		"2026-12-14 to 2026-12-20 UTC: incomplete, counted so far: 0 landed by Denden, 10 left for a person to land</li>",
		"2026-12-07 to 2026-12-13 UTC: incomplete, not known</li>",
		"count in no week: 1.",
		"No model attempts in the requests read in detail.",
	)
}

func TestAMissingTokenCountIsNeverZero(t *testing.T) {
	t.Parallel()
	for _, attempt := range []*taskv1.Attempt{
		{Quota: "claude-plan"},
		// Paid, and did not say how much it read.
		{Usage: &taskv1.Usage{Microdollars: 5}},
		// An empty usage does not say that nothing was used.
		{Quota: "claude-plan", Usage: &taskv1.Usage{}},
	} {
		root := askedOf(t, project.Repository, "job", "", 1)
		root.Attempts = []*taskv1.Attempt{attempt}
		shows(t, weeklyPart(t, underWay{tasks: []*taskv1.Task{root}}), "input plus output: not known.")
	}
}

func TestALateTransitionDoesNotCompleteAWeek(t *testing.T) {
	t.Parallel()
	s := underWay{}
	for i := range 11 {
		root := askedOf(t, project.Repository, fmt.Sprintf("job%d", i), "", int32(i+1))
		s.tasks = append(s.tasks, root)
		ago := 7 * 24 * time.Hour
		if i == 0 {
			// It ended long before, and a task of it changed since.
			ago *= 3
			endedAt(&s, &taskv1.Task{Id: root.Id + "/late"}, noon.Add(-7*24*time.Hour))
		}
		endedAt(&s, root, noon.Add(-ago))
	}
	shows(t, weeklyPart(t, s), "2026-12-14 to 2026-12-20 UTC: incomplete, counted so far:")
}

func TestAChangeThatLandedIsNotDatedByARequestThatLeftIt(t *testing.T) {
	t.Parallel()
	s := underWay{}
	left := askedOf(t, project.Repository, "left", "", 1)
	landed := askedOf(t, project.Repository, "landed", "c1", 1)
	s.tasks = append(s.tasks, left, landed)
	endedAt(&s, left, thisMonday.Add(-time.Second))
	endedAt(&s, landed, thisMonday)
	shows(t, weeklyPart(t, s),
		"2026-12-21 to 2026-12-27 UTC: 1 landed by Denden, 0 left for a person to land</li>",
		"2026-12-14 to 2026-12-20 UTC: 0 landed by Denden, 0 left for a person to land</li>",
	)
}
