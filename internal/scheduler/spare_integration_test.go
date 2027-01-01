//go:build integration

package scheduler_test

import (
	"strings"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestAStandInTakesSparedWorkWhileTheFirstPlanIsHeadingToRunOut(t *testing.T) {
	t.Parallel()
	const week = 6 * 24 * time.Hour
	for name, test := range map[string]struct {
		id                      string
		codex, claude           int32
		codexTakes, claudeTakes string
	}{
		"ordinary work":              {id: "ordinary", codex: 60, claude: 2, claudeTakes: "ordinary"},
		"work that is not to spare":  {id: "guarded", codex: 60, claude: 2, codexTakes: "guarded"},
		"a first plan with room":     {id: "ordinary", codex: 1, claude: 2, codexTakes: "ordinary"},
		"both heading to run out":    {id: "ordinary", codex: 60, claude: 90, codexTakes: "ordinary"},
		"a first plan that is spent": {id: "guarded", codex: 80, claude: 2, claudeTakes: ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.New(t)
			s := serve(t, pool, lease)
			s.Service = scheduler.NewService(pool, s.logs.Logger(), scheduler.Options{
				Lease: lease, Human: func(string) bool { return false },
				Routes: map[string][]string{study: {"codex-plan", "claude-plan"}}, StandIns: []string{study},
				Spares: func(_ func(string) *taskv1.Task, task *taskv1.Task) bool { return task.Id == "ordinary" },
			})
			read := readings(t, pool)
			read("codex-plan", 80, test.codex, week)
			read("claude-plan", 100, test.claude, week)
			first, other := writer("codex-plan"), writer("claude-plan")
			s.registered("", first)
			s.registered("", other)
			s.submit(test.id, tt.Study("first").Cap(2000))
			// A used-up reading alone does not bring a stand-in: its plan has to refuse.
			if test.codex >= 80 {
				s.registered("", other)
				return
			}
			if test.claudeTakes != "" {
				s.registered("", first)
				s.registered(test.claudeTakes, other)
				attempt := s.get(test.id).Attempts[0]
				history := s.history(test.id)
				why := history[len(history)-1].Why
				if attempt.StandsInFor != first.Quota || !strings.Contains(why, "was heading to run out") {
					t.Errorf("stands in for %q, because %q", attempt.StandsInFor, why)
				}
				return
			}
			s.registered("", other)
			s.registered(test.codexTakes, first)
			if got := s.get(test.id).Attempts[0].StandsInFor; got != "" {
				t.Errorf("stands in for %q", got)
			}
		})
	}
}
