// Package ask lets the owner of the repository use Denden from GitHub: a comment
// on a pull request is a command, and Denden answers there. If a project allows it, the
// desk also starts the next piece of its plan when no change goes on, and once a day, if
// enough landed, has it asked whether that still fits the design.
package ask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/cli"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/upkeep"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// call is how a comment starts that asks for something.
	call = "/denden"
	// window is how long a request is remembered, which is longer than any takes.
	window = 7 * 24 * time.Hour
	// maxCap is the highest cap that a comment may name, in dollars.
	maxCap = 15
	// mainBranch is what every change starts from.
	mainBranch = "main"
	// maxSaid bounds an answer. GitHub refuses a comment of more than 65536 characters.
	maxSaid = 48 << 10 // bytes
	// What the name of a review of alignment begins with, and what it may count, in dollars.
	upkeepStart, upkeepCap = "upkeep-", 3
	// fewestLanded is how many commits it takes for another review, and mostReviewed how
	// many one covers, so that it stays within what its task reads.
	fewestLanded, mostReviewed = 20, 100
)

const usage = `A comment that asks for something starts with one of these lines:

/denden change -cap DOLLARS [-rounds N] [-may-change PATH]... [-no-review]
  have the change written that the lines below it describe
/denden review -cap DOLLARS [BASE HEAD]
  review this pull request, or the commits between two full commit IDs
/denden propose -cap DOLLARS
  have a new feature proposed, about what the lines below it say, if there are any;
  what is approved in Den is then carried out
/denden status
  count unfinished tasks by activity or reason for waiting, and list the requests
  that are unfinished or ended in the last 24 hours, and how much of each model
  plan is used
/denden task ID
  show a task
/denden cancel ID
  stop a task and everything below it, for the reason in the lines below it
`

var (
	onPull = regexp.MustCompile(`/pull/(\d+)#`)
	commit = regexp.MustCompile(`^[0-9a-f]{40}$`)
	fences = regexp.MustCompile("`{3,}")
)

// Desk takes requests from comments, and answers them. It keeps nothing that it
// could not find out again: what was asked and answered is on GitHub, and what
// became of it is in the tasks.
type Desk struct {
	Hub github.Client
	// Login returns the account that Hub comments as, by which the desk knows its own
	// answers.
	Login func(context.Context) (string, error)
	Tasks taskv1connect.TaskServiceClient
	Plans planv1connect.PlanServiceClient
	Log   *slog.Logger
	// Every is how long to wait between two looks.
	Every time.Duration
	Now   func() time.Time
	// landed holds the heads that were seen on main after they were left to a person.
	// A commit stays there, so GitHub is not asked about it again. Run makes it.
	landed map[string]bool
	// looked holds what was found in the tasks of finished requests. Run makes it.
	looked map[string]looked
	// Commit is what this program was built from.
	Commit string
	// Daily is how many changes the project lets Denden start of its own accord in a day,
	// at Commit.
	Daily int
	// planned is made by Run.
	planned *planState
	// counted is the last hour in which too little had landed for a review. Run makes it.
	counted *string
	// parents holds the first parent of each commit that the first review went back over, or
	// nothing where it has none. It never changes, so a try after an error does not ask GitHub
	// again. Run makes it.
	parents map[string]string
	// Local is for tests only, as in workspace.Source.
	Local string
}

// errStranger means that the desk would not know its own answer again, and would
// repeat it at every look.
var errStranger = errors.New("GitHub shows an answer as another account's")

