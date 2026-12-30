package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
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
	Unread  int      `json:"not_looked_at,omitempty"`
}

// watcher remembers what it has said.
type watcher struct {
	tasks func(context.Context, *taskv1.ListRequest) (*taskv1.ListResponse, error)
	out   io.Writer
	now   func() time.Time

	said map[string]standing
	// open holds the requests that were last seen unfinished.
	open map[string]bool
	// ended holds the root tasks that the last look listed as ended. It is nil
	// before the first.
	ended        map[string]bool
	disconnected bool
	partial      []string
	// unread is how many requests the last partial or covered line was about.
	unread int
	// looks counts the looks at trees, and turns holds at which of them each
	// request that is to be read was last tried.
	looks int
	turns map[string]int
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
		out: c.Out, now: c.Now, said: map[string]standing{}, open: map[string]bool{},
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
	// What is no longer open was reported, and is forgotten once it is not listed
	// as ended, which would say it again.
	maps.DeleteFunc(w.said, func(id string, _ standing) bool { return !w.open[id] && !finished[id] })
	for _, t := range slices.Backward(ended.Tasks) {
		if fromRequest(t.Id) {
			w.report(t, []*taskv1.Task{t}, ended.ReadAt.AsTime())
		}
	}

	unread := w.trees(ctx, listed, finished)
	if unread > 0 {
		partial = append(partial, "requests_unread")
	}
	if ctx.Err() == nil && (unread != w.unread || !slices.Equal(partial, w.partial)) {
		w.partial, w.unread = partial, unread
		if len(partial) == 0 {
			w.emit(watched{Event: "covered"})
		} else {
			w.emit(watched{Event: "partial", Reasons: partial, Unread: unread})
		}
	}
}

// trees reads the unfinished requests with all their tasks, because a child can
// change while its root does not. Those not tried for longest come first, so that
// each gets a turn. It returns how many it did not look at.
func (w *watcher) trees(ctx context.Context, listed []*taskv1.Task, finished map[string]bool) (unread int) {
	among := map[string]bool{}
	var found []string
	for _, t := range listed {
		if fromRequest(t.Id) && !finished[t.Id] {
			among[t.Id] = true
			found = append(found, t.Id)
		}
	}
	// Among equal turns, one that was unfinished and is in neither list is read
	// first: being absent does not say what became of it.
	var read []string
	for _, id := range slices.Sorted(maps.Keys(w.open)) {
		if !among[id] && !finished[id] {
			read = append(read, id)
		}
	}
	read = append(read, found...)
	// Only the turns of these are kept. One that was never tried has the turn 0.
	turns := make(map[string]int, len(read))
	for _, id := range read {
		turns[id] = w.turns[id]
	}
	w.turns = turns
	w.looks++
	slices.SortStableFunc(read, func(a, b string) int { return cmp.Compare(turns[a], turns[b]) })
	unread = max(len(read)-treeReads, 0)
	for _, id := range read[:min(len(read), treeReads)] {
		turns[id] = w.looks
		tree, err := w.tasks(ctx, &taskv1.ListRequest{Root: id})
		if ctx.Err() != nil {
			return unread
		}
		at := slices.IndexFunc(tree.GetTasks(), func(t *taskv1.Task) bool { return t.Id == id })
		if err != nil || at < 0 {
			unread++
			continue
		}
		w.report(tree.Tasks[at], tree.Tasks, tree.ReadAt.AsTime())
	}
	return unread
}

// report says where a request stands, if that is new. The time is the server's, by
// which its timed waits are judged.
func (w *watcher) report(root *taskv1.Task, tree []*taskv1.Task, readAt time.Time) {
	now := stand(root, tree, readAt)
	if task.Final(root.State) {
		delete(w.open, root.Id)
	} else {
		w.open[root.Id] = true
	}
	if w.said[root.Id] == now {
		return
	}
	w.said[root.Id] = now
	w.emit(watched{Event: "request", Root: root.Id, State: now.state, Wait: now.wait, Task: now.task})
}

// How directly a request waits on a task, the most directly first. This is the
// order of `/denden status`, in internal/ask/status.go.
const (
	waitRunning = iota
	waitOwner
	waitPlan
	waitAnotherPlan
	waitClaude
	waitCodex
	waitPostponed
	waitReady
	waitExpired
	waitBudget
	waitServer
	// waitNone is a task that says nothing: it waits for other tasks.
	waitNone
)

// waitOf ranks a task that is not final, and names its wait. A running task is no
// wait.
func waitOf(t *taskv1.Task, now time.Time) (rank int, name string) {
	switch {
	case t.Stalled:
		return waitServer, "other_server"
	case t.State == taskv1.State_STATE_RUNNING:
		if n := len(t.Attempts); n > 0 && t.Attempts[n-1].Deadline.AsTime().After(now) {
			return waitRunning, ""
		}
		return waitExpired, ""
	case t.State != taskv1.State_STATE_READY:
		return waitNone, ""
	case t.Human:
		return waitOwner, "owner"
	case t.MonthlyHeldMicrodollars > 0:
		return waitBudget, "monthly_budget"
	case t.UnaffordableMicrodollars > 0:
		return waitBudget, "budget"
	case task.PlanWindow(t):
		switch at := task.FirstPlanRetry(t); {
		case at.IsZero():
			return waitAnotherPlan, "plan_timer"
		case at.After(now):
			return waitPlan, "plan_timer"
		}
	case t.NotBefore.AsTime().After(now):
		switch {
		case t.WaitingFor == "the Claude usage limit to reset":
			return waitClaude, "timer"
		case t.WaitingFor == "the Codex usage limit to reset",
			strings.HasPrefix(t.WaitingFor, "the ChatGPT plan to refresh, because Denden stops at "):
			return waitCodex, "timer"
		default:
			return waitPostponed, "timer"
		}
	}
	return waitReady, "queued"
}

// stand sums up a request from its tasks. It takes no text from them.
func stand(root *taskv1.Task, tree []*taskv1.Task, now time.Time) standing {
	said := standing{state: show.StateName(root.State)}
	if task.Final(root.State) {
		if root.State == taskv1.State_STATE_FAILED {
			said.task = root.Id
			// A worker can name the cause, so only a task of this request is taken.
			if cause := root.Outcome.GetFailure().GetCause(); strings.HasPrefix(cause, root.Id+"/") {
				said.task = cause
			}
		}
		return said
	}
	best := waitNone
	for _, t := range tree {
		if task.Final(t.State) {
			continue
		}
		if rank, name := waitOf(t, now); rank < best {
			best, said.wait, said.task = rank, name, t.Id
		}
	}
	return said
}
