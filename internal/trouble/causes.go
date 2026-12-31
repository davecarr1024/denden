package trouble

import (
	"fmt"
	"strings"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// causePrefix begins the key of a cause. After it come the request that it
	// happened to last, and the cause.
	causePrefix = "cause|"
	// overPrefix begins the key of a case that is over. It is shown and nothing more.
	overPrefix = "over|"
	// unasked is added to the title of a lost request with no sign that it is over.
	unasked = ". Den can't tell whether somebody asked again"
	// askedAgainLine begins the line by which a request says which one it repeats.
	askedAgainLine = "Again: "
)

// plainly are the causes that this repository words itself.
var plainly = []struct{ says, title string }{
	{"too large to review", "A change was too large to review"},
	{"if the request names it", "A change needed a file that the request does not name"},
	{"part of the test harness", "A change needed the test harness, which is closed to it"},
	{"changes nothing", "A patch changed nothing"},
	{"the fix of a failed check changed nothing", "The fix of a failed check changed nothing"},
	{"would cost more than one attempt", "An answer would have cost too much"},
	{"the project cannot be read", "The project's documents could not be read"},
	{"cannot read project knowledge", "The project's documents could not be read"},
	{"project documents are incomplete", "The project's documents could not be read"},
}

// doer is an implementation at work on a contract. An upgrade can carry work to a new
// version of it, so the version does not tell them apart.
type doer struct{ contract, implementation string }

// failures are the failed attempts of one doer with one cause.
type failures struct {
	tasks map[string]bool
	last  time.Time
	// undone says that one of the tasks came to nothing and nothing shows that it was
	// made up for. What works for others does not show that it works for that one.
	undone bool
}

// gathered is what is known of one cause.
type gathered struct {
	count int
	// lost says that a request was lost by it, and unsigned that one of those has
	// no sign that it is over.
	lost, unsigned bool
	// open holds the failed attempts that only later work can show to be over.
	open map[doer]*failures
	// last is the request that it happened to last, and at is when.
	last string
	at   time.Time
}

func (g *gathered) came(request string, at time.Time) {
	if at.After(g.at) || at.Equal(g.at) && request > g.last {
		g.last, g.at = request, at
	}
}

// byCause returns the cases of the requests that ended without a result, and of
// the attempts that broke. A request that was started in Den has a case of its
// own, and all else is put together by cause.
func byCause(tasks []*taskv1.Task, ended map[string]time.Time, now time.Time) []Case {
	signs := readSigns(tasks)
	causes := map[string]*gathered{}
	of := func(why string) *gathered {
		if causes[why] == nil {
			causes[why] = &gathered{open: map[doer]*failures{}}
		}
		return causes[why]
	}
	var cases []Case
	own := map[string]bool{}      // The requests that have a case of their own.
	lost := map[string]string{}   // The cause of each other lost request.
	replaced := map[string]bool{} // Those that a newer one took the place of.
	for _, t := range tasks {
		why, ok := endedWithout(t)
		if !ok {
			continue
		}
		at, known := ended[t.Id]
		if !known && !owners(t.Id) {
			// Its history cannot be read, so nothing shows that its cause is over.
			of(why).unsigned = true
		}
		if !known || now.Sub(at) >= recent {
			continue
		}
		newer := signs.replaced(t, at)
		over := newer || signs.reviewed(t, at) || signs.askedAgain(t.Id, at)
		if owners(t.Id) {
			own[t.Id] = true
			c := Case{Key: "ended|" + t.Id, Title: fmt.Sprintf("Request %s ended without a result: %s", t.Id, why), Task: t.Id}
			if over {
				c.Key = overPrefix + c.Key
			} else {
				c.Title += unasked
			}
			c.Phone = needsOwner(c.Key)
			cases = append(cases, c)
			continue
		}
		lost[t.Id], replaced[t.Id] = why, newer
		g := of(why)
		g.lost, g.unsigned = true, g.unsigned || !over
		g.came(t.Id, at)
	}
	counted := map[string]bool{} // The lost requests with an attempt of their cause.
	for _, t := range tasks {
		request := task.Root(t.Id)
		if own[request] {
			continue
		}
		for _, a := range t.Attempts {
			if a.EndedAt == nil || now.Sub(a.EndedAt.AsTime()) >= recent || !brokeOrHandedBack(a) {
				continue
			}
			why, at := cause(a.Explanation), a.EndedAt.AsTime()
			g := of(why)
			g.count++
			g.came(request, at)
			if lost[request] == why {
				counted[request] = true
			}
			if replaced[request] {
				continue
			}
			d := doer{t.Contract, a.Implementation}
			f := g.open[d]
			if f == nil {
				f = &failures{tasks: map[string]bool{}}
				g.open[d] = f
			}
			f.tasks[t.Id] = true
			_, isLost := lost[request] // Then the signs for the request count for its steps.
			f.undone = f.undone || unfinished(t) || t.State == taskv1.State_STATE_FAILED && !isLost
			if at.After(f.last) {
				f.last = at
			}
		}
	}
	// A lost request counts at least once.
	for request, why := range lost {
		if !counted[request] {
			causes[why].count++
		}
	}
	for why, g := range causes {
		if !g.lost && g.count < 2 {
			continue
		}
		over := !g.unsigned
		for d, f := range g.open {
			over = over && signs.workedSince(d, f)
		}
		what := why
		for _, p := range plainly {
			if strings.Contains(why, p.says) {
				what = p.title
				break
			}
		}
		times := "once"
		if g.count > 1 {
			times = fmt.Sprintf("%d times", g.count)
		}
		c := Case{Key: causePrefix + g.last + "|" + why, Task: g.last,
			Title: fmt.Sprintf("%s (%s in the last day, last in request %s)", what, times, g.last)}
		switch {
		case over:
			c.Key = overPrefix + c.Key
		case g.unsigned:
			c.Title += unasked
		}
		c.Phone = needsOwner(c.Key)
		cases = append(cases, c)
	}
	return cases
}