// Run looks for requests until the context ends.
func (d Desk) Run(ctx context.Context) {
	d.landed, d.looked, d.planned = map[string]bool{}, map[string]looked{}, &planState{}
	d.counted, d.parents = new(string), map[string]string{}
	for {
		err := d.look(ctx)
		if errors.Is(err, errStranger) {
			d.Log.ErrorContext(ctx, "takes no more requests from GitHub", "error", err)
			return
		}
		if err != nil && ctx.Err() == nil {
			d.Log.WarnContext(ctx, "could not serve every request on GitHub, and will try again", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(d.Every):
		}
	}
}

// request is a comment that asks for something.
type request struct {
	id   string // The comment's number.
	url  string // The comment's web address.
	pull int
	// words are what follows the call on the first line, and text the lines below.
	words []string
	text  string
}

// key names the task that a request starts, so that it starts only one.
func (r request) key() string { return "ask-" + r.id }

// read returns the request that a comment makes, if it makes one. Only the owner
// may ask. Someone else with rights could edit the owner's comment, so one that was
// edited does not count.
func read(c github.Comment) (request, bool) {
	line, text, _ := strings.Cut(strings.ReplaceAll(c.Body, "\r\n", "\n"), "\n")
	words, pull := strings.Fields(line), onPull.FindStringSubmatch(c.URL)
	if c.Association != "OWNER" || c.User.Type != "User" || !c.Created.Equal(c.Updated) ||
		pull == nil || len(words) == 0 || words[0] != call {
		return request{}, false
	}
	// A signature may follow a line of dashes.
	text, _, _ = strings.Cut("\n"+text+"\n", "\n---\n")
	number, err := strconv.Atoi(pull[1])
	return request{id: strconv.FormatInt(c.ID, 10), url: c.URL, pull: number, words: words[1:], text: strings.TrimSpace(text)}, err == nil
}

// The two marks of what the desk says about a request.
const (
	answer  = "answer"  // A task has started, and its outcome follows.
	outcome = "outcome" // Nothing more follows.
)

// mark starts a comment of the desk, unseen, and says what it is.
func mark(kind string, r request) string { return fmt.Sprintf("<!-- denden %s %s -->\n", kind, r.id) }

// look answers every request once, and says once how each task ended.
func (d Desk) look(ctx context.Context) error {
	me, err := d.Login(ctx)
	if err != nil {
		return err
	}
	comments, err := d.Hub.Comments(ctx, d.Now().Add(-window))
	if err != nil {
		return err
	}
	said := func(kind string, r request) bool {
		return slices.ContainsFunc(comments, func(c github.Comment) bool {
			return by(c, me) && strings.HasPrefix(c.Body, mark(kind, r))
		})
	}
	var failed []error
	var seen []string
	for _, c := range comments {
		r, asks := read(c)
		if !asks {
			continue
		}
		seen = append(seen, r.key())
		if said(outcome, r) {
			continue
		}
		next := d.report
		if !said(answer, r) {
			next = d.answer
		}
		err := next(ctx, me, r)
		failed = append(failed, err)
		if errors.Is(err, errStranger) {
			return errors.Join(failed...)
		}
	}
	// After the steps of a proposal, which are as good as begun.
	return errors.Join(append(failed, d.goOn(ctx, seen), d.planNext(ctx), d.reviewAlignment(ctx))...)
}

// reviewAlignment has the questions of alignment asked about what landed since the last
// time, at most once a day and only if enough did. It neither waits for changes that go on
// nor holds them up, and nothing is done with the answer yet.
//
// A review is named after its hour, as a choice is, so that two desks start one.
func (d Desk) reviewAlignment(ctx context.Context) error {
	// As for planning: only where Denden may start work of its own accord.
	if d.Daily == 0 || !commit.MatchString(d.Commit) {
		return nil
	}
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recent, IdPrefix: upkeepStart}))
	if err != nil {
		return err
	}
	var last *taskv1.Task
	since := "" // The head of the last review, however it ended.
	for _, t := range listed.Msg.Tasks {
		asked := &upkeepv1.ReviewAlignmentRequest{}
		if t.Origin.GetKind() == byDenden.Kind && t.Contract == upkeep.ReviewAlignment.Name && t.Id > last.GetId() &&
			t.Input.UnmarshalTo(asked) == nil && asked.Repository == d.Hub.Repository {
			last, since = t, asked.Head
		}
	}
	now := listed.Msg.ReadAt.AsTime()
	hour := now.UTC().Format("2006010215")
	if last != nil && now.Sub(last.SubmittedAt.AsTime()) < 24*time.Hour || *d.counted == hour {
		return nil
	}
	head, _, err := d.Hub.Branch(ctx, mainBranch)
	if err != nil {
		return err
	}
	base, enough, err := d.reviewBase(ctx, since, head)
	if err != nil {
		return err
	}
	if !enough {
		*d.counted = hour
		return nil
	}
	_, err = work.Submit(ctx, work.Client{Tasks: d.Tasks, CapMicrodollars: upkeepCap * 1e6, Origin: byDenden}, upkeepStart+hour, upkeep.ReviewAlignment,
		&upkeepv1.ReviewAlignmentRequest{Repository: d.Hub.Repository, Base: base, Head: head})
	return err
}

// reviewBase returns where a review that ends at head begins, and whether enough landed for
// one. since is the head of the last review, or empty if there was none. What it returns
// is not to be used after an error.
func (d Desk) reviewBase(ctx context.Context, since, head string) (string, bool, error) {
	if since != "" {
		commits, err := d.Hub.Range(ctx, since, head)
		if older := len(commits) - mostReviewed; older > 0 {
			return commits[older-1].SHA, true, err
		}
		return since, len(commits) >= fewestLanded, err
	}
	// There is no range yet, so go back from the head, one parent after the other.
	base, back := head, 0
	for ; back < mostReviewed; back++ {
		parent, known := d.parents[base]
		if !known {
			found, err := d.Hub.GetCommit(ctx, base)
			if err != nil {
				return "", false, err
			}
			if len(found.Parents) > 0 {
				parent = found.Parents[0].SHA
			}
			d.parents[base] = parent
		}
		if parent == "" {
			break
		}
		base = parent
	}
	return base, back >= fewestLanded, nil
}

// by reports whether the desk made a comment. Anyone can write its marks, but not as
// its App.
func by(c github.Comment, me string) bool { return c.User.Type == "Bot" && c.User.Login == me }

