// Package cli is how a person uses Denden: to start work, answer questions, and
// see what is known and what happened.
package cli

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/drift"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
)

// Usage describes the commands, one on each line.
const Usage = `  drift [-cap DOLLARS] [-key ID] RECORD PROJECT...
               compare what a record says with the projects themselves; each is
               a public GitHub repository such as owner/name;
               no paid work starts beyond the cap, which is 0 by default;
               the same request with the same key does not start a second check
  change -cap DOLLARS [-rounds N] [-may-change PATH]... [-no-review] [-key ID] REPOSITORY TEXT
               have a change written, checked, and opened as a pull request to a
               public GitHub repository such as owner/name; no paid work starts
               beyond the cap; an existing test, the roadmap, and the proposal
               change only if -may-change names them; a model reviews it before
               it is opened, and what blocks goes back to the writer, unless
               -no-review says to do without
  review [-cap DOLLARS] [-key ID] REPOSITORY BASE HEAD
               review the commits from a base to a head once; the repository is
               a public one on GitHub, such as owner/name, and each commit is
               given by its full ID
  propose -cap DOLLARS [-key ID] REPOSITORY [WISH]
               have a new feature proposed, about the wish if there is one; you
               decide on it under "questions" or on the server's pages
  tasks        list root tasks
  task ID      show a task: its children, attempts, cost, history, and outcome
  plans        show how much of each subscription plan is used
  watch [-every DURATION]
               until interrupted, write a JSON line for each change in the open
               and recently ended requests; it looks every 10s, or from 2s to 5m
  watch-cancel ROOT STATE CATEGORY
               cancel a root task that a watch showed, and write JSON lines
               about it for the same log; STATE is checked before the
               cancellation is sent, and is no condition of it; CATEGORY is
               wrong-scope, repeated-failure, or no-longer-wanted
  questions    list the tasks that wait for a person
  answer ID JSON
               answer one of them
  cancel ID REASON
               stop a task and everything below it
  items [PREFIX]
               list what is known
  item NAME [VERSION]
               show one version of an item, or the latest
  views CONTRACT
               list the stored values of a contract
  retire ID REASON
               stop a view from being reused
`

// MaxCap is more than anyone at a terminal should let one request cost, in dollars.
const MaxCap = 1000

// ErrUsage reports arguments that a command cannot use.
var ErrUsage = errors.New("wrong arguments")

// CLI talks to a server on behalf of a person.
type CLI struct {
	Tasks     taskv1connect.TaskServiceClient
	Knowledge knowledgev1connect.KnowledgeServiceClient
	Views     viewv1connect.ViewServiceClient
	Plans     planv1connect.PlanServiceClient
	GitHub    drift.GitHub
	// Person is who answers questions.
	Person string
	// Origin is where the requests that are started come from. Nil means the
	// command line.
	Origin *taskv1.Origin
	// Command is how this program is called, for advice on what to run next.
	Command string
	// MaxCap is the highest cap that a request may name, in dollars.
	MaxCap float64
	Out    io.Writer
	Now    func() time.Time
	// After is how watching waits between two looks. Nil means time.After.
	After func(time.Duration) <-chan time.Time
}

// command is something a person can ask for, with how many arguments it takes.
type command struct {
	least, most int
	run         func(CLI, context.Context, []string) error
}

var commands = map[string]command{
	"drift":        {2, math.MaxInt, CLI.drift},
	"change":       {2, math.MaxInt, CLI.change},
	"review":       {3, math.MaxInt, CLI.review},
	"propose":      {1, math.MaxInt, CLI.propose},
	"tasks":        {0, 0, CLI.tasks},
	"plans":        {0, 0, CLI.plans},
	"watch":        {0, 2, CLI.watch},
	"watch-cancel": {3, 3, CLI.watchCancel},
	"task":         {1, 1, CLI.task},
	"questions":    {0, 0, CLI.questions},
	"answer":       {2, 2, CLI.answer},
	"cancel":       {2, 2, CLI.cancel},
	"items":        {0, 1, CLI.items},
	"item":         {1, 2, CLI.item},
	"views":        {1, 1, CLI.views},
	"retire":       {2, 2, CLI.retire},
}

// Has reports whether there is a command with this name.
func Has(name string) bool {
	_, ok := commands[name]
	return ok
}

