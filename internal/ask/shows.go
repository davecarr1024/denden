package ask

// A change can be on main and do nothing on Den. So a request can say what will show
// that it works, and the desk looks for that in the tasks, and says on the change's
// pull request what it saw. It asks no model and starts nothing.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// showsMark is the mark of the comment on what was seen.
	showsMark = "shows"
	// showsStart is how a line of a request starts that says what will show that it works.
	showsStart = "Shows:"
	// maxShows is how many such lines of a request count.
	maxShows = 3
	// showsKept is how long after a request ended it is still looked at.
	showsKept = 3 * 24 * time.Hour
	// showsWait is how long after Den first ran a change a line is judged without more.
	showsWait = 24 * time.Hour
	// showsLast is the end of the time that a request is looked at, in which what is
	// still open is said to be so.
	showsLast = time.Hour
	// showsRead is about how many tasks are read for what ran, those of the requests that
	// changed last. The request that reaches it is still read whole.
	showsRead = 1000
	// showsEvery is how long the desk waits after it has looked at every change. It takes
	// other requests meanwhile, such as to cancel one.
	showsEvery = 10 * time.Minute
)

// showState is what the desk remembers about this until it restarts.
type showState struct {
	// next is when it looks again, by the desk's own clock.
	next time.Time
	// ended says when a request ended, which does not change.
	ended map[string]time.Time
	// over holds the tasks of the listed requests in which nothing can change any more, so
	// that they are read once.
	over map[string][]*taskv1.Task
}

var (
	succeedsLine = regexp.MustCompile(`^Shows: (denden(?:\.\w+){3,}) succeeds$`)
	endsLine     = regexp.MustCompile(`^Shows: "(.+)" ends$`)
)

// claim is a line that says what will show that a change works: that a task of a
// contract succeeds, or that no attempt fails with some words.
type claim struct{ line, contract, words string }

// claims returns the lines of a request that count, and the first that starts like one
// and cannot be read.
func claims(text string) (found []claim, unreadable string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if !strings.HasPrefix(line, showsStart) {
			continue
		}
		c := claim{line: line}
		succeeds, ends := succeedsLine.FindStringSubmatch(line), endsLine.FindStringSubmatch(line)
		switch {
		case succeeds != nil:
			c.contract = succeeds[1]
		case ends != nil && len(strings.Fields(ends[1])) >= 3:
			c.words = spaced(ends[1])
		default:
			if unreadable == "" {
				unreadable = line
			}
			continue
		}
		if len(found) < maxShows {
			found = append(found, c)
		}
	}
	return found, unreadable
}

// checkable is a text without the lines that start as one that says what will show that
// a change works, and for which nothing could be looked up.
func checkable(text string) string {
	return strings.Join(slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool {
		found, unreadable := claims(line)
		if len(found) == 0 || found[0].contract == "" {
			return unreadable != ""
		}
		_, err := contract.Find(found[0].contract)
		return err != nil
	}), "\n")
}

// spaced puts one space between the words of a text, so that a line break in an
// explanation does not hide them.
func spaced(text string) string { return strings.Join(strings.Fields(text), " ") }

// checkShows says of each change that ended a short while ago whether it was seen to
// work, once that is known of every line. It waits as long after a failure, because what
// takes too long now does so at the next look too.
func (d Desk) checkShows(ctx context.Context, me string, said func(string, request) bool) error {
	now := d.Now()
	if now.Before(d.shown.next) {
		return nil
	}
	d.shown.next = now.Add(showsEvery)
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recent}))
	if err != nil {
		return err
	}
	// Read once at most, and only if some change is to be judged.
	all := sync.OnceValues(func() (ranTasks, error) { return d.ran(ctx, listed.Msg) })
	// The builds that GitHub did not know at this look.
	unknown := map[string]bool{}
	var failed []error
	for _, t := range listed.Msg.Tasks {
		err := d.showOne(ctx, me, said, t, listed.Msg.ReadAt.AsTime(), all, unknown)
		failed = append(failed, err)
		if errors.Is(err, errStranger) {
			break
		}
	}
	return errors.Join(failed...)
}

