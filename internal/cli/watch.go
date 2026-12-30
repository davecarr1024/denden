package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

// The bounds of watching.
const (
	watchEvery = 10 * time.Second
	minEvery   = 2 * time.Second
	maxEvery   = 5 * time.Minute
	// readTimeout is how long one read may take.
	readTimeout = 8 * time.Second
	// openRoots and endedRoots are how many root tasks of each kind are listed at a
	// look, those that changed last first.
	openRoots  = 100
	endedRoots = 50
	// treeReads is how many requests are read whole at a look.
	treeReads = 20
)

var (
	stepSuffix = regexp.MustCompile(`-step-[1-9][0-9]*$`)
	askKey     = regexp.MustCompile(`^ask-[0-9]+$`)
)

// fromRequest reports whether a root task has a name of the form that the box of a
// request or a comment on GitHub gives, or that a step of such a proposal has. Anyone
// can submit under such a name, so it says nothing about who did.
func fromRequest(id string) bool {
	id = stepSuffix.ReplaceAllString(id, "")
	return propose.FromBox(id) || askKey.MatchString(id)
}

// standing is what is said about a request. It is said again only once it differs.
type standing struct{ state, wait, task string }

// watched is one line of the log.
type watched struct {
	At      string   `json:"at"`
	Event   string   `json:"event"`
	Root    string   `json:"root,omitempty"`
	State   string   `json:"state,omitempty"`
	Wait    string   `json:"wait,omitempty"`
	Task    string   `json:"task,omitempty"`
	Reasons []string `json:"reasons,omitempty"`
}

// followed is what is remembered about a request.
type followed struct {
	said standing
	// seen holds the IDs of the tasks that its trees have shown.
	seen map[string]bool
	// final reports whether it was last read in a final state.
	final bool
	// turn is the look at which its tree was last asked for, or zero.
	turn int
}

// watcher remembers what it has said.
type watcher struct {
	tasks func(context.Context, *taskv1.ListRequest) (*taskv1.ListResponse, error)
	out   io.Writer
	now   func() time.Time

	// requests holds every request that was found and is not final, and those that
	// are and may still be listed as ended.
	requests map[string]*followed
	// turns counts the looks that read trees.
	turns int
	// ended holds the root tasks that the last look listed as ended. It is nil
	// before the first.
	ended        map[string]bool
	disconnected bool
	partial      []string
	// failed is why a line could not be written.
	failed error
}

// watch says as JSON lines what becomes of requests, until the context ends.
func (c CLI) watch(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("watch", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	every := flags.Duration("every", watchEvery, "")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return ErrUsage
	}
	if *every < minEvery || *every > maxEvery {
		return fmt.Errorf("watch looks every %v to %v", minEvery, maxEvery)
	}
	after := c.After
	if after == nil {
		after = time.After
	}
	w := &watcher{
		tasks: func(ctx context.Context, request *taskv1.ListRequest) (*taskv1.ListResponse, error) {
			ctx, cancel := context.WithTimeout(ctx, readTimeout)
			defer cancel()
			response, err := c.Tasks.List(ctx, connect.NewRequest(request))
			if err != nil {
				return nil, err
			}
			return response.Msg, nil
		},
		out: c.Out, now: c.Now, requests: map[string]*followed{},
	}
	for {
		w.look(ctx)
		if w.failed != nil {
			return w.failed
		}
		select {
		case <-ctx.Done():
			return nil
		case <-after(*every):
		}
	}
}

// emit writes a line, with the time at which it was observed.
func (w *watcher) emit(line watched) {
	if w.failed == nil {
		line.At = w.now().UTC().Format(time.RFC3339)
		w.failed = json.NewEncoder(w.out).Encode(line)
	}
}

// lost says once that the server cannot be read, unless the watch was stopped. The
// error is left out, because it can hold the server's address.
func (w *watcher) lost(ctx context.Context) {
	if ctx.Err() == nil && !w.disconnected {
		w.disconnected = true
		w.emit(watched{Event: "disconnected"})
	}
}

// look reads the server once and says what is new.
func (w *watcher) look(ctx context.Context) {
	unfinished, err := w.tasks(ctx, &taskv1.ListRequest{
		Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED, LastChangedFirst: true, Limit: openRoots + 1,
	})
	if err != nil {
		w.lost(ctx)
		return
	}
	// Read after the unfinished ones, so that what ends in between is in one of the two.
	ended, err := w.tasks(ctx, &taskv1.ListRequest{
		Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: endedRoots,
	})
	if err != nil {
		w.lost(ctx)
		return
	}
	if w.disconnected {
		w.disconnected = false
		w.emit(watched{Event: "recovered"})
	}

	var partial []string
	listed := unfinished.Tasks
	if len(listed) > openRoots {
		listed, partial = listed[:openRoots], append(partial, "open_list_full")
	}

	finished := map[string]bool{}
	overlap := false
	for _, t := range ended.Tasks {
		finished[t.Id] = true
		overlap = overlap || w.ended[t.Id]
	}
	// A full list with nothing from the last one may have pushed some out unseen.
	if w.ended != nil && len(ended.Tasks) == endedRoots && !overlap {
		w.emit(watched{Event: "gap"})
	}
	w.ended = finished
	// A final request that is no longer listed as ended will not be read again. One
	// that ended after the lists were read is in the next one.
	maps.DeleteFunc(w.requests, func(id string, r *followed) bool { return r.final && !finished[id] })
	for _, t := range slices.Backward(ended.Tasks) {
		if fromRequest(t.Id) {
			w.report(t, []*taskv1.Task{t}, ended.ReadAt.AsTime())
		}
	}

	if !w.trees(ctx, listed, finished) {
		partial = append(partial, "requests_unread")
	}
	if ctx.Err() == nil && !slices.Equal(partial, w.partial) {
		w.partial = partial
		if len(partial) == 0 {
			w.emit(watched{Event: "covered"})
		} else {
			w.emit(watched{Event: "partial", Reasons: partial})
		}
	}
}