// Run runs a command. The error is ErrUsage if its arguments make no sense.
func (c CLI) Run(ctx context.Context, name string, args []string) error {
	command, ok := commands[name]
	if !ok || len(args) < command.least || len(args) > command.most {
		return ErrUsage
	}
	return command.run(c, ctx, args)
}

// printf writes text, some of which comes from strangers' repositories. Control
// and formatting characters could rewrite what is already on the screen.
func (c CLI) printf(format string, args ...any) {
	_, _ = io.WriteString(c.Out, strings.Map(func(r rune) rune {
		if r != '\n' && unicode.In(r, unicode.Cc, unicode.Cf) {
			return -1
		}
		return r
	}, fmt.Sprintf(format, args...)))
}

// table prints rows of cells in aligned columns.
func (c CLI) table(rows [][]string) {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			indent := cell[:len(cell)-len(strings.TrimLeft(cell, " "))]
			cells[i] = indent + drift.OneLine(cell)
		}
		_, _ = fmt.Fprintln(w, strings.Join(cells, "\t"))
	}
	_ = w.Flush()
	c.printf("%s", b.String())
}

func (c CLI) drift(ctx context.Context, args []string) error {
	flags, dollars, key := c.starting("drift")
	if err := c.parse(flags, args, dollars); err != nil {
		return err
	}
	if flags.NArg() < 2 {
		return ErrUsage
	}
	var repositories []*driftv1.Repository
	again := ""
	for _, name := range flags.Args() {
		r, err := c.GitHub.Resolve(ctx, name)
		if err != nil {
			return err
		}
		repositories = append(repositories, r)
		again += " " + r.Name + "@" + r.Commit
	}
	return start(ctx, c, *dollars, *key, drift.CheckDrift,
		&driftv1.CheckDriftRequest{Record: repositories[0], Projects: repositories[1:]},
		fmt.Sprintf("%s drift -key %s -cap %v%s", c.Command, *key, *dollars, again))
}

func (c CLI) change(ctx context.Context, args []string) error {
	flags, dollars, key := c.starting("change")
	rounds := flags.Int("rounds", 0, "")
	unreviewed := flags.Bool("no-review", false, "")
	var mayChange []string
	flags.Func("may-change", "", func(path string) error {
		mayChange = append(mayChange, path)
		return nil
	})
	if err := c.parse(flags, args, dollars); err != nil {
		return err
	}
	if flags.NArg() != 2 || *rounds < 0 {
		return ErrUsage
	}
	if *rounds > develop.MaxRounds {
		return fmt.Errorf("a change can have at most %d rounds", develop.MaxRounds)
	}
	if *dollars == 0 {
		return errors.New("writing costs money, so say with -cap how many dollars it may take")
	}
	base, err := c.GitHub.Resolve(ctx, flags.Arg(0))
	if err != nil {
		return err
	}
	// The command to run again has everything but the text, which may be long.
	again := fmt.Sprintf("%s change -key %s -cap %s", c.Command, quote(*key), quote(fmt.Sprint(*dollars)))
	if *rounds != 0 {
		again += " -rounds " + quote(strconv.Itoa(*rounds))
	}
	for _, path := range mayChange {
		again += " -may-change " + quote(path)
	}
	if *unreviewed {
		again += " -no-review"
	}
	again += " " + quote(base.Name+"@"+base.Commit) + " <the same text>"
	return start(ctx, c, *dollars, *key, develop.DevelopChange,
		&changev1.DevelopChangeRequest{
			Request: &changev1.ChangeRequest{
				Repository: &changev1.Repository{Name: base.Name, Commit: base.Commit}, Text: flags.Arg(1), MayChange: mayChange,
			},
			MaxRounds: int32(*rounds), WithoutReview: *unreviewed,
		}, again)
}

// quote returns a value as one word of a shell command.
func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func (c CLI) review(ctx context.Context, args []string) error {
	flags, dollars, key := c.starting("review")
	if err := c.parse(flags, args, dollars); err != nil {
		return err
	}
	if flags.NArg() != 3 {
		return ErrUsage
	}
	if *dollars == 0 {
		return errors.New("a review costs something, so say with -cap how many dollars it may count")
	}
	change := &reviewv1.Change{Repository: flags.Arg(0), Base: flags.Arg(1), Head: flags.Arg(2)}
	return start(ctx, c, *dollars, *key, review.ReviewChange, &reviewv1.ReviewChangeRequest{Change: change},
		fmt.Sprintf("%s review -key %s -cap %v %s %s %s", c.Command, *key, *dollars, change.Repository, change.Base, change.Head))
}