// ranTasks is what was read of the tasks of the latest requests.
type ranTasks struct {
	at    time.Time
	tasks []*taskv1.Task
	// last is the last request that was read if there may be more, and else empty.
	last string
}

// ran reads the tasks of the listed requests, one request at a time, because those of all
// together are too much for one answer. It keeps only what evidence is made of.
func (d Desk) ran(ctx context.Context, listed *taskv1.ListResponse) (ranTasks, error) {
	read, before := ranTasks{at: listed.ReadAt.AsTime()}, d.shown.over
	d.shown.over = map[string][]*taskv1.Task{}
	for i, root := range listed.Tasks {
		tasks, known := before[root.Id]
		if !known {
			tree, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: root.Id}))
			if err != nil {
				maps.Copy(d.shown.over, before) // What was read before need not be read again.
				return read, err
			}
			known = true
			for _, t := range tree.Msg.Tasks {
				known = known && task.Final(t.State) && !slices.ContainsFunc(t.Attempts, func(a *taskv1.Attempt) bool {
					return a.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE
				})
				tasks = append(tasks, &taskv1.Task{Id: t.Id, Contract: t.Contract, State: t.State, Origin: t.Origin, Attempts: t.Attempts})
			}
		}
		if known {
			d.shown.over[root.Id] = tasks
		}
		read.tasks = append(read.tasks, tasks...)
		if len(read.tasks) > showsRead || i+1 == recent {
			read.last = root.Id
			break
		}
	}
	return read, nil
}

// showOne comments on one change, if it is time to.
func (d Desk) showOne(ctx context.Context, me string, said func(string, request) bool, t *taskv1.Task, now time.Time, all func() (ranTasks, error), unknown map[string]bool) error {
	end := &changev1.Developed{}
	if t.Contract != develop.DevelopChange.Name || !d.mine(t) || !published(t) || !returned(t, end) || end.GetPullRequest() == nil {
		return nil
	}
	asked := &changev1.DevelopChangeRequest{}
	_ = t.Input.UnmarshalTo(asked) // mine has read it already.
	claimed, unreadable := claims(asked.Request.GetText())
	about := request{id: t.Id, pull: int(end.GetPullRequest().Number)}
	if len(claimed) == 0 && unreadable == "" || said(showsMark, about) {
		return nil
	}
	ended, err := d.lastFinal(ctx, t.Id)
	if err != nil || now.Sub(ended) >= showsKept {
		return err
	}
	if _, onMain, err := d.became(ctx, t); err != nil || !onMain {
		return err
	}
	text := "Whether this change was seen to work on Den:\n"
	if len(claimed) > 0 {
		read, err := all()
		if err != nil {
			return err
		}
		seen, err := d.gather(ctx, read, t, lastHead(t), unknown)
		if err != nil {
			return err
		}
		for _, c := range claimed {
			verdict := seen.judge(c)
			if verdict == "" {
				if now.Sub(ended) < showsKept-showsLast {
					return nil
				}
				verdict = seen.open()
			}
			text += "\n" + c.line + "\n" + verdict + "\n"
		}
	}
	if unreadable != "" {
		text += "\nNot checked, because this line has neither form of a line that starts with " + showsStart + "\n" + unreadable + "\n"
	}
	return d.say(ctx, me, showsMark, about, text)
}

// lastFinal returns when a root task ended. A task does not say, but its history does.
func (d Desk) lastFinal(ctx context.Context, root string) (at time.Time, err error) {
	if known, ok := d.shown.ended[root]; ok {
		return known, nil
	}
	history, err := d.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
	if err != nil {
		return at, err
	}
	for _, change := range history.Msg.Transitions {
		if change.Task == root && task.Final(change.To) {
			at = change.At.AsTime()
			d.shown.ended[root] = at
		}
	}
	return at, nil
}

