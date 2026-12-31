package pages

// Below the record of who helped, the page Bootstrap says what is happening
// now. It has the names and the states of the world, and decides none anew.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// nowWait is how long what is happening may hold up the rest of the page.
	nowWait = time.Second
	// nowLines is how many open requests have a line.
	nowLines = 7
	// nowSince is how far back the ended requests go.
	nowSince = 24 * time.Hour
	// endedListed is how many ended requests one view lists for all but the time
	// lost.
	endedListed = 200
)

// onceReader reads the open requests, each tree and each history at most once for
// one view of a page, also one that cannot be read.
type onceReader struct {
	p         pages
	trees     map[string]treeRead
	histories map[string]historyRead
	open      *treeRead
	over      *treeRead
}

type treeRead struct {
	listed *taskv1.ListResponse
	err    error
}

type historyRead struct {
	changes []*taskv1.Transition
	err     error
}

func (p pages) once() *onceReader {
	return &onceReader{p: p, trees: map[string]treeRead{}, histories: map[string]historyRead{}}
}

func (o *onceReader) tree(ctx context.Context, root string) (*taskv1.ListResponse, error) {
	read, ok := o.trees[root]
	if !ok {
		read.listed, read.err = o.p.list(ctx, &taskv1.ListRequest{Root: root})
		if read.err != nil {
			// The error itself may hold an address.
			o.p.log.ErrorContext(ctx, "a tree could not be read", "code", connect.CodeOf(read.err))
		}
		o.trees[root] = read
	}
	return read.listed, read.err
}

// unfinished lists the open requests.
func (o *onceReader) unfinished(ctx context.Context) (*taskv1.ListResponse, error) {
	if o.open == nil {
		o.open = &treeRead{}
		o.open.listed, o.open.err = o.p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED})
	}
	return o.open.listed, o.open.err
}

// ended lists the requests that ended, those that changed last first.
func (o *onceReader) ended(ctx context.Context) (*taskv1.ListResponse, error) {
	if o.over == nil {
		o.over = &treeRead{}
		o.over.listed, o.over.err = o.p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: endedListed})
	}
	return o.over.listed, o.over.err
}

func (o *onceReader) history(ctx context.Context, root string) ([]*taskv1.Transition, error) {
	read, ok := o.histories[root]
	if !ok {
		response, err := o.p.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
		if err != nil {
			o.p.log.ErrorContext(ctx, "a history could not be read", "code", connect.CodeOf(err))
			read.err = err
		} else {
			read.changes = response.Msg.Transitions
		}
		o.histories[root] = read
	}
	return read.changes, read.err
}

// request reads the whole request of a root, if it can have more than the root.
// Only an attempt can submit a child.
func (o *onceReader) request(ctx context.Context, root *taskv1.Task, readAt time.Time) (request, bool) {
	tasks := []*taskv1.Task{root}
	if len(root.Attempts) > 0 {
		listed, err := o.tree(ctx, root.Id)
		if err != nil {
			return request{}, false
		}
		tasks, readAt = listed.Tasks, listed.ReadAt.AsTime()
	}
	r := arrange(root.Id, "", tasks, readAt)
	return r, r.Root != nil && r.Root.Id == root.Id
}

// nowPart is what is happening now, and what ended lately.
type nowPart struct {
	// Unread says that the open requests cannot be read.
	Unread bool
	// Idle says that nothing runs, and More counts the open requests with no line.
	Idle        bool
	Open, Ended []nowLine
	More        int
	// Short says that more may have ended lately than the reading reaches.
	Short bool
}

// nowLine is a request. An open one has the task that says where it stands, and
// an ended one what it came to.
type nowLine struct {
	ID, Name string
	// Listed says that the list of changes below has the request, and Twin that
	// another line has the name.
	Listed, Twin bool
	// Unread says that where it stands, or when it ended, cannot be read.
	Unread bool
	Node   *node
	Result string
	// rank puts what waits for the owner first, then what runs.
	rank    int
	running bool
	ended   time.Time
}