func (c CLI) propose(ctx context.Context, args []string) error {
	flags, dollars, key := c.starting("propose")
	if err := c.parse(flags, args, dollars); err != nil {
		return err
	}
	if flags.NArg() < 1 || flags.NArg() > 2 {
		return ErrUsage
	}
	if *dollars == 0 {
		return errors.New("a proposal costs something, so say with -cap how many dollars it may count")
	}
	base, err := c.GitHub.Resolve(ctx, flags.Arg(0))
	if err != nil {
		return err
	}
	return start(ctx, c, *dollars, *key, propose.Propose,
		&proposalv1.ProposeRequest{Repository: &changev1.Repository{Name: base.Name, Commit: base.Commit}, Wish: flags.Arg(1)},
		fmt.Sprintf("%s propose -key %s -cap %v %s <the same wish>", c.Command, quote(*key), *dollars, quote(base.Name+"@"+base.Commit)))
}

// starting returns the flags of a command that starts work.
func (c CLI) starting(name string) (flags *flag.FlagSet, dollars *float64, key *string) {
	flags = flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dollars = flags.Float64("cap", 0, "")
	// The random end keeps apart two requests that start in the same second.
	key = flags.String("key", name+"-"+c.Now().UTC().Format("20060102-150405")+"-"+strings.ToLower(rand.Text()[:4]), "")
	return flags, dollars, key
}

// parse reads the arguments of a command that starts work. It refuses a wrong
// cap here, before the command looks anything up.
func (c CLI) parse(flags *flag.FlagSet, args []string, dollars *float64) error {
	if err := flags.Parse(args); err != nil {
		return ErrUsage
	}
	if !(*dollars >= 0 && *dollars <= c.MaxCap) {
		return fmt.Errorf("the cap must be from 0 to %v dollars", c.MaxCap)
	}
	return nil
}

// start submits a root task. again is what to run if it is not known whether that
// worked.
func start[In, Out proto.Message](ctx context.Context, c CLI, dollars float64, key string,
	contract contract.Contract[In, Out], input In, again string,
) error {
	origin := c.Origin
	if origin == nil {
		origin = &taskv1.Origin{Kind: "cli"}
	}
	client := work.Client{Tasks: c.Tasks, CapMicrodollars: int64(math.Round(dollars * 1e6)), Origin: origin}
	h, err := work.Submit(ctx, client, key, contract, input)
	if code := connect.CodeOf(err); code == connect.CodeInvalidArgument || code == connect.CodeFailedPrecondition {
		return err // The server refused it.
	}
	if err != nil {
		// The work may have started although the answer was lost. The same
		// request under the same key finds it instead of starting another.
		return fmt.Errorf("%w\nit may have started all the same, so try again with:\n%s", err, again)
	}
	c.printf("started %s\n", h.ID)
	return nil
}

func (c CLI) tasks(ctx context.Context, _ []string) error {
	response, err := c.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true}))
	if err != nil {
		return err
	}
	rows := [][]string{{"TASK", "STATE", "CONTRACT", "SUBMITTED"}}
	for _, t := range response.Msg.Tasks {
		rows = append(rows, []string{t.Id, show.State(t), show.ShortName(t.Contract), clock(t.SubmittedAt)})
	}
	c.table(rows)
	return nil
}

func (c CLI) plans(ctx context.Context, _ []string) error {
	response, err := c.Plans.ListReadings(ctx, connect.NewRequest(&planv1.ListReadingsRequest{}))
	if err != nil {
		return err
	}
	rows := [][]string{{"PLAN", "WINDOW", "USED", "DENDEN STOPS AT", "RESETS", "READ"}}
	for _, r := range show.Plans(response.Msg) {
		rows = append(rows, []string{r.Plan, r.Window, r.Used, r.Stops, r.Resets, r.Read})
	}
	c.table(rows)
	return nil
}