// trial is an attempt at a task, and whether it ran on a build that holds the change.
type trial struct {
	task    *taskv1.Task
	attempt *taskv1.Attempt
	counts  bool
	// unsure says that it is not known whether its build holds the change.
	unsure bool
}

// evidence is what ran, as far as it bears on one change.
type evidence struct {
	// now and first are times of the database. first is when the first attempt that
	// counts started, if one did.
	now, first time.Time
	trials     []trial
	// public holds the requests whose words were public.
	public map[string]bool
	// whole is false if some of what ran may be among the tasks that were not read. Then
	// what the read ones show holds, and that something did not happen cannot be told.
	whole bool
}

// gather reads from the tasks what ran since a change was asked for.
func (d Desk) gather(ctx context.Context, read ranTasks, change *taskv1.Task, head string, unknown map[string]bool) (evidence, error) {
	found := evidence{now: read.at, public: map[string]bool{}, whole: true}
	asked := change.SubmittedAt.AsTime()
	if read.last != "" {
		// No request that was left out changed after the last one that was read.
		history, err := d.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: read.last}))
		if err != nil {
			return found, err
		}
		for _, step := range history.Msg.Transitions {
			if !step.At.AsTime().Before(asked) {
				found.whole = false
			}
		}
	}
	for _, t := range read.tasks {
		if !strings.Contains(t.Id, "/") && published(t) {
			found.public[t.Id] = true
		}
		for _, attempt := range t.Attempts {
			started := attempt.StartedAt.AsTime()
			one := trial{task: t, attempt: attempt}
			// No build from before the change was asked for can hold it.
			if !started.Before(asked) {
				holds, known, err := d.inBuild(ctx, attempt.Build, head, unknown)
				if err != nil {
					return found, err
				}
				one.counts, one.unsure = holds, !known
			}
			if one.counts && (found.first.IsZero() || started.Before(found.first)) {
				found.first = started
			}
			found.trials = append(found.trials, one)
		}
	}
	return found, nil
}

// inBuild reports whether a build holds a commit, and whether that is known. It is not
// of a build that is no commit that GitHub knows.
func (d Desk) inBuild(ctx context.Context, build, head string, unknown map[string]bool) (holds, known bool, err error) {
	if !commit.MatchString(build) || unknown[build] {
		return false, false, nil
	}
	key := [2]string{build, head}
	if compared, ok := d.built[key]; ok {
		return compared, true, nil
	}
	common, err := d.Hub.MergeBase(ctx, build, head)
	var status *github.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		unknown[build] = true // It may be pushed later, so only this look remembers it.
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	d.built[key] = common == head
	return common == head, true, nil
}

// judge says whether a line was seen to hold, or nothing while that may still change.
func (e evidence) judge(c claim) string {
	if c.contract != "" {
		return e.succeeds(c.contract)
	}
	return e.ends(c.words)
}

// over reports whether Den has run the change for long enough to judge it.
func (e evidence) over() bool { return !e.first.IsZero() && e.now.Sub(e.first) >= showsWait }

// notAllRead is the verdict on what the tasks that were read do not show, if there are
// more.
const notAllRead = "Cannot be told: more has run since this change was asked for than is read."

// open says why a line has no verdict when the time to look at the request ends.
func (e evidence) open() string {
	switch {
	case !e.whole:
		return notAllRead
	case e.first.IsZero():
		return "Cannot be told: no attempt that was read ran on a build known to hold the change, and the time to look is ending."
	}
	return "Cannot be told: Den first ran the change less than a day ago, and the time to look is ending."
}

// passed reports whether a task succeeded through this attempt, itself or by what it
// handed off to.
func (one trial) passed() bool {
	return one.attempt.State == taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED ||
		one.attempt.State == taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF && one.task.State == taskv1.State_STATE_SUCCEEDED
}

