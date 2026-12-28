package pages

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

// askedRunes is how much of the text of a request the table of changes shows.
const askedRunes = 100

var stoppedWords = map[changev1.Developed_Stopped]string{
	changev1.Developed_STOPPED_ROUND_LIMIT:     "the last round that was allowed still failed the check",
	changev1.Developed_STOPPED_NOTHING_CHANGED: "the fix of a failed check changed nothing",
}

// changeRow is a request for a change, as the table of changes shows it. What
// cannot be read of it stays empty.
type changeRow struct {
	Task  *taskv1.Task
	Sign  sign
	Asked string
	// Landed is the commit on main, shortened.
	Landed string
	Pull   *changev1.PullRequest
	// URL is that of the pull request, if it may be a link.
	URL                  string
	Reasons              []string
	Stopped, Explanation string
	// RepairFailed says why a repair failed. Rounds after it are not counted.
	RepairFailed string
	Rounds       int32
	Findings     string
	// Now is what an unfinished request is doing.
	Now []activity
	// Took is how long an ended request took, and Cost what it used.
	Took, Cost string
}

type changeTable struct {
	Rows []changeRow
	More bool
}

// changes lists the requests for a change that are among the requests that
// changed last.
func (p pages) changes(ctx context.Context, _ *http.Request) (page, error) {
	listed, err := p.list(ctx, &taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: tableRows + 1})
	if err != nil {
		return page{}, err
	}
	content := changeTable{More: len(listed.Tasks) > tableRows}
	for _, t := range listed.Tasks[:min(len(listed.Tasks), tableRows)] {
		if t.Contract != develop.DevelopChange.Name {
			continue
		}
		content.Rows = append(content.Rows, changeOf(t, listed.ReadAt.AsTime()))
	}
	// The unfinished ones come first, so that no ended one can hold them up.
	p.follow(ctx, content.Rows)
	p.recall(ctx, content.Rows)
	return page{Title: "Changes", ReadAt: listed.ReadAt, Name: "changes", Content: content}, nil
}

// measure reads what is not yet known for good of an ended request. Its two
// values are read side by side, so that one that cannot be read does not hold up
// the other. What cannot be read stays as it was.
func (p pages) measure(ctx context.Context, root *taskv1.Task, m measured) measured {
	m.tried = time.Now()
	var reads sync.WaitGroup
	if !m.tookKnown {
		reads.Go(func() {
			if took, err := p.tookOf(ctx, root); err == nil {
				m.took, m.tookKnown = took, true
			}
		})
	}
	if !m.settled && !m.tried.Before(m.due) {
		reads.Go(func() {
			used, after, err := p.usedBy(ctx, root)
			switch {
			case err == nil:
				m.cost, m.settled, m.read, m.due = used, after == 0, m.tried, m.tried.Add(after)
			case !m.read.IsZero():
				// There is a cost to show, so the next try can wait.
				m.due = m.tried.Add(lookAgain)
			}
		})
	}
	reads.Wait()
	return m
}

// tookOf says how long an ended request took, from its submission to the
// transition that ended it.
func (p pages) tookOf(ctx context.Context, root *taskv1.Task) (string, error) {
	history, err := p.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root.Id}))
	if err != nil {
		return "", err
	}
	var ended *timestamppb.Timestamp
	for _, change := range history.Msg.Transitions {
		if change.Task == root.Id && task.Final(change.To) {
			ended = change.At
		}
	}
	return span(root.SubmittedAt, ended), nil
}

// usedBy says what the attempts of all the tasks of an ended request cost, in
// the words of a task's page, and after how long that is worth reading again. It
// is zero if it can no longer change.
func (p pages) usedBy(ctx context.Context, root *taskv1.Task) (string, time.Duration, error) {
	tasks := []*taskv1.Task{root}
	// Only an attempt can submit a child, so a request that no worker ever took
	// has no other tasks to read.
	if len(root.Attempts) > 0 {
		listed, err := p.list(ctx, &taskv1.ListRequest{Root: root.Id})
		if err != nil {
			return "", 0, err
		}
		tasks = listed.Tasks
	}
	whole := &taskv1.Task{}
	for _, t := range tasks {
		whole.Attempts = append(whole.Attempts, t.Attempts...)
	}
	used := cost(whole)
	// The sum names no contract, so ask the tasks whether they may cost money.
	if used == "" && slices.ContainsFunc(tasks, show.MaySpend) {
		used = show.Cost(whole)
	}
	return used, lookAfter(tasks), nil
}

