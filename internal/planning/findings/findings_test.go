package findings_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/planning/findings"
)

const (
	defects = "denden.review.v1.ReviewService.FindDefects"
	write   = "denden.change.v1.ChangeService.WriteChange"

	dearer = "review.FindDefects costs much more than before"
	slower = "review.FindDefects takes much longer than before"
)

var start = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// ran is an attempt that took a while and reported what it cost.
func ran(took time.Duration, microdollars int64) *taskv1.Attempt {
	return &taskv1.Attempt{
		State:     taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED,
		StartedAt: timestamppb.New(start),
		EndedAt:   timestamppb.New(start.Add(took)),
		Usage:     &taskv1.Usage{Microdollars: microdollars},
	}
}

func task(contract string, attempts ...*taskv1.Attempt) *taskv1.Task {
	return &taskv1.Task{Contract: contract, State: taskv1.State_STATE_SUCCEEDED, Attempts: attempts}
}

// some are requests that each have the same tasks.
func some(n int, tasks ...*taskv1.Task) [][]*taskv1.Task {
	return slices.Repeat([][]*taskv1.Task{tasks}, n)
}

// numbered names the requests r0, r1 and so on, the latest first.
func numbered(groups ...[][]*taskv1.Task) []findings.Request {
	var all []findings.Request
	for i, tasks := range slices.Concat(groups...) {
		all = append(all, findings.Request{ID: fmt.Sprintf("r%d", i), Tasks: tasks})
	}
	return all
}

// found is what a test expects of a finding.
type found struct {
	what     string
	requests string
	latest   string
}