// broke reports whether an attempt itself failed. One that was postponed or cancelled
// did not.
func (one trial) broke() bool {
	return one.attempt.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED ||
		one.attempt.State == taskv1.AttemptState_ATTEMPT_STATE_EXPIRED
}

// failed reports whether a task failed through this attempt, itself or by what it
// handed off to. What other attempts at the task did says nothing of this build.
func (one trial) failed() bool {
	return one.broke() ||
		one.attempt.State == taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF && one.task.State == taskv1.State_STATE_FAILED
}

// failedWith reports whether an attempt failed with these words.
func (one trial) failedWith(words string) bool {
	return one.broke() && strings.Contains(spaced(one.attempt.Explanation), words)
}

func (e evidence) succeeds(contract string) string {
	var good, bad []*taskv1.Task
	ran, failed := map[string]bool{}, map[string]bool{}
	for _, one := range e.trials {
		if !one.counts || one.task.Contract != contract {
			continue
		}
		ran[one.task.Id] = true
		if one.passed() {
			good = append(good, one.task)
		}
		if one.failed() {
			failed[one.task.Id] = true
			bad = append(bad, one.task)
		}
	}
	switch {
	case len(good) > 0:
		return "Seen to work: a task of this contract succeeded on a build with the change" + e.named(good) + "."
	case !e.over():
		return ""
	case !e.whole:
		return notAllRead
	case len(ran) == 0:
		return "Not seen to work: no such task ran on a build known to hold the change, a day or more after Den first ran it."
	}
	return fmt.Sprintf("Not seen to work: tasks of this contract that ran on a build with the change: %d. None succeeded in such an attempt, and failed in one: %d%s.",
		len(ran), len(failed), e.named(bad))
}

// leftOpen is the verdict on words if what is public does not settle it. It is the same
// whether nothing failed with them or something did whose request was private, because
// the difference would tell what a private failure said.
const leftOpen = "Cannot be told: either no attempt of a public request is known to have failed with these words before Den ran the change, " +
	"or it is not known, or not public, whether one has failed with them since."

func (e evidence) ends(words string) string {
	var still []*taskv1.Task
	before := map[string]bool{} // The contracts that failed with the words before.
	open := false
	for _, one := range e.trials {
		switch ended := one.attempt.EndedAt; {
		case !one.failedWith(words):
		case one.counts && e.isPublic(one.task):
			still = append(still, one.task)
		case one.counts, one.unsure:
			open = true
		case ended != nil && ended.AsTime().Before(e.first) && e.isPublic(one.task):
			before[one.task.Contract] = true
		}
	}
	switch {
	case len(still) > 0:
		return "Not seen to work: it goes on. An attempt on a build with the change failed with these words" + e.named(still) + "."
	case !e.over():
		return ""
	case !e.whole:
		return notAllRead
	case open || len(before) == 0:
		return leftOpen
	}
	var good []*taskv1.Task
	for _, one := range e.trials {
		if one.counts && before[one.task.Contract] && one.passed() {
			good = append(good, one.task)
		}
	}
	if len(good) == 0 {
		return "Cannot be told: no attempt on a build with the change is known to have failed with these words, but none of a contract that failed with them before succeeded."
	}
	return "Seen to work: no attempt on a build with the change failed with these words, and a contract that failed with them before succeeded" + e.named(good) + "."
}

// isPublic reports whether the words of a task's request were public.
func (e evidence) isPublic(t *taskv1.Task) bool {
	root, _, _ := strings.Cut(t.Id, "/")
	return e.public[root]
}

// named names one of these tasks as the evidence, if the words of its request were
// public.
func (e evidence) named(tasks []*taskv1.Task) string {
	for _, t := range tasks {
		if e.isPublic(t) {
			return ", such as " + t.Id
		}
	}
	return ""
}