// signs is what some tasks show to be over.
type signs struct {
	tasks []*taskv1.Task
	// finished is when the last attempt that succeeded in a task, or below it, ended.
	finished map[string]time.Time
	// done holds when each doer finished each task.
	done map[doer]map[string]time.Time
	// again is when a request was last asked again.
	again map[string]time.Time
}

func readSigns(tasks []*taskv1.Task) signs {
	s := signs{tasks: tasks, finished: map[string]time.Time{}, done: map[doer]map[string]time.Time{}, again: map[string]time.Time{}}
	for _, t := range tasks {
		for _, a := range t.Attempts {
			succeeded := a.State == taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED || a.State == taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
			if !succeeded || a.EndedAt == nil {
				continue
			}
			at, d := a.EndedAt.AsTime(), doer{t.Contract, a.Implementation}
			if s.done[d] == nil {
				s.done[d] = map[string]time.Time{}
			}
			if at.After(s.done[d][t.Id]) {
				s.done[d][t.Id] = at
			}
			for id := t.Id; id != ""; id = task.Owner(id) {
				if at.After(s.finished[id]) {
					s.finished[id] = at
				}
			}
		}
		if t.Id != task.Root(t.Id) || t.SubmittedAt == nil {
			continue
		}
		for _, line := range strings.Split(asked(t), "\n") {
			// A form of a browser ends its lines with both characters.
			if id, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), askedAgainLine); ok && t.SubmittedAt.AsTime().After(s.again[id]) {
				s.again[id] = t.SubmittedAt.AsTime()
			}
		}
	}
	return s
}

// asked is the text of a change or of a proposal, and "" for any other task.
func asked(t *taskv1.Task) string {
	switch t.Contract {
	case develop.DevelopChange.Name:
		in := &changev1.DevelopChangeRequest{}
		if t.GetInput().UnmarshalTo(in) == nil {
			return in.GetRequest().GetText()
		}
	case propose.Propose.Name:
		in := &proposalv1.ProposeRequest{}
		if t.GetInput().UnmarshalTo(in) == nil {
			return in.Wish
		}
	}
	return ""
}

func (s signs) askedAgain(id string, failed time.Time) bool { return s.again[id].After(failed) }

// reviewed reports whether a lost review was made up for by a later one.
func (s signs) reviewed(lost *taskv1.Task, failed time.Time) bool {
	// The base counts too: a review of only the last part of a change has the same head.
	type change struct{ repository, base, head string }
	of := func(t *taskv1.Task) change {
		in := &reviewv1.ReviewChangeRequest{}
		if t.Contract != review.ReviewChange.Name || t.GetInput().UnmarshalTo(in) != nil {
			return change{}
		}
		return change{in.GetChange().GetRepository(), in.GetChange().GetBase(), in.GetChange().GetHead()}
	}
	wanted := of(lost)
	if wanted.repository == "" || wanted.base == "" || wanted.head == "" {
		return false
	}
	for _, t := range s.tasks {
		if t.State != taskv1.State_STATE_SUCCEEDED || !s.finished[t.Id].After(failed) {
			continue
		}
		if of(t) == wanted {
			return true
		}
	}
	return false
}

// replacing is how the names begin of the requests of which only the newest
// matters: a reading of documents, a record of help, and a choice. It is "" for
// any other request, such as the change of a choice.
func replacing(id string) string {
	if id != task.Root(id) || strings.HasSuffix(id, "-change") {
		return ""
	}
	for _, begins := range []string{"docs-", "help-", "next-"} {
		if strings.HasPrefix(id, begins) {
			return begins
		}
	}
	return ""
}

// replaced reports whether a newer request succeeded in the place of a lost one.
func (s signs) replaced(lost *taskv1.Task, failed time.Time) bool {
	family := replacing(lost.Id)
	if family == "" || lost.SubmittedAt == nil {
		return false
	}
	for _, t := range s.tasks {
		if t.Contract == lost.Contract && replacing(t.Id) == family && t.State == taskv1.State_STATE_SUCCEEDED &&
			t.SubmittedAt != nil && t.SubmittedAt.AsTime().After(lost.SubmittedAt.AsTime()) && s.finished[t.Id].After(failed) {
			return true
		}
	}
	return false
}

// unfinished reports whether a task is still to be done, by one worker or another.
func unfinished(t *taskv1.Task) bool {
	switch t.State {
	case taskv1.State_STATE_SUCCEEDED, taskv1.State_STATE_FAILED, taskv1.State_STATE_CANCELLED, taskv1.State_STATE_HANDED_OFF:
		return false
	}
	return true
}

// workedSince reports whether a doer finished, after its last failure, at least as
// many tasks as had failed, and none of those was left undone.
func (s signs) workedSince(d doer, f *failures) bool {
	n := 0
	for _, at := range s.done[d] {
		if at.After(f.last) {
			n++
		}
	}
	return n >= len(f.tasks) && !f.undone
}