func TestFind(t *testing.T) {
	t.Parallel()
	cheap := task(defects, ran(time.Minute, 500_000))
	dear := task(defects, ran(time.Minute, 1_000_000))
	quick := task(defects, ran(5*time.Minute, 500_000))
	slow := task(defects, ran(10*time.Minute, 500_000))

	failed := ran(time.Minute, 400_000)
	failed.State = taskv1.AttemptState_ATTEMPT_STATE_FAILED

	unreported := ran(time.Minute, 0)
	unreported.Usage = nil
	cancelled := task(defects, ran(time.Hour, 500_000))
	cancelled.State = taskv1.State_STATE_CANCELLED
	unended := ran(time.Hour, 500_000)
	unended.EndedAt = nil

	postponed := ran(time.Second, 0)
	postponed.State, postponed.Usage = taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, nil
	later := ran(10*time.Minute, 500_000)
	later.StartedAt = timestamppb.New(start.Add(9 * time.Minute))

	by := func(model, implementation string, microdollars int64) *taskv1.Task {
		a := ran(time.Minute, microdollars)
		a.Models, a.Implementation = []string{model}, implementation
		return task(defects, a)
	}

	const all = "r0 r1 r2 r3 r4 r5 r6 r7"
	tests := []struct {
		name     string
		requests []findings.Request
		// repaired are the first requests that began with a repair of what is dearer.
		repaired int
		want     []found
	}{
		{name: "nothing ended"},
		{
			name:     "dearer",
			requests: numbered(some(6, dear), some(2, cheap), some(5, cheap)),
			want: []found{{dearer, "r0 r1 r2 r3 r4 r5",
				"Median cost of the latest 8 requests: $1.00. Of the 5 before them: $0.50."}},
		},
		{
			name:     "slower",
			requests: numbered(some(8, slow), some(5, quick)),
			want: []found{{slower, all,
				"Median time of the latest 8 requests: 10m0s. Of the 5 before them: 5m0s."}},
		},
		{
			name:     "both",
			requests: numbered(some(8, task(defects, ran(10*time.Minute, 1_000_000))), some(5, quick)),
			want: []found{
				{dearer, all, "Median cost of the latest 8 requests: $1.00. Of the 5 before them: $0.50."},
				{slower, all, "Median time of the latest 8 requests: 10m0s. Of the 5 before them: 5m0s."},
			},
		},
		{
			name: "exactly at the limit",
			requests: numbered(some(8, task(defects, ran(3*time.Minute, 600_000))),
				some(5, task(defects, ran(time.Minute, 400_000)))),
			want: []found{
				{dearer, all, "Median cost of the latest 8 requests: $0.60. Of the 5 before them: $0.40."},
				{slower, all, "Median time of the latest 8 requests: 3m0s. Of the 5 before them: 1m0s."},
			},
		},
		{
			name: "less than half as much again",
			requests: numbered(some(8, task(defects, ran(14*time.Minute, 1_400_000))),
				some(5, task(defects, ran(10*time.Minute, 1_000_000)))),
		},
		{
			name: "only a little more",
			requests: numbered(some(8, task(defects, ran(150*time.Second, 250_000))),
				some(5, task(defects, ran(time.Minute, 100_000)))),
		},
		{
			name:     "too few before",
			requests: numbered(some(8, dear), some(4, cheap)),
		},
		{
			name:     "too few of the latest",
			requests: numbered(some(4, dear), some(4, task(defects)), some(5, cheap)),
		},
		{
			name:     "failed attempts count in the cost",
			requests: numbered(some(8, task(defects, failed, ran(time.Minute, 400_000))), some(5, task(defects, ran(time.Minute, 400_000)))),
			want: []found{{dearer, all,
				"Median cost of the latest 8 requests: $0.80. Of the 5 before them: $0.40."}},
		},
		{
			name: "what says nothing is left out",
			requests: numbered(
				some(1, task(defects, unreported), task(defects)),
				some(1, cancelled),
				some(1, task(defects, unended)),
				some(5, task(defects, ran(10*time.Minute, 1_000_000)), task(defects, unreported)),
				some(5, quick),
				some(3, task(defects, unreported)),
			),
			// The cancelled and the unended request have a cost, but no time. Only they have a
			// cost among the latest, which is too few.
			want: []found{{slower, "r3 r4 r5 r6 r7",
				"Median time of 6 of the latest 8 requests: 11m0s. Of the 8 before them: 5m0s."}},
		},
		{
			name: "a sum without the cost of one attempt is left out",
			requests: numbered(some(3, task(defects, ran(time.Minute, 500_000)), task(defects, unreported)),
				some(5, dear), some(5, cheap)),
			want: []found{{dearer, "r3 r4 r5 r6 r7",
				"Median cost of 5 of the latest 8 requests: $1.00. Of the 5 before them: $0.50."}},
		},
		{
			name: "a sum without the time of one task is left out",
			requests: numbered(some(3, task(defects, ran(time.Minute, 500_000)), task(defects, unended)),
				some(5, slow), some(5, quick)),
			want: []found{{slower, "r3 r4 r5 r6 r7",
				"Median time of 5 of the latest 8 requests: 10m0s. Of the 5 before them: 5m0s."}},
		},
		{
			name:     "a task that never ran is nothing",
			requests: numbered(some(8, dear, task(defects)), some(5, cheap)),
			want: []found{{dearer, all,
				"Median cost of the latest 8 requests: $1.00. Of the 5 before them: $0.50."}},
		},
		{
			name:     "too few began with the repair",
			requests: numbered(some(3, dear), some(5, dear), some(9, cheap)),
			repaired: 3,
		},
		{
			name:     "a repair that helped",
			requests: numbered(some(5, cheap), some(3, dear), some(9, cheap)),
			repaired: 5,
		},
		{
			name:     "a repair that did not help",
			requests: numbered(some(5, dear), some(3, dear), some(9, cheap)),
			repaired: 5,
			want: []found{{dearer, "r0 r1 r2 r3 r4",
				"Median cost of the latest 5 requests: $1.00. Of the 12 before them: $0.50."}},
		},
		{
			name:     "a repair of something else",
			requests: numbered(some(8, slow), some(5, quick)),
			repaired: 1,
			want: []found{{slower, all,
				"Median time of the latest 8 requests: 10m0s. Of the 5 before them: 5m0s."}},
		},
		{
			name:     "postponed attempts count in the time",
			requests: numbered(some(8, task(defects, postponed, later)), some(5, quick)),
			want: []found{{slower, all,
				"Median time of the latest 8 requests: 10m0s. Of the 5 before them: 5m0s."}},
		},
		{
			name:     "another model is named",
			requests: numbered(some(8, by("opus", "claude/review", 1_000_000)), some(5, by("sonnet", "claude/review", 500_000))),
			want: []found{{dearer, all,
				"Median cost of the latest 8 requests: $1.00. Of the 5 before them: $0.50." +
					" Models of the latest: opus. Before: sonnet."}},
		},
		{
			name:     "another implementation is named",
			requests: numbered(some(8, by("opus", "codex/review", 1_000_000)), some(5, by("opus", "claude/review", 500_000))),
			want: []found{{dearer, all,
				"Median cost of the latest 8 requests: $1.00. Of the 5 before them: $0.50." +
					" Implementations of the latest: codex/review. Before: claude/review."}},
		},
		{
			name: "the most frequent first and then by their words",
			requests: numbered(
				some(6, dear, task(write, ran(time.Minute, 1_000_000))),
				some(2, cheap, task(write, ran(time.Minute, 1_000_000))),
				some(5, cheap, task(write, ran(time.Minute, 500_000))),
			),
			want: []found{
				{"change.WriteChange costs much more than before", all,
					"Median cost of the latest 8 requests: $1.00. Of the 5 before them: $0.50."},
				{dearer, "r0 r1 r2 r3 r4 r5",
					"Median cost of the latest 8 requests: $1.00. Of the 5 before them: $0.50."},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			counts := func(what, request string) bool {
				return test.repaired == 0 || what != dearer ||
					slices.ContainsFunc(test.requests[:test.repaired], func(r findings.Request) bool { return r.ID == request })
			}
			// Maps are read in another order each time.
			for range 20 {
				var got []found
				for _, f := range findings.Find(test.requests, counts) {
					if f.Id != "" {
						t.Fatalf("the ID is for the caller to set, not %q", f.Id)
					}
					got = append(got, found{f.What, strings.Join(f.Requests, " "), f.Latest})
				}
				if !slices.Equal(got, test.want) {
					t.Fatalf("got %q, want %q", got, test.want)
				}
			}
		})
	}
}
