package ask

// A change can be on main and do nothing on Den. So a request can say what will show
// that it works, and the desk looks for that in the tasks, and says on the change's
// pull request what it saw. It asks no model and starts nothing.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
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
	// showsRead is how many tasks are read for what ran, those of the requests that
	// changed last.
	showsRead = 1000
)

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

// spaced puts one space between the words of a text, so that a line break in an
// explanation does not hide them.
func spaced(text string) string { return strings.Join(strings.Fields(text), " ") }

// checkShows says of each change that ended a short while ago whether it was seen to
// work, once that is known of every line.
func (d Desk) checkShows(ctx context.Context, me string, said func(string, request) bool) error {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recent}))
	if err != nil {
		return err
	}
	// Read once at most, and only if some change is to be judged. One more than counts
	// shows whether there are more.
	all := sync.OnceValues(func() (*taskv1.ListResponse, error) {
		read, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{LastChangedFirst: true, Limit: showsRead + 1}))
		if err != nil {
			return nil, err
		}
		return read.Msg, nil
	})
	var failed []error
	for _, t := range listed.Msg.Tasks {
		failed = append(failed, d.showOne(ctx, me, said, t, listed.Msg.ReadAt.AsTime(), all))
	}
	return errors.Join(failed...)
}

// showOne comments on one change, if it is time to.
func (d Desk) showOne(ctx context.Context, me string, said func(string, request) bool, t *taskv1.Task, now time.Time, all func() (*taskv1.ListResponse, error)) error {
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
		seen, whole, err := d.gather(ctx, read, t, lastHead(t))
		if err != nil || !whole {
			return err
		}
		for _, c := range claimed {
			verdict := seen.judge(c)
			if verdict == "" {
				return nil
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
	history, err := d.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
	if err != nil {
		return at, err
	}
	for _, change := range history.Msg.Transitions {
		if change.Task == root && task.Final(change.To) {
			at = change.At.AsTime()
		}
	}
	return at, nil
}

// trial is an attempt at a task, and whether it ran on a build that holds the change.
type trial struct {
	task    *taskv1.Task
	attempt *taskv1.Attempt
	counts  bool
}

// evidence is what ran, as far as it bears on one change.
type evidence struct {
	// now and first are times of the database. first is when the first attempt that
	// counts started, if one did.
	now, first time.Time
	trials     []trial
	// public holds the requests whose words were public.
	public map[string]bool
}

// gather reads from the tasks what ran since a change was asked for. It is not whole if
// some of that may be among the tasks that were not read.
func (d Desk) gather(ctx context.Context, read *taskv1.ListResponse, change *taskv1.Task, head string) (evidence, bool, error) {
	found := evidence{now: read.ReadAt.AsTime(), public: map[string]bool{}}
	asked := change.SubmittedAt.AsTime()
	if len(read.Tasks) > showsRead {
		// No request that was left out changed after the last one that was read.
		root, _, _ := strings.Cut(read.Tasks[len(read.Tasks)-1].Id, "/")
		history, err := d.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
		if err != nil {
			return found, false, err
		}
		for _, step := range history.Msg.Transitions {
			if !step.At.AsTime().Before(asked) {
				return found, false, nil
			}
		}
	}
	for _, t := range read.Tasks {
		if !strings.Contains(t.Id, "/") && published(t) {
			found.public[t.Id] = true
		}
		for _, attempt := range t.Attempts {
			started := attempt.StartedAt.AsTime()
			one := trial{task: t, attempt: attempt}
			// No build from before the change was asked for can hold it.
			if !started.Before(asked) {
				counts, err := d.inBuild(ctx, attempt.Build, head)
				if err != nil {
					return found, false, err
				}
				one.counts = counts
			}
			if one.counts && (found.first.IsZero() || started.Before(found.first)) {
				found.first = started
			}
			found.trials = append(found.trials, one)
		}
	}
	return found, true, nil
}

// inBuild reports whether a build holds a commit. A build that is not a commit that
// GitHub knows holds nothing.
func (d Desk) inBuild(ctx context.Context, build, head string) (bool, error) {
	if !commit.MatchString(build) {
		return false, nil
	}
	key := [2]string{build, head}
	if holds, ok := d.built[key]; ok {
		return holds, nil
	}
	common, err := d.Hub.MergeBase(ctx, build, head)
	var status *github.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return false, nil // It may be pushed later, so this is not remembered.
	}
	if err != nil {
		return false, err
	}
	d.built[key] = common == head
	return common == head, nil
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

func (e evidence) succeeds(contract string) string {
	var good, bad []*taskv1.Task
	ran, failed := map[string]bool{}, map[string]bool{}
	for _, one := range e.trials {
		if !one.counts || one.task.Contract != contract {
			continue
		}
		ran[one.task.Id] = true
		if one.attempt.State == taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED {
			good = append(good, one.task)
		}
		if one.task.State == taskv1.State_STATE_FAILED {
			failed[one.task.Id] = true
			bad = append(bad, one.task)
		}
	}
	switch {
	case len(good) > 0:
		return "Seen to work: a task of this contract succeeded on a build with the change" + e.named(good) + "."
	case !e.over():
		return ""
	case len(ran) == 0:
		return "Not seen to work: no such task ran on a build with the change, a day or more after Den first ran it."
	}
	return fmt.Sprintf("Not seen to work: tasks of this contract that ran on a build with the change: %d. None succeeded, and failed: %d%s.",
		len(ran), len(failed), e.named(bad))
}

func (e evidence) ends(words string) string {
	var still []*taskv1.Task
	before := map[string]bool{} // The contracts that failed with the words before.
	for _, one := range e.trials {
		switch {
		case !strings.Contains(spaced(one.attempt.Explanation), words):
		case one.counts:
			still = append(still, one.task)
		case one.attempt.StartedAt.AsTime().Before(e.first):
			before[one.task.Contract] = true
		}
	}
	switch {
	case len(still) > 0:
		return "Not seen to work: it goes on. An attempt on a build with the change failed with these words" + e.named(still) + "."
	case !e.over():
		return ""
	case len(before) == 0:
		return "Cannot be told: no attempt that was read failed with these words before Den ran the change."
	}
	var good []*taskv1.Task
	for _, one := range e.trials {
		if one.counts && before[one.task.Contract] && one.attempt.State == taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED {
			good = append(good, one.task)
		}
	}
	if len(good) == 0 {
		return "Cannot be told: no attempt on a build with the change failed with these words, but none of a contract that failed with them before succeeded."
	}
	return "Seen to work: no attempt on a build with the change failed with these words, and a contract that failed with them before succeeded" + e.named(good) + "."
}

// named names one of these tasks as the evidence, if the words of its request were
// public.
func (e evidence) named(tasks []*taskv1.Task) string {
	for _, t := range tasks {
		if root, _, _ := strings.Cut(t.Id, "/"); e.public[root] {
			return ", such as " + t.Id
		}
	}
	return ""
}
