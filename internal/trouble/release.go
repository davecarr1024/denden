package trouble

import (
	"cmp"
	"slices"
	"strings"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/build"
)

// taken is how long a release has to reach every worker.
const taken = 30 * time.Minute

// back begins the key of a version that was tried and not kept.
const back = "release|back|"

// Release is what Den runs now.
type Release struct {
	// Commit is what the server was built from.
	Commit string
	// Since is when it started.
	Since time.Time
}

// Released adds to the cases of Find a worker that still takes work with an older
// program, and gives a trouble that came with the release a title that says so. That
// takes two failures, because one says too little.
func (r Release) Released(cases []Case, tasks []*taskv1.Task, now time.Time) []Case {
	if r.Commit == "" || r.Commit == build.Unknown {
		return cases
	}
	before := map[string]bool{}
	came := map[string]int{}               // How often each cause came up in the last day.
	latest := map[string]*taskv1.Attempt{} // Of each implementation.
	task := map[string]string{}
	for _, t := range tasks {
		for _, a := range t.Attempts {
			if a.Build != r.Commit && brokeOrHandedBack(a) {
				before[cause(a.Explanation)] = true
			}
			if a.EndedAt != nil && now.Sub(a.EndedAt.AsTime()) < recent && brokeOrHandedBack(a) {
				came[cause(a.Explanation)]++
			}
			if a.StartedAt.AsTime().After(latest[a.Implementation].GetStartedAt().AsTime()) {
				latest[a.Implementation], task[a.Implementation] = a, t.Id
			}
		}
	}
	for i, c := range cases {
		if rest, ok := strings.CutPrefix(c.Key, causePrefix); ok {
			if _, why, _ := strings.Cut(rest, "|"); came[why] > 1 && !before[why] {
				cases[i].Title, cases[i].New = "New since the last release: "+c.Title, true
			}
		}
	}
	for name, a := range latest {
		// Without a build it was a person's, or a program that nobody released.
		if a.Build != r.Commit && a.Build != "" && a.Build != build.Unknown &&
			now.Sub(a.StartedAt.AsTime()) < recent && a.StartedAt.AsTime().After(r.Since.Add(taken)) {
			key := "release|old|" + name
			cases = append(cases, Case{Key: key, Title: "The last release did not reach " + name, Task: task[name], Phone: needsOwner(key)})
		}
	}
	slices.SortFunc(cases, func(a, b Case) int { return cmp.Or(cmp.Compare(a.Key, b.Key), cmp.Compare(a.Task, b.Task)) })
	return cases
}
