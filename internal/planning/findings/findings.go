// Package findings says what goes wrong again and again in Denden's own record, and which
// kind of task has become much dearer or slower.
package findings

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

const (
	// latestRequests is how many of the latest requests with a contract are compared with
	// those before them.
	latestRequests = 8
	// fewest is how many requests with a number each side needs.
	fewest = 5
)

// Request is one request for a change that has ended.
type Request struct {
	// ID is what a finding calls the request.
	ID string
	// Tasks are all tasks of its tree.
	Tasks []*taskv1.Task
}

// measure is something that a task takes, which can grow.
type measure struct {
	name  string
	worse string
	// floor is by how much a median has to grow at least, whatever its share.
	floor int64
	// of says what one task took, if that is known.
	of   func(*taskv1.Task) (int64, bool)
	show func(int64) string
}

var measures = []measure{
	{
		name: "cost", worse: "costs much more than before", floor: 200_000, of: cost,
		show: func(n int64) string { return fmt.Sprintf("$%.2f", float64(n)/1e6) },
	},
	{
		name: "time", worse: "takes much longer than before", floor: int64(2 * time.Minute), of: duration,
		show: func(n int64) string { return time.Duration(n).Round(time.Second).String() },
	},
}

// side is what one side of a comparison knows of a measure of a contract.
type side struct {
	all      int // How many requests are on this side, with a number or not.
	requests []string
	numbers  []int64 // One for each of the requests.
	models   map[string]bool
	// implementations are those of the attempts, as models are.
	implementations map[string]bool
}

// Find says of which contracts the tasks have become much dearer or slower. The requests
// come with the latest first. The findings come with the most frequent first and then by
// their words. Their ID stays empty: the caller sets it, from what they say is worse.
//
// Counts reports whether a request says how things are now for a finding with these words.
// One that began before a repair does not, so it is only among those compared with.
func Find(requests []Request, counts func(what, request string) bool) []*planningv1.Finding {
	// Each contract has the requests that have it, with only its tasks.
	having := map[string][]Request{}
	for _, request := range requests {
		tasks := map[string][]*taskv1.Task{}
		for _, t := range request.Tasks {
			tasks[t.Contract] = append(tasks[t.Contract], t)
		}
		for contract, its := range tasks {
			having[contract] = append(having[contract], Request{ID: request.ID, Tasks: its})
		}
	}
	var all []*planningv1.Finding
	for contract, with := range having {
		for _, m := range measures {
			what := shortName(contract) + " " + m.worse
			var latest, before []Request
			for _, request := range with {
				if len(latest) < latestRequests && counts(what, request.ID) {
					latest = append(latest, request)
				} else {
					before = append(before, request)
				}
			}
			if f := m.compare(m.side(latest), m.side(before)); f != nil {
				f.What = what
				all = append(all, f)
			}
		}
	}
	slices.SortFunc(all, func(a, b *planningv1.Finding) int {
		return cmp.Or(cmp.Compare(len(b.Requests), len(a.Requests)), cmp.Compare(a.What, b.What))
	})
	return all
}

// shortName turns "denden.review.v1.ReviewService.FindDefects" into "review.FindDefects".
func shortName(contract string) string {
	parts := strings.Split(strings.TrimPrefix(contract, "denden."), ".")
	return parts[0] + "." + parts[len(parts)-1]
}

// side adds up the measure for each request. A task that never ran is nothing. A request is
// left out if none of its tasks ran, or if the measure of one that ran is not known, because
// its sum would be too low.
func (m measure) side(requests []Request) side {
	s := side{all: len(requests), models: map[string]bool{}, implementations: map[string]bool{}}
	for _, request := range requests {
		var sum int64
		ran, known := false, true
		for _, t := range request.Tasks {
			if len(t.Attempts) == 0 {
				continue
			}
			n, ok := m.of(t)
			sum += n
			ran, known = true, known && ok
		}
		if !ran || !known {
			continue
		}
		s.requests = append(s.requests, request.ID)
		s.numbers = append(s.numbers, sum)
		for _, t := range request.Tasks {
			for _, a := range t.Attempts {
				for _, model := range a.Models {
					s.models[model] = true
				}
				if a.Implementation != "" {
					s.implementations[a.Implementation] = true
				}
			}
		}
	}
	return s
}

// compare returns a finding, without its words, if the latest are much worse than those
// before them.
func (m measure) compare(latest, before side) *planningv1.Finding {
	if len(latest.numbers) < fewest || len(before.numbers) < fewest {
		return nil
	}
	now, then := median(latest.numbers), median(before.numbers)
	// At least half as much again, rounded up, and at least the floor more.
	limit := then + max((then+1)/2, m.floor)
	if now < limit {
		return nil
	}
	f := &planningv1.Finding{Latest: fmt.Sprintf("Median %s of %s: %s. Of %s: %s.", m.name,
		latest.counted(fmt.Sprintf("the latest %d requests", latest.all)), m.show(now),
		before.counted(fmt.Sprintf("the %d before them", before.all)), m.show(then))}
	f.Latest += differing("Models", latest.models, before.models)
	f.Latest += differing("Implementations", latest.implementations, before.implementations)
	for i, n := range latest.numbers {
		if n >= limit {
			f.Requests = append(f.Requests, latest.requests[i])
		}
	}
	return f
}

// counted says how many of the requests of a side, which are them, a median stands for.
func (s side) counted(them string) string {
	if len(s.numbers) < s.all {
		return fmt.Sprintf("%d of %s", len(s.numbers), them)
	}
	return them
}

// differing names what answered on each side, if that is not the same.
func differing(kind string, latest, before map[string]bool) string {
	if maps.Equal(latest, before) {
		return ""
	}
	named := func(names map[string]bool) string {
		return cmp.Or(strings.Join(slices.Sorted(maps.Keys(names)), ", "), "none reported")
	}
	return fmt.Sprintf(" %s of the latest: %s. Before: %s.", kind, named(latest), named(before))
}

func median(numbers []int64) int64 {
	sorted := slices.Sorted(slices.Values(numbers))
	return (sorted[(len(sorted)-1)/2] + sorted[len(sorted)/2]) / 2
}

// cost is what the reported usage of all attempts of a task adds up to, however they ended.
// It is not known if one of them reported none.
func cost(t *taskv1.Task) (sum int64, known bool) {
	for _, a := range t.Attempts {
		if a.Usage == nil {
			return 0, false
		}
		sum += a.Usage.Microdollars
	}
	return sum, true
}

// duration goes from the start of the first attempt of a task to the end of its last one,
// so that waiting between postponed attempts counts.
func duration(t *taskv1.Task) (int64, bool) {
	if t.State == taskv1.State_STATE_CANCELLED || len(t.Attempts) == 0 {
		return 0, false
	}
	start, end := t.Attempts[0].StartedAt, t.Attempts[len(t.Attempts)-1].EndedAt
	if start == nil || end == nil {
		return 0, false
	}
	return int64(end.AsTime().Sub(start.AsTime())), true
}
