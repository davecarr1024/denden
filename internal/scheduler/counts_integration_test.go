//go:build integration

package scheduler_test

import (
	"slices"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/scheduler"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestUnfinishedTasksAreCountedByWhatTheyDo(t *testing.T) {
	t.Parallel()
	s, _ := start(t)
	s.submit("later", tt.Look("later"))
	s.finish(s.claim("later", offer(look)), postpone(time.Hour))
	s.submit("done", tt.Look("done"))
	s.finish(s.claim("done", offer(look)), note("seen"))
	s.submit("running", tt.Look("running"))
	s.claim("running", offer(look))
	s.submit("handed-off", tt.Study("handed-off"))
	parent := s.claim("handed-off", offer(study))
	s.submitChild(parent, "report", tt.Look("report"))
	s.finish(parent, handOff("report"))
	s.submit("question", tt.Review("draft"))
	s.submit("waiting", tt.Look("waiting"))
	// One plan has room again, the plans of the other do not.
	for id, until := range map[string]string{"free": "2001-01-01T00:00:00Z", "full": "2999-01-01T00:00:00Z"} {
		s.submit(id, tt.Look(id))
		_, err := s.pool.Exec(t.Context(), `UPDATE tasks SET plan_wait = jsonb_build_object('a', '2999-01-01T00:00:00Z', 'b', $2::text) WHERE id = $1`, id, until)
		if err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.Counts(t.Context())
	want := []scheduler.Count{{look, "postponed", 2}, {look, "running", 1}, {look, "waiting", 3}, {review, "asking", 1}, {study, "handed_off", 1}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("counts are %v, %v, want %v", got, err, want)
	}
}