func (c CLI) task(ctx context.Context, args []string) error {
	id := args[0]
	root, _, _ := strings.Cut(id, "/")
	listed, err := c.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: root}))
	if err != nil {
		return err
	}
	history, err := c.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
	if err != nil {
		return err
	}
	below := func(other string) bool { return other == id || strings.HasPrefix(other, id+"/") }

	rows := [][]string{{"TASK", "STATE", "BY", "ATTEMPTS", "COST"}}
	var shown *taskv1.Task
	for _, t := range listed.Msg.Tasks {
		if t.Id == id {
			shown = t
		}
		if below(t.Id) {
			rows = append(rows, []string{t.Id, show.State(t), show.FulfilledBy(t), strconv.Itoa(len(t.Attempts)), show.Cost(t)})
		}
	}
	if shown == nil {
		return fmt.Errorf("there is no task %q", id)
	}
	c.table(rows)
	if tree := task.NewTree(listed.Msg.Tasks...); slices.ContainsFunc(listed.Msg.Tasks, show.MaySpend) {
		c.printf("\nCounted against the cap: %s of %s. A paid task that needs more than is left stays ready.\n",
			show.Dollars(tree.Committed()), show.Dollars(tree.Task(root).CapMicrodollars))
	}
	c.attempts(listed.Msg.Tasks, below)
	c.printf("\nHistory:\n")
	rows = nil
	for _, change := range summarized(history.Msg.Transitions) {
		if below(change.Task) {
			rows = append(rows, []string{"  " + clock(change.At), change.Task, show.StateName(change.To), change.Why})
		}
	}
	c.table(rows)
	if failure := shown.Outcome.GetFailure(); failure != nil {
		c.printf("\nFailed: %s\n", failure.Explanation)
	}
	if value := shown.Outcome.GetValue(); value != nil {
		c.printf("\nValue:\n%s\n", show.Value(value))
	}
	return nil
}

// attempts says what did the work, in the tasks that are shown.
func (c CLI) attempts(tasks []*taskv1.Task, shown func(string) bool) {
	rows := [][]string{{"TASK", "ATTEMPT", "IMPLEMENTATION", "COMMIT", "MODELS", "TOKENS"}}
	for _, t := range tasks {
		if !shown(t.Id) {
			continue
		}
		for first, last := 0, 0; first < len(t.Attempts); first, last = last+1, last+1 {
			for last+1 < len(t.Attempts) && sharesRow(t.Attempts[last], t.Attempts[last+1]) {
				last++
			}
			a := t.Attempts[last]
			numbers := strconv.Itoa(int(a.Number))
			if first < last {
				numbers = strconv.Itoa(int(t.Attempts[first].Number)) + "-" + numbers
			}
			rows = append(rows, []string{t.Id, numbers,
				a.Implementation + " " + a.ImplementationVersion, show.Commit(a), show.Models(a), show.Tokens(a)})
		}
	}
	if len(rows) > 1 {
		c.printf("\nAttempts:\n")
		c.table(rows)
	}
}

// sharesRow reports whether an attempt and the next one at its task are shown
// together: the first was only postponed, and the same did both.
func sharesRow(a, next *taskv1.Attempt) bool {
	return a.State == taskv1.AttemptState_ATTEMPT_STATE_POSTPONED &&
		a.Implementation == next.Implementation && a.ImplementationVersion == next.ImplementationVersion &&
		a.Build == next.Build && slices.Equal(a.Models, next.Models) && show.Tokens(a) == show.Tokens(next)
}

// summarized returns a history in which a task that was postponed several times
// in a row, with only the starts of its attempts in between, shows the first
// start and the last postponement, which says how often.
func summarized(history []*taskv1.Transition) []*taskv1.Transition {
	const postponed = "postponed: "
	// row is what one task's latest postponements in a row have come to.
	type row struct {
		times, last int
		starts      []int // Since the last postponement.
	}
	rows := map[string]row{}
	shown := slices.Clone(history)
	for i, change := range history {
		r := rows[change.Task]
		switch {
		case change.From == taskv1.State_STATE_READY && change.To == taskv1.State_STATE_RUNNING:
			if r.times > 0 {
				r.starts = append(r.starts, i)
			}
		case change.From == taskv1.State_STATE_RUNNING && change.To == taskv1.State_STATE_READY &&
			strings.HasPrefix(change.Why, postponed):
			if r.times > 0 {
				shown[r.last] = nil
				for _, start := range r.starts {
					shown[start] = nil
				}
				again := proto.CloneOf(change)
				again.Why = fmt.Sprintf("postponed %d times: %s", r.times+1, strings.TrimPrefix(change.Why, postponed))
				shown[i] = again
			}
			r = row{times: r.times + 1, last: i}
		default:
			r = row{}
		}
		rows[change.Task] = r
	}
	return slices.DeleteFunc(shown, func(change *taskv1.Transition) bool { return change == nil })
}