// now says what is happening. The list of the requests that changed last is the
// one that the list of changes has read.
func (o *onceReader) now(ctx context.Context, listed *taskv1.ListResponse, rows []changeRow) nowPart {
	ctx, cancel := context.WithTimeout(ctx, nowWait)
	defer cancel()
	part := nowPart{}
	o.openNow(ctx, &part)
	o.endedNow(ctx, listed, &part)
	below := map[string]bool{}
	for _, row := range rows {
		below[row.Task.Id] = true
	}
	names := map[string]int{}
	for _, lines := range [][]nowLine{part.Open, part.Ended} {
		for i := range lines {
			lines[i].Listed = below[lines[i].ID]
			names[lines[i].Name]++
		}
	}
	for _, lines := range [][]nowLine{part.Open, part.Ended} {
		for i := range lines {
			lines[i].Twin = names[lines[i].Name] > 1
		}
	}
	return part
}

// lineOf names a request that may not be readable as a whole.
func lineOf(root *taskv1.Task) nowLine {
	return nowLine{ID: root.Id, Name: cmp.Or(beginning(textOf(root)), taskWords(root.Contract))}
}

// openNow reads the trees of only those open requests that have a line.
func (o *onceReader) openNow(ctx context.Context, part *nowPart) {
	listed, err := o.unfinished(ctx)
	if err != nil {
		part.Unread = true
		return
	}
	roots := slices.DeleteFunc(slices.Clone(listed.Tasks), func(t *taskv1.Task) bool { return task.Final(t.State) })
	runs := false
	// With more than have a line, two lists say which come first.
	if len(roots) > nowLines {
		asking, errAsking := o.rootsWith(ctx, &taskv1.ListRequest{WaitingForPerson: true}, "asks")
		running, errRunning := o.rootsWith(ctx, &taskv1.ListRequest{State: taskv1.State_STATE_RUNNING}, "lit")
		if errAsking != nil || errRunning != nil {
			part.Unread = true
			return
		}
		rank := func(t *taskv1.Task) int {
			switch {
			case asking[t.Id]:
				return 0
			case running[t.Id]:
				return 1
			}
			return 2
		}
		slices.SortStableFunc(roots, func(a, b *taskv1.Task) int { return cmp.Compare(rank(a), rank(b)) })
		runs = len(running) > 0
		part.More, roots = len(roots)-nowLines, roots[:nowLines]
	}
	unknown := false
	for _, root := range roots {
		line := o.openLine(ctx, root, listed.ReadAt.AsTime())
		runs = runs || line.running
		// Where there are more, the list of what runs has said it already.
		unknown = unknown || line.Unread && part.More == 0
		part.Open = append(part.Open, line)
	}
	slices.SortStableFunc(part.Open, func(a, b nowLine) int { return cmp.Compare(a.rank, b.rank) })
	part.Idle = !runs && !unknown
}

// rootsWith returns the requests of the listed tasks that have a sign.
func (o *onceReader) rootsWith(ctx context.Context, asked *taskv1.ListRequest, look string) (map[string]bool, error) {
	listed, err := o.p.list(ctx, asked)
	if err != nil {
		return nil, err
	}
	roots := map[string]bool{}
	for _, t := range listed.Tasks {
		if signOf(task.NewTree(t), t, listed.ReadAt.AsTime()).Look == look {
			roots[task.Root(t.Id)] = true
		}
	}
	return roots, nil
}

func (o *onceReader) openLine(ctx context.Context, root *taskv1.Task, readAt time.Time) nowLine {
	line := lineOf(root)
	r, ok := o.request(ctx, root, readAt)
	if !ok {
		line.Unread, line.rank = true, 3
		return line
	}
	line.Name, line.running = r.name(), r.Running > 0
	r.findAwaited()
	switch {
	case r.Asking > 0:
		line.Node = r.Asks[0]
	case r.Running > 0:
		line.rank = 1
		for _, n := range r.All { // The latest is the one furthest down.
			if n.Sign.Look == "lit" {
				line.Node = n
			}
		}
	default:
		line.rank, line.Node = 2, cmp.Or(r.Awaited, r.Root)
	}
	return line
}