// lookAfter says after how long the cost of these tasks is worth reading again,
// or zero if all have ended and every attempt has reported what it used. A
// report is expected soon of a task that has not ended, and of an attempt that
// set money or a part of a plan aside. One that set nothing aside may report
// too, but most never do, such as a step that only waits for others.
func lookAfter(tasks []*taskv1.Task) time.Duration {
	var after time.Duration
	for _, t := range tasks {
		if !task.Final(t.State) {
			return lookAgain
		}
		for _, a := range t.Attempts {
			switch {
			case a.Usage != nil:
			case a.ReservedMicrodollars > 0:
				return lookAgain
			default:
				after = lookSeldom
			}
		}
	}
	return after
}

func changeOf(t *taskv1.Task, readAt time.Time) changeRow {
	// The page reads no task below the request, so its sign is made from it alone.
	c := changeRow{Task: t, Sign: signOf(task.NewTree(t), t, readAt), Asked: asked(t)}
	switch t.State {
	case taskv1.State_STATE_SUCCEEDED:
		developed := &changev1.Developed{}
		if t.Outcome.GetValue().UnmarshalTo(developed) == nil {
			c.read(developed)
		}
	case taskv1.State_STATE_FAILED:
		c.Explanation = t.Outcome.GetFailure().GetExplanation()
	}
	return c
}

// read takes from the value of a request what the table shows of it.
func (c *changeRow) read(developed *changev1.Developed) {
	c.Rounds, c.Findings = developed.Rounds, findingsOf(developed.Reviewed)
	c.RepairFailed = developed.RepairFailed
	if commit := developed.Landing.GetCommit(); commit != "" {
		c.Landed = fmt.Sprintf("%.12s", commit)
	}
	switch end := developed.End.(type) {
	case *changev1.Developed_PullRequest:
		c.Pull, c.Reasons = end.PullRequest, developed.Landing.GetReasons()
		if url := end.PullRequest.GetUrl(); strings.HasPrefix(url, "https://github.com/") {
			c.URL = url
		}
	case *changev1.Developed_Stopped_:
		c.Stopped = cmp.Or(stoppedWords[end.Stopped], "for a reason that this program does not know")
	}
}

// asked is the first line of the text of a request that says something, or the
// ID of the task if there is none to read.
func asked(t *taskv1.Task) string {
	in := &changev1.DevelopChangeRequest{}
	if cmp.Or(t.CompleteInput, t.Input).UnmarshalTo(in) == nil {
		for line := range strings.SplitSeq(in.Request.GetText(), "\n") {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			if runes := []rune(line); len(runes) > askedRunes {
				return string(runes[:askedRunes]) + "…"
			}
			return line
		}
	}
	return t.Id
}

// findingsOf counts the findings of a review by their rank, and says what was
// skipped of it.
func findingsOf(reviewed *changev1.Reviewed) string {
	if reviewed == nil {
		return "not reviewed"
	}
	count := map[reviewv1.Rank]int{}
	for _, f := range reviewed.Findings {
		count[f.Rank]++
	}
	var said []string
	others := len(reviewed.Findings)
	for _, rank := range []struct {
		rank  reviewv1.Rank
		words string
	}{
		{reviewv1.Rank_RANK_BLOCKING, "blocking"},
		{reviewv1.Rank_RANK_SHOULD_FIX, "should fix"},
		{reviewv1.Rank_RANK_MINOR, "minor"},
	} {
		if n := count[rank.rank]; n > 0 {
			said = append(said, fmt.Sprintf("%d %s", n, rank.words))
			others -= n
		}
	}
	if others > 0 {
		said = append(said, fmt.Sprintf("%d of an unknown rank", others))
	}
	var parts []string
	if len(said) > 0 {
		parts = append(parts, strings.Join(said, ", "))
	}
	// Each line of what was skipped is a reason.
	for reason := range strings.SplitSeq(reviewed.Skipped, "\n") {
		if reason = strings.TrimSpace(reason); reason != "" {
			parts = append(parts, "review skipped: "+reason)
		}
	}
	return cmp.Or(strings.Join(parts, "; "), "none")
}
