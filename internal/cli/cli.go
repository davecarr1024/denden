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
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/drift"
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
  review [-cap DOLLARS] [-key ID] REPOSITORY BASE HEAD
               review the commits from a base to a head once; the repository is
               a public one on GitHub, such as owner/name, and each commit is
               given by its full ID
  tasks        list root tasks
  task ID      show a task: its children, attempts, cost, history, and outcome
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

// maxCap is more than any check should cost, in dollars.
const maxCap = 1000

// ErrUsage reports arguments that a command cannot use.
var ErrUsage = errors.New("wrong arguments")

// CLI talks to a server on behalf of a person.
type CLI struct {
	Tasks     taskv1connect.TaskServiceClient
	Knowledge knowledgev1connect.KnowledgeServiceClient
	Views     viewv1connect.ViewServiceClient
	GitHub    drift.GitHub
	// Person is who answers questions.
	Person string
	// Command is how this program is called, for advice on what to run next.
	Command string
	Out     io.Writer
	Now     func() time.Time
}

// command is something a person can ask for, with how many arguments it takes.
type command struct {
	least, most int
	run         func(CLI, context.Context, []string) error
}

var commands = map[string]command{
	"drift":     {2, math.MaxInt, CLI.drift},
	"review":    {3, math.MaxInt, CLI.review},
	"tasks":     {0, 0, CLI.tasks},
	"task":      {1, 1, CLI.task},
	"questions": {0, 0, CLI.questions},
	"answer":    {2, 2, CLI.answer},
	"cancel":    {2, 2, CLI.cancel},
	"items":     {0, 1, CLI.items},
	"item":      {1, 2, CLI.item},
	"views":     {1, 1, CLI.views},
	"retire":    {2, 2, CLI.retire},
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
	r, err := c.paid("drift", args)
	if err != nil {
		return err
	}
	if len(r.args) < 2 {
		return ErrUsage
	}
	var repositories []*driftv1.Repository
	for _, name := range r.args {
		repository, err := c.GitHub.Resolve(ctx, name)
		if err != nil {
			return err
		}
		repositories = append(repositories, repository)
	}
	again := fmt.Sprintf("%s drift -key %s -cap %v", c.Command, r.key, r.dollars)
	for _, repository := range repositories {
		again += " " + repository.Name + "@" + repository.Commit
	}
	h, err := work.Submit(ctx, r.client(c), r.key, drift.CheckDrift,
		&driftv1.CheckDriftRequest{Record: repositories[0], Projects: repositories[1:]})
	return c.started(h.ID, err, again)
}

func (c CLI) review(ctx context.Context, args []string) error {
	r, err := c.paid("review", args)
	if err != nil {
		return err
	}
	if len(r.args) != 3 {
		return ErrUsage
	}
	change := &reviewv1.Change{Repository: r.args[0], Base: r.args[1], Head: r.args[2]}
	h, err := work.Submit(ctx, r.client(c), r.key, review.ReviewChange, &reviewv1.ReviewChangeRequest{Change: change})
	return c.started(h.ID, err, fmt.Sprintf("%s review -key %s -cap %v %s %s %s",
		c.Command, r.key, r.dollars, change.Repository, change.Base, change.Head))
}

// paidRequest is a command that may start paid work.
type paidRequest struct {
	dollars float64
	key     string
	args    []string
}

func (c CLI) paid(name string, args []string) (paidRequest, error) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dollars := flags.Float64("cap", 0, "")
	// The random end keeps apart two requests that start in the same second.
	key := flags.String("key", name+"-"+c.Now().UTC().Format("20060102-150405")+"-"+strings.ToLower(rand.Text()[:4]), "")
	if err := flags.Parse(args); err != nil {
		return paidRequest{}, ErrUsage
	}
	if !(*dollars >= 0 && *dollars <= maxCap) {
		return paidRequest{}, fmt.Errorf("the cap must be from 0 to %d dollars", maxCap)
	}
	return paidRequest{*dollars, *key, flags.Args()}, nil
}

func (r paidRequest) client(c CLI) work.Client {
	return work.Client{Tasks: c.Tasks, CapMicrodollars: int64(math.Round(r.dollars * 1e6))}
}

// started says what became of a submission, and if that is not known, how to
// try it again without starting it twice.
func (c CLI) started(id string, err error, again string) error {
	if code := connect.CodeOf(err); code == connect.CodeInvalidArgument || code == connect.CodeFailedPrecondition {
		return err // The server refused it.
	}
	if err != nil {
		// The same request under the same key finds it instead of starting
		// another.
		return fmt.Errorf("%w\nit may have started all the same, so try again with:\n%s", err, again)
	}
	c.printf("started %s\n", id)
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
		c.printf("\nSpent or set aside: %s of %s. A paid task that needs more than is left stays ready.\n",
			show.Dollars(tree.Committed()), show.Dollars(tree.Task(root).CapMicrodollars))
	}
	c.attempts(listed.Msg.Tasks, below)
	c.printf("\nHistory:\n")
	rows = nil
	for _, change := range history.Msg.Transitions {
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
	rows := [][]string{{"TASK", "ATTEMPT", "IMPLEMENTATION", "COMMIT", "MODELS"}}
	for _, t := range tasks {
		if !shown(t.Id) {
			continue
		}
		for _, a := range t.Attempts {
			rows = append(rows, []string{t.Id, strconv.Itoa(int(a.Number)),
				a.Implementation + " " + a.ImplementationVersion, show.Commit(a), show.Models(a)})
		}
	}
	if len(rows) > 1 {
		c.printf("\nAttempts:\n")
		c.table(rows)
	}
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