// endedNow reads the requests that ended and changed last, as many as the world
// does. A request has no transition after its latest one, so those behind one
// that last changed before the day changed before it too.
func (o *onceReader) endedNow(ctx context.Context, listed *taskv1.ListResponse, part *nowPart) {
	readAt := listed.ReadAt.AsTime()
	from := readAt.Add(-nowSince)
	short, undated, read := len(listed.Tasks) > tableRows, false, 0
	for _, root := range listed.Tasks[:min(len(listed.Tasks), tableRows)] {
		if !task.Final(root.State) {
			continue
		}
		if read == recentRequests {
			short = true
			break
		}
		read++
		line := lineOf(root)
		changes, err := o.history(ctx, root.Id)
		if err != nil {
			line.Unread, line.Result = true, cameTo(root)
			part.Ended = append(part.Ended, line)
			continue
		}
		var latest time.Time
		for _, change := range changes {
			at := change.At.AsTime()
			if change.Task == root.Id && task.Final(change.To) {
				line.ended = at
			}
			if at.After(latest) {
				latest = at
			}
		}
		if !latest.IsZero() && latest.Before(from) {
			short = false
			break
		}
		undated = undated || line.ended.IsZero()
		if line.ended.IsZero() || line.ended.Before(from) {
			continue
		}
		if r, ok := o.request(ctx, root, readAt); ok {
			line.Name = r.name()
		}
		line.Result = cameTo(root)
		part.Ended = append(part.Ended, line)
	}
	part.Short = short || undated
	slices.SortStableFunc(part.Ended, func(a, b nowLine) int { return b.ended.Compare(a.ended) })
}

// cameTo says in plain words what an ended request came to.
func cameTo(t *taskv1.Task) string {
	if t.State != taskv1.State_STATE_SUCCEEDED {
		reason := cmp.Or(beginning(t.Outcome.GetFailure().GetExplanation()), "no reason was recorded")
		return fmt.Sprintf("ended without a result, %s: %s", show.StateName(t.State), reason)
	}
	if said := cameOf(t); said != "" {
		return said
	}
	developed := &changev1.Developed{}
	if t.Outcome.GetValue().UnmarshalTo(developed) == nil {
		if end, ok := developed.End.(*changev1.Developed_Stopped_); ok {
			return "ended without a result: " + whyStopped(end.Stopped)
		}
		return "ended without a result: no pull request was opened"
	}
	if t.Contract == develop.DevelopChange.Name || t.Contract == propose.Propose.Name {
		return "ended well, and what it came to cannot be read"
	}
	return "ended well without a change"
}

// cameOf is what came of a request that succeeded, where the line of an ended
// request and the sentence of How It Went say it in the same words, but for the
// findings of a review, which How It Went names. It is "" for any other, which
// each of them says its own way.
func cameOf(t *taskv1.Task) string {
	// A result of an unknown type, or a damaged one, says nothing: what does not
	// unpack is only half filled.
	message, err := t.Outcome.GetValue().UnmarshalNew()
	if err != nil {
		return ""
	}
	switch m := message.(type) {
	case *changev1.Developed:
		if commit := m.Landing.GetCommit(); commit != "" {
			return fmt.Sprintf("landed as %.12s", commit)
		}
		if end, ok := m.End.(*changev1.Developed_PullRequest); ok {
			return leftForPerson(end.PullRequest)
		}
	case *changev1.Landing:
		if m.Commit != "" {
			return fmt.Sprintf("landed as %.12s", m.Commit)
		}
		return "left for a person to land"
	case *proposalv1.Decided:
		switch {
		case m.Proposal.GetQuestion() != "":
			return "ended well without a change: Denden did not understand the request"
		case !m.Approved:
			return "ended well without a change: the proposal was not approved"
		}
		steps := len(m.Proposal.GetSteps())
		return fmt.Sprintf("the proposal was answered with yes, with %d %s", steps, plural(steps, "step"))
	default:
		if t.Contract == review.ReviewChange.Name {
			return "ended well without a change: the review gave its findings"
		}
	}
	return ""
}

func leftForPerson(pull *changev1.PullRequest) string {
	return fmt.Sprintf("left for a person to land: pull request #%d", pull.GetNumber())
}

// whyStopped is why the work on a change stopped without a pull request.
func whyStopped(why changev1.Developed_Stopped) string {
	return cmp.Or(stoppedWords[why], "for a reason that this program does not know")
}