func (c CLI) questions(ctx context.Context, _ []string) error {
	response, err := c.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{WaitingForPerson: true}))
	if err != nil {
		return err
	}
	if len(response.Msg.Tasks) == 0 {
		c.printf("nothing waits for you\n")
	}
	for _, t := range response.Msg.Tasks {
		how := "answer with a " + show.AnswerForm(t)
		if t.Stalled {
			how = fmt.Sprintf("only a server with version %d of its contract accepts an answer", t.ContractVersion)
		}
		c.printf("%s asks for %s:\n%s\n%s\n\n", t.Id, show.ShortName(t.Contract), show.Value(t.CompleteInput), how)
	}
	return nil
}

func (c CLI) answer(ctx context.Context, args []string) error {
	id, text := args[0], args[1]
	found, err := c.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		return err
	}
	d, err := contract.Find(found.Msg.Task.Contract)
	if err != nil {
		return err
	}
	// A contract is only found together with its types.
	kind, _ := protoregistry.GlobalTypes.FindMessageByName(d.Output)
	value, packed := kind.New().Interface(), &anypb.Any{}
	if err = protojson.Unmarshal([]byte(text), value); err == nil {
		err = packed.MarshalFrom(value)
	}
	if err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}
	if _, err := c.Tasks.Answer(ctx, connect.NewRequest(&taskv1.AnswerRequest{Id: id, By: c.Person, ContractVersion: d.Version, Value: packed})); err != nil {
		return err
	}
	c.printf("answered %s\n", id)
	return nil
}

func (c CLI) cancel(ctx context.Context, args []string) error {
	response, err := c.Tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{Id: args[0], Reason: args[1]}))
	if err != nil {
		return err
	}
	c.printf("%s is %s\n", args[0], show.State(response.Msg.Task))
	return nil
}

func (c CLI) items(ctx context.Context, args []string) error {
	prefix := strings.Join(args, "")
	response, err := c.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{Prefix: prefix}))
	if err != nil {
		return err
	}
	rows := [][]string{{"ITEM", "VERSION", "TYPE"}}
	for _, item := range response.Msg.Items {
		rows = append(rows, []string{item.Ref.GetItem(), strconv.Itoa(int(item.Ref.GetVersion())), show.ShortName(item.Type)})
	}
	c.table(rows)
	return nil
}

func (c CLI) item(ctx context.Context, args []string) error {
	request := &knowledgev1.GetVersionRequest{Item: args[0]}
	if len(args) > 1 {
		version, err := strconv.ParseInt(args[1], 10, 32)
		if err != nil {
			return ErrUsage
		}
		request.Version = int32(version)
	}
	response, err := c.Knowledge.GetVersion(ctx, connect.NewRequest(request))
	if err != nil {
		return err
	}
	v := response.Msg.Version
	c.printf("%s, version %d\nfrom %s at %s\n\n%s\n", v.Ref.GetItem(), v.Ref.GetVersion(), v.Source.GetUri(), v.Source.GetRevision(), show.Value(v.Value))
	return nil
}

func (c CLI) views(ctx context.Context, args []string) error {
	response, err := c.Views.ListViews(ctx, connect.NewRequest(&viewv1.ListViewsRequest{Contract: args[0]}))
	if err != nil {
		return err
	}
	rows := [][]string{{"VIEW", "STORED", "BY", "RETIRED"}}
	for _, v := range response.Msg.Views {
		rows = append(rows, []string{strconv.FormatInt(v.Id, 10), clock(v.StoredAt), v.Producer.GetImplementation(), v.Retirement.GetReason()})
	}
	c.table(rows)
	return nil
}

func (c CLI) retire(ctx context.Context, args []string) error {
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return ErrUsage
	}
	if _, err := c.Views.RetireView(ctx, connect.NewRequest(&viewv1.RetireViewRequest{Id: id, Reason: args[1]})); err != nil {
		return err
	}
	c.printf("retired view %d\n", id)
	return nil
}

func clock(t *timestamppb.Timestamp) string { return t.AsTime().Local().Format("2006-01-02 15:04:05") }
