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
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/drift"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
)

// Usage describes the commands, one on each line.
const Usage = `  drift [-cap DOLLARS] [-key ID] RECORD PROJECT...
               compare what a record says with the projects themselves; each is
               a public GitHub repository such as owner/name;
               no paid work starts beyond the cap, which is 0 by default;
               the same request with the same key does not start a second check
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
	Out    io.Writer
	Now    func() time.Time
}

// command is something a person can ask for, with how many arguments it takes.
type command struct {
	least, most int
	run         func(CLI, context.Context, []string) error
}

var commands = map[string]command{
	"drift":     {2, math.MaxInt, CLI.drift},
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
	flags := flag.NewFlagSet("drift", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dollars := flags.Float64("cap", 0, "")
	// The random end keeps apart two checks that start in the same second.
	key := flags.String("key", "drift-"+c.Now().UTC().Format("20060102-150405")+"-"+strings.ToLower(rand.Text()[:4]), "")
	if err := flags.Parse(args); err != nil || flags.NArg() < 2 {
		return ErrUsage
	}
	if !(*dollars >= 0 && *dollars <= maxCap) {
		return fmt.Errorf("the cap must be from 0 to %d dollars", maxCap)
	}
	var repositories []*driftv1.Repository
	for _, name := range flags.Args() {
		r, err := c.GitHub.Resolve(ctx, name)
		if err != nil {
			return err
		}
		repositories = append(repositories, r)
	}
	client := work.Client{Tasks: c.Tasks, CapMicrodollars: int64(math.Round(*dollars * 1e6))}
	h, err := work.Submit(ctx, client, *key, drift.CheckDrift,
		&driftv1.CheckDriftRequest{Record: repositories[0], Projects: repositories[1:]})
	if code := connect.CodeOf(err); code == connect.CodeInvalidArgument || code == connect.CodeFailedPrecondition {
		return err // The server refused it.
	}
	if err != nil {
		// The check may have started although the answer was lost. The same
		// request under the same key finds it instead of starting another.
		again := fmt.Sprintf("scripts/denden drift -key %s -cap %v", *key, *dollars)
		for _, r := range repositories {
			again += " " + r.Name + "@" + r.Commit
		}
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
		rows = append(rows, []string{t.Id, state(t), shortName(t.Contract), clock(t.SubmittedAt)})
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
			rows = append(rows, []string{t.Id, state(t), fulfilledBy(t), strconv.Itoa(len(t.Attempts)), cost(t)})
		}
	}
	if shown == nil {
		return fmt.Errorf("there is no task %q", id)
	}
	c.table(rows)
	if tree := task.NewTree(listed.Msg.Tasks...); slices.ContainsFunc(listed.Msg.Tasks, maySpend) {
		c.printf("\nSpent or set aside: %s of %s. A paid task that needs more than is left stays ready.\n",
			dollars(tree.Committed()), dollars(tree.Task(root).CapMicrodollars))
	}
	c.printf("\nHistory:\n")
	rows = nil
	for _, change := range history.Msg.Transitions {
		if below(change.Task) {
			rows = append(rows, []string{"  " + clock(change.At), change.Task, stateName(change.To), change.Why})
		}
	}
	c.table(rows)
	if failure := shown.Outcome.GetFailure(); failure != nil {
		c.printf("\nFailed: %s\n", failure.Explanation)
	}
	if value := shown.Outcome.GetValue(); value != nil {
		c.printf("\nValue:\n%s\n", display(value))
	}
	return nil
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
		c.printf("%s asks for %s:\n%s\nanswer with a %s\n\n", t.Id, shortName(t.Contract), display(t.CompleteInput), answerForm(t))
	}
	return nil
}

// answerForm names the fields that an answer can have.
func answerForm(t *taskv1.Task) string {
	d, err := contract.Find(t.Contract)
	if err != nil {
		return "value that this program does not know"
	}
	// A contract is only found together with its types.
	found, _ := protoregistry.GlobalFiles.FindDescriptorByName(d.Output)
	var fields []string
	for i := range found.(protoreflect.MessageDescriptor).Fields().Len() {
		field := found.(protoreflect.MessageDescriptor).Fields().Get(i)
		kind := field.Kind().String()
		if field.IsList() {
			kind = "list of " + kind
		}
		fields = append(fields, fmt.Sprintf("%q: %s", field.JSONName(), kind))
	}
	return fmt.Sprintf("%s: {%s}", d.Output.Name(), strings.Join(fields, ", "))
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
	c.printf("%s is %s\n", args[0], state(response.Msg.Task))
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
		rows = append(rows, []string{item.Ref.GetItem(), strconv.Itoa(int(item.Ref.GetVersion())), shortName(item.Type)})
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
	c.printf("%s, version %d\nfrom %s at %s\n\n%s\n", v.Ref.GetItem(), v.Ref.GetVersion(), v.Source.GetUri(), v.Source.GetRevision(), display(v.Value))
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

// state describes where a task stands, including why it waits.
func state(t *taskv1.Task) string {
	switch {
	case t.State == taskv1.State_STATE_READY && t.Human:
		return "waiting for a person"
	case t.State == taskv1.State_STATE_READY && t.WaitingFor != "":
		return "waiting for " + t.WaitingFor
	default:
		return stateName(t.State)
	}
}

func stateName(s taskv1.State) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(s.String(), "STATE_"), "_", " "))
}

func fulfilledBy(t *taskv1.Task) string {
	switch {
	case t.ReusedView != 0:
		return fmt.Sprintf("view %d", t.ReusedView)
	case len(t.Attempts) == 0:
		return "-"
	default:
		return t.Attempts[len(t.Attempts)-1].Implementation
	}
}

// maySpend reports whether the contract of a task permits spending.
func maySpend(t *taskv1.Task) bool {
	d, err := contract.Find(t.Contract)
	return err == nil && slices.Contains(d.Effects, contractv1.Effect_EFFECT_SPEND_MONEY)
}

func dollars(micro int64) string { return fmt.Sprintf("$%.4f", float64(micro)/1e6) }

// cost adds up a task's own attempts, and apart from them the reservations
// whose real cost was never reported.
func cost(t *taskv1.Task) string {
	var spent, unknown int64
	for _, a := range t.Attempts {
		if a.Usage == nil && a.ReservedMicrodollars > 0 {
			unknown += a.ReservedMicrodollars
		}
		spent += a.Usage.GetMicrodollars()
	}
	if unknown > 0 {
		return fmt.Sprintf("%s and %s set aside, real cost unknown", dollars(spent), dollars(unknown))
	}
	return dollars(spent)
}

func clock(t *timestamppb.Timestamp) string { return t.AsTime().Local().Format("2006-01-02 15:04:05") }

func shortName(full string) string { return full[strings.LastIndex(full, ".")+1:] }

// display writes a value for a person to read.
func display(value *anypb.Any) string {
	message, err := value.UnmarshalNew()
	if err != nil {
		return fmt.Sprintf("a %s, which this program does not know", value.MessageName())
	}
	switch m := message.(type) {
	case *driftv1.Report:
		return m.Text
	case *driftv1.ChooseRequest:
		var b strings.Builder
		for i, f := range m.Findings.GetFindings() {
			_, _ = fmt.Fprintf(&b, "%d. %s\n   claim: %s\n   fact:  %s\n", i+1,
				drift.OneLine(f.Project), drift.Quote(f.Claim), drift.OneLine(f.Contradiction))
		}
		if b.Len() == 0 {
			return "Nothing was found, so there is nothing to accept."
		}
		return b.String() + "Accept the findings that are right by their numbers."
	}
	return protojson.MarshalOptions{Multiline: true}.Format(message)
}