// request returns what is remembered about a request, which is nothing at first.
func (w *watcher) request(id string) *followed {
	r := w.requests[id]
	if r == nil {
		r = &followed{seen: map[string]bool{}}
		w.requests[id] = r
	}
	return r
}

// trees reads the unfinished requests with all their tasks, because a child can
// change while its root does not. It reports whether it read all of them.
func (w *watcher) trees(ctx context.Context, listed []*taskv1.Task, finished map[string]bool) bool {
	among := map[string]bool{}
	var found []string
	for _, t := range listed {
		if fromRequest(t.Id) && !finished[t.Id] {
			among[t.Id] = true
			found = append(found, t.Id)
			// Remembered from now on, also if its tree cannot be read.
			w.request(t.Id)
		}
	}
	// One that was unfinished and is in neither list is read too: being absent
	// does not say what became of it.
	var read []string
	for _, id := range slices.Sorted(maps.Keys(w.requests)) {
		if !w.requests[id].final && !among[id] && !finished[id] {
			read = append(read, id)
		}
	}
	read = append(read, found...)
	// Those that were not asked for the longest go first, so that all have a turn.
	// Among equals, the absent ones do.
	slices.SortStableFunc(read, func(a, b string) int { return w.requests[a].turn - w.requests[b].turn })
	w.turns++
	all := len(read) <= treeReads
	for _, id := range read[:min(len(read), treeReads)] {
		w.requests[id].turn = w.turns
		tree, err := w.tasks(ctx, &taskv1.ListRequest{Root: id})
		if ctx.Err() != nil {
			return all
		}
		at := slices.IndexFunc(tree.GetTasks(), func(t *taskv1.Task) bool { return t.Id == id })
		if err != nil || at < 0 {
			all = false
			continue
		}
		w.report(tree.Tasks[at], tree.Tasks, tree.ReadAt.AsTime())
	}
	return all
}

// report says where a request stands, if that is new. The time is the server's, by
// which its timed waits are judged.
func (w *watcher) report(root *taskv1.Task, tree []*taskv1.Task, readAt time.Time) {
	r := w.request(root.Id)
	for _, t := range tree {
		r.seen[t.Id] = true
	}
	r.final = task.Final(root.State)
	now := stand(root, tree, r.seen, readAt)
	if r.said == now {
		return
	}
	r.said = now
	w.emit(watched{Event: "request", Root: root.Id, State: now.state, Wait: now.wait, Task: now.task})
}

// The waits of a task that is not final, the one that says most about its request
// first. A running task is no wait.
var waits = []struct {
	name string
	is   func(*taskv1.Task, time.Time) bool
}{
	{"owner", func(t *taskv1.Task, _ time.Time) bool { return ready(t) && t.Human && !t.Stalled }},
	{"", leased},
	{"other_server", func(t *taskv1.Task, _ time.Time) bool { return t.Stalled }},
	{"plan_timer", func(t *taskv1.Task, now time.Time) bool { return task.PlanWindow(t) && t.NotBefore.AsTime().After(now) }},
	{"monthly_budget", func(t *taskv1.Task, _ time.Time) bool { return ready(t) && t.MonthlyHeldMicrodollars > 0 }},
	{"budget", func(t *taskv1.Task, _ time.Time) bool { return ready(t) && t.UnaffordableMicrodollars > 0 }},
	{"timer", func(t *taskv1.Task, now time.Time) bool { return ready(t) && t.NotBefore.AsTime().After(now) }},
	{"queued", func(t *taskv1.Task, _ time.Time) bool { return ready(t) }},
}

func ready(t *taskv1.Task) bool { return t.State == taskv1.State_STATE_READY }

// leased reports whether a task runs: an attempt whose lease is over does not,
// also while that is not yet recorded.
func leased(t *taskv1.Task, now time.Time) bool {
	n := len(t.Attempts)
	return t.State == taskv1.State_STATE_RUNNING && n > 0 && t.Attempts[n-1].Deadline.AsTime().After(now)
}

// stand sums up a request from its tasks. It takes no text from them: a cause is
// taken only if it is the ID of a task that was seen in the request.
func stand(root *taskv1.Task, tree []*taskv1.Task, seen map[string]bool, now time.Time) standing {
	said := standing{state: show.StateName(root.State)}
	if task.Final(root.State) {
		if root.State == taskv1.State_STATE_FAILED {
			said.task = root.Id
			// A worker can name the cause, and put anything there.
			if cause := root.Outcome.GetFailure().GetCause(); seen[cause] {
				said.task = cause
			}
		}
		return said
	}
	for _, wait := range waits {
		for _, t := range tree {
			if !task.Final(t.State) && wait.is(t, now) {
				said.wait, said.task = wait.name, t.Id
				return said
			}
		}
	}
	return said
}
