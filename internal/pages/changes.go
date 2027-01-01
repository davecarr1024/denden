package pages

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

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

// measuredRows is how many ended requests the table of changes measures. Each
// takes reading its history and its whole tree, at every reading of the page.
const measuredRows = 10

// latestRows is how many requests the list of changes shows before the rest,
// which is folded.
const latestRows = 15

// rowsWait is how long reading about the requests of the table may hold up the
// page. They share it, so a scheduler that hangs is waited for once.
const rowsWait = time.Second

// changesWait is how long all parts of the page, and of Bootstrap, together may
// take, as an open page calls its facts old after 5 seconds. The rows, and on
// Bootstrap the plans, the record of who helped, the project documents, what
// happens now, what holds work back, what cost time and the lessons, each have
// a second at most.
const changesWait = 4 * time.Second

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
	URL string
	// Cleared says whose model cleared it for landing, and why, if one did.
	Cleared              string
	Reasons              []string
	Stopped, Explanation string
	// Failed says how many tests failed in the check of a change that stopped.
	Failed string
	// RepairFailed says why a repair failed. Rounds after it are not counted.
	RepairFailed string
	Rounds       int32
	Findings     string
	// Now is what an unfinished request is doing.
	Now []activity
	// Took is how long an ended request took, and Cost what it used. Only the
	// requests that ended last have them.
	Took, Cost string
	repository string
	// developed is the value of a request that succeeded.
	developed *changev1.Developed
	// title and landedAt are read only of the requests that ended last.
	title    string
	landedAt time.Time
	// measured says that the request was read in detail, which also gives when
	// it ended, when any of its tasks last changed state, and the tokens that
	// it used.
	measured       bool
	ended, changed time.Time
	tokens         tokenUse
	// Unread says that its tree or its history cannot be read.
	Unread bool
}

type changeTable struct {
	Improved improvements
	Weekly   weeklyPace
	Rows     []changeRow
	More     bool
}

// bootstrapPage is what the page Bootstrap shows: what the page of changes has,
// and above it the plans and how Denden is doing against its goal.
type bootstrapPage struct {
	changeTable
	Plans      []show.PlanRow
	Pace       *paceSection
	Help       helpBoard
	Principles principlesPart
	Plan       planBoard
	Now        nowPart
	Goals      goalReading
	Next       titledReading
	Lessons    *lessonPart
}

// Latest is the rows that the list shows at once, those that changed last.
func (c changeTable) Latest() []changeRow { return c.Rows[:min(len(c.Rows), latestRows)] }

// Older is the rows that the list folds away.
func (c changeTable) Older() []changeRow { return c.Rows[len(c.Latest()):] }

// Cleared is the rows of what landed because a model cleared it, which nobody was asked about.
func (c changeTable) Cleared() (rows []changeRow) {
	for _, row := range c.Rows {
		if row.Cleared != "" {
			rows = append(rows, row)
		}
	}
	return rows
}

// Title is what a change was called in the end, or what was asked for if that was not read.
func (c changeRow) Title() string { return cmp.Or(c.title, c.Asked) }

// Came says whether anything came of a request yet.
func (c changeRow) Came() bool {
	return c.Landed != "" || c.Pull != nil || c.RepairFailed != "" || c.Stopped != "" || c.Explanation != ""
}

// changes lists the requests for a change that are among the requests that
// changed last.
func (p pages) changes(ctx context.Context, _ *http.Request) (page, error) {
	ctx, stop := context.WithTimeout(ctx, changesWait)
	defer stop()
	content, listed, err := p.changeList(ctx, p.once())
	if err != nil {
		return page{}, err
	}
	return page{Title: "Changes", ReadAt: listed.ReadAt, Name: "changes", Content: content}, nil
}

// bootstrap says how far Denden is on the way to developing itself.
func (p pages) bootstrap(ctx context.Context, _ *http.Request) (page, error) {
	ctx, stop := context.WithTimeout(ctx, changesWait)
	defer stop()
	planned, done := context.WithTimeout(ctx, time.Second)
	defer done()
	var content bootstrapPage
	var err error
	if content.Plans, err = p.plans(planned); err != nil {
		return page{}, err
	}
	read := p.once()
	table, listed, err := p.changeList(ctx, read)
	if err != nil {
		return page{}, err
	}
	content.changeTable = table
	content.Help = p.helped(ctx, listed.ReadAt.AsTime())
	// After the rows, so that it reads only what they have not.
	content.Now = read.now(ctx, listed, content.Rows)
	content.Pace = read.paceNow(ctx)
	// Those read from the project documents share one wait for them.
	documents, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	content.Goals = p.goals(documents)
	// What comes next and the plan are of one edition, so that they agree.
	edition := p.documentsOf(documents, orderPath, outsidePath)
	content.Next = nextFrom(edition[1])
	content.Plan = planFrom(edition[0], edition[1])
	// Last, so that it counts all that was read.
	content.Principles = p.principlesOf(documents, read, listed)
	// After the principles, which count only what the rest of the page reads.
	if content.Pace != nil {
		content.Pace.Lost = read.lost(ctx, content.Help.Problem == "" && !content.Help.Partial)
	}
	// Also after the principles, for the same reason.
	content.Lessons = read.lessons(ctx)
	return page{Title: "Bootstrap", ReadAt: listed.ReadAt, Name: "bootstrap", Content: content}, nil
}