// answer does what a request asks and says so, or why not. An error means that
// nobody knows yet, so the request is looked at again.
func (d Desk) answer(ctx context.Context, me string, r request) error {
	// A status check has no task, even if a task happens to have the same key.
	if len(r.words) > 0 && r.words[0] == "status" {
		if len(r.words) != 1 || r.text != "" {
			return d.say(ctx, me, outcome, r, usage)
		}
		text, err := d.status(ctx)
		if err != nil {
			return err
		}
		return d.say(ctx, me, outcome, r, text)
	}
	found, err := d.find(ctx, r.key())
	if err != nil {
		return err
	}
	if found != nil { // The answer was lost.
		return d.say(ctx, me, answer, r, "started "+found.Id+"\n")
	}
	args, err := d.args(ctx, r)
	if err != nil {
		return err
	}
	out, err := d.run(ctx, &taskv1.Origin{Kind: "github", Link: r.url}, args)
	// Only what did not fail has started a task.
	kind := outcome
	if err == nil && slices.Contains([]string{"change", "review", "propose"}, args[0]) {
		kind = answer
	}
	switch {
	case errors.Is(err, cli.ErrUsage):
		out = usage
	case err != nil && !hopeless(err):
		return err
	case err != nil:
		out = err.Error() + "\n"
	}
	return d.say(ctx, me, kind, r, out)
}

// hopeless reports whether a command failed in a way that it would again: the server
// refused it, or it was never sent.
func hopeless(err error) bool {
	code := connect.CodeOf(err)
	return err != nil && (!errors.As(err, new(*connect.Error)) ||
		code == connect.CodeInvalidArgument || code == connect.CodeFailedPrecondition || code == connect.CodeNotFound)
}

// args turns a request into a command and its arguments, or into nothing.
func (d Desk) args(ctx context.Context, r request) ([]string, error) {
	if len(r.words) == 0 {
		return nil, nil
	}
	name, words := r.words[0], r.words[1:]
	repository := d.Hub.Repository
	// This key is the last one given, so it is the one that counts.
	flags := func(words []string) []string { return append(append([]string{name}, words...), "-key", r.key()) }
	switch {
	case name == "change" && r.text != "", name == "propose":
		base, _, err := d.Hub.Branch(ctx, mainBranch)
		return append(flags(words), repository+"@"+base, r.text), err
	case name == "review":
		if last := len(words) - 2; last >= 0 && commit.MatchString(words[last]) {
			return append(flags(words[:last]), repository, words[last], words[last+1]), nil
		}
		pull, err := d.Hub.Pull(ctx, r.pull)
		if err != nil {
			return nil, err
		}
		base, err := d.Hub.MergeBase(ctx, pull.Base.SHA, pull.Head.SHA)
		return append(flags(words), repository, base, pull.Head.SHA), err
	case name == "task":
		return r.words, nil
	case name == "cancel":
		return append(r.words, "asked on GitHub: "+r.text), nil
	default:
		return nil, nil
	}
}

// run runs a command as a person at a terminal would, and returns what it prints.
// What it starts has this origin, so one that starts nothing needs none.
func (d Desk) run(ctx context.Context, origin *taskv1.Origin, args []string) (string, error) {
	if len(args) == 0 {
		return "", cli.ErrUsage
	}
	var out bytes.Buffer
	err := cli.CLI{Tasks: d.Tasks, Command: "denden", MaxCap: maxCap, Out: &out, Now: d.Now, Origin: origin}.Run(ctx, args[0], args[1:])
	return out.String(), err
}

// find returns a task, or nil if there is none.
func (d Desk) find(ctx context.Context, id string) (*taskv1.Task, error) {
	found, err := d.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return found.Msg.Task, nil
}

// report says how the task of a request ended, once it has.
func (d Desk) report(ctx context.Context, me string, r request) error {
	found, err := d.find(ctx, r.key())
	if err != nil || found == nil || !task.Final(found.State) {
		return err
	}
	var out string
	if d.proposed(found) {
		out, err = d.carryOut(ctx, found)
	} else {
		out, err = d.run(ctx, nil, []string{"task", found.Id})
	}
	if err != nil || out == "" {
		return err
	}
	return d.say(ctx, me, outcome, r, out)
}

// say comments with what a command printed, as it is.
func (d Desk) say(ctx context.Context, me, kind string, r request, text string) error {
	text = publish.Public(text)
	if len(text) > maxSaid {
		half := maxSaid / 2
		text = strings.ToValidUTF8(text[:half], "") + "\n[...]\n" + strings.ToValidUTF8(text[len(text)-half:], "")
	}
	// Nothing in the text may end the block that shows it.
	text = fences.ReplaceAllString(text, "``")
	made, err := d.Hub.Say(ctx, r.pull, mark(kind, r)+"```text\n"+strings.TrimSpace(text)+"\n```\n")
	if err == nil && !by(made, me) {
		err = errStranger
	}
	return err
}