// changeList reads the requests for a change, and what is counted from them.
func (p pages) changeList(ctx context.Context, read *onceReader) (changeTable, *taskv1.ListResponse, error) {
	listed, err := p.list(ctx, &taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: tableRows + 1})
	if err != nil {
		return changeTable{}, nil, err
	}
	content := changeTable{More: len(listed.Tasks) > tableRows}
	// The latest changed come first, so the first ended ones are those that
	// ended last.
	ended := 0
	within, cancel := context.WithTimeout(ctx, rowsWait)
	defer cancel()
	for _, t := range listed.Tasks[:min(len(listed.Tasks), tableRows)] {
		if t.Contract != develop.DevelopChange.Name {
			continue
		}
		row := changeOf(t, listed.ReadAt.AsTime())
		if !task.Final(t.State) {
			row.Now, err = read.doing(within, t.Id)
		} else if ended < measuredRows {
			ended++
			err = read.measure(within, &row)
		}
		// What cannot be read of one request takes away only that.
		row.Unread = err != nil
		content.Rows = append(content.Rows, row)
	}
	content.Improved = improvedBy(content.Rows)
	content.Improved.Older = content.More
	content.Weekly = paceBy(content.Improved, content.Rows, content.More, listed.ReadAt.AsTime())
	return content, listed, nil
}

// measure says how long an ended request took, from its submission to the
// transition that ended it, and what the attempts of all its tasks cost, in the
// words of a task's page. From the same reading it takes the title and the time
// of a landing.
func (o *onceReader) measure(ctx context.Context, row *changeRow) error {
	root := row.Task
	tasks := []*taskv1.Task{root}
	// Only an attempt can submit a child, so a request that no worker ever took
	// has no other tasks to read.
	if len(root.Attempts) > 0 {
		listed, err := o.tree(ctx, root.Id)
		if err != nil {
			return err
		}
		tasks = listed.Tasks
	}
	history, err := o.history(ctx, root.Id)
	if err != nil {
		return err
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
	var ended *timestamppb.Timestamp
	for _, change := range history {
		if change.Task == root.Id && task.Final(change.To) {
			ended = change.At
		}
		if at := change.At.AsTime(); at.After(row.changed) {
			row.changed = at
		}
	}
	row.Took, row.Cost = span(root.SubmittedAt, ended), used
	row.title, row.landedAt = landingOf(row.developed, tasks, history)
	row.measured, row.tokens = true, tokensOf(whole.Attempts)
	if ended != nil {
		row.ended = ended.AsTime()
	}
	return nil
}

func changeOf(t *taskv1.Task, readAt time.Time) changeRow {
	// The page reads no task below the request, so its sign is made from it alone.
	c := changeRow{Task: t, Sign: signOf(task.NewTree(t), t, readAt)}
	c.Asked, c.repository = asked(t)
	switch t.State {
	case taskv1.State_STATE_SUCCEEDED:
		developed := &changev1.Developed{}
		if t.Outcome.GetValue().UnmarshalTo(developed) == nil {
			c.developed = developed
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
		c.Landed, c.Cleared = fmt.Sprintf("%.12s", commit), developed.Landing.Cleared
	}
	switch end := developed.End.(type) {
	case *changev1.Developed_PullRequest:
		c.Pull, c.Reasons = end.PullRequest, developed.Landing.GetReasons()
		if url := end.PullRequest.GetUrl(); strings.HasPrefix(url, "https://github.com/") {
			c.URL = url
		}
	case *changev1.Developed_Stopped_:
		c.Stopped = cmp.Or(stoppedWords[end.Stopped], "for a reason that this program does not know")
		c.Failed = repairOf(developed).InWords()
	}
}

// asked reads the first nonempty line and the repository from the same input.
func asked(t *taskv1.Task) (string, string) {
	in := &changev1.DevelopChangeRequest{}
	text, repository := t.Id, ""
	if cmp.Or(t.CompleteInput, t.Input).UnmarshalTo(in) == nil {
		repository = in.Request.GetRepository().GetName()
		for line := range strings.SplitSeq(in.Request.GetText(), "\n") {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			text = line
			if runes := []rune(line); len(runes) > askedRunes {
				text = string(runes[:askedRunes]) + "…"
			}
			break
		}
	}
	return text, repository
}

// ranks are the weights of a finding in words, the heaviest first.
var ranks = []struct {
	rank  reviewv1.Rank
	words string
}{
	{reviewv1.Rank_RANK_BLOCKING, "blocking"},
	{reviewv1.Rank_RANK_SHOULD_FIX, "should fix"},
	{reviewv1.Rank_RANK_MINOR, "minor"},
}

// rankWord is the weight of one finding.
func rankWord(rank reviewv1.Rank) string {
	for _, known := range ranks {
		if known.rank == rank {
			return known.words
		}
	}
	return "unknown rank"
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
	for _, rank := range ranks {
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
