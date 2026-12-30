package scheduler_test

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/view"
)

const (
	limit = 30 * time.Second
	lease = time.Hour

	look   = "denden.testing.v1.WritingService.Look"
	study  = "denden.testing.v1.WritingService.Study"
	draft  = "denden.testing.v1.WritingService.Draft"
	review = "denden.testing.v1.WritingService.Review"
)

// server is one scheduler as a test uses it. Unless their names start with
// try, its methods expect success.
type server struct {
	*scheduler.Service
	t    *testing.T
	pool *pgxpool.Pool
	logs *servertest.Logs
}

// serve runs a scheduler on a pool.
func serve(t *testing.T, pool *pgxpool.Pool, lease time.Duration) server {
	logs := &servertest.Logs{}
	return server{
		Service: scheduler.NewService(pool, logs.Logger(), scheduler.Options{
			Lease: lease, MonthlyBudget: math.MaxInt64, Paid: []string{study}, Human: func(contract string) bool { return contract == review },
		}),
		t: t, pool: pool, logs: logs,
	}
}

// in returns the same server for use in a subtest.
func (s server) in(t *testing.T) server {
	s.t = t
	return s
}

func (s server) trySubmit(request *taskv1.SubmitRequest) (*taskv1.Task, error) {
	response, err := s.Submit(s.t.Context(), connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg.Task, nil
}

func (s server) submit(key string, work tt.Work) *taskv1.Task {
	s.t.Helper()
	return s.submitChild(nil, key, work)
}

func (s server) submitChild(owner *taskv1.Lease, key string, work tt.Work) *taskv1.Task {
	s.t.Helper()
	submitted, err := s.trySubmit(work.Request(key, owner))
	if err != nil {
		s.t.Fatalf("submit %s: %v", key, err)
	}
	return submitted
}

func (s server) get(id string) *taskv1.Task {
	s.t.Helper()
	response, err := s.Get(s.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		s.t.Fatalf("get %s: %v", id, err)
	}
	return response.Msg.Task
}

func (s server) history(root string) []*taskv1.Transition {
	s.t.Helper()
	response, err := s.History(s.t.Context(), connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
	if err != nil {
		s.t.Fatalf("history of %s: %v", root, err)
	}
	return response.Msg.Transitions
}

func (s server) list(request *taskv1.ListRequest) []string {
	s.t.Helper()
	response, err := s.List(s.t.Context(), connect.NewRequest(request))
	if err != nil {
		s.t.Fatalf("list {%v}: %v", request, err)
	}
	ids := []string{}
	for _, listed := range response.Msg.Tasks {
		ids = append(ids, listed.Id)
	}
	return ids
}

// offer returns an implementation of a contract that costs nothing.
func offer(contract string) *taskv1.Offer { return costing(contract, 0) }

func costing(contract string, most int64) *taskv1.Offer {
	return &taskv1.Offer{
		Contract: contract, ContractVersion: 1, Implementation: "pen", ImplementationVersion: "v2", MaxMicrodollars: most,
	}
}

func (s server) tryClaim(worker string, offers ...*taskv1.Offer) (*taskv1.ClaimResponse, error) {
	response, err := s.Claim(s.t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: worker, Offers: offers}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

// claim starts an attempt at the task that is next for some offers. An empty ID
// says that there is none.
func (s server) claim(want string, offers ...*taskv1.Offer) *taskv1.Lease {
	s.t.Helper()
	claimed, err := s.tryClaim("ann", offers...)
	if err != nil {
		s.t.Fatalf("claim %q: %v", want, err)
	}
	if got := claimed.Task.GetId(); got != want {
		s.t.Fatalf("claimed %q, want %q", got, want)
	}
	return claimed.Lease
}

func (s server) tryFinish(lease *taskv1.Lease, result *taskv1.FinishRequest) (*taskv1.Task, error) {
	result = proto.CloneOf(result)
	result.Lease = lease
	response, err := s.Finish(s.t.Context(), connect.NewRequest(result))
	if err != nil {
		return nil, err
	}
	return response.Msg.Task, nil
}

func (s server) finish(lease *taskv1.Lease, result *taskv1.FinishRequest) *taskv1.Task {
	s.t.Helper()
	finished, err := s.tryFinish(lease, result)
	if err != nil {
		s.t.Fatalf("finish %s: %v", lease.Task, err)
	}
	return finished
}

func note(text string) *taskv1.FinishRequest {
	return &taskv1.FinishRequest{Result: &taskv1.FinishRequest_Value{Value: tt.Pack(tt.Note(text))}}
}

func handOff(key string) *taskv1.FinishRequest {
	return &taskv1.FinishRequest{Result: &taskv1.FinishRequest_HandOffTo{HandOffTo: key}}
}

func postpone(delay time.Duration) *taskv1.FinishRequest {
	return &taskv1.FinishRequest{Result: &taskv1.FinishRequest_Postpone{
		Postpone: &taskv1.Postponement{Delay: durationpb.New(delay), WaitingFor: "the tide"},
	}}
}

func (s server) expire() {
	s.t.Helper()
	if err := s.ExpireLeases(s.t.Context()); err != nil {
		s.t.Fatalf("expire leases: %v", err)
	}
}

func (s server) tryCancel(id string) error {
	_, err := s.Cancel(s.t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: id, Reason: "rain"}))
	return err
}

func (s server) tryAnswer(id string, answer proto.Message) (*taskv1.Task, error) {
	response, err := s.Answer(s.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: id, By: "dave", ContractVersion: 1, Value: tt.Pack(answer)}))
	if err != nil {
		return nil, err
	}
	return response.Msg.Task, nil
}

func (s server) tryRenew(lease *taskv1.Lease) (*taskv1.RenewResponse, error) {
	response, err := s.Renew(s.t.Context(), connect.NewRequest(&taskv1.RenewRequest{Lease: lease}))
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}

func (s server) tryReportUsage(lease *taskv1.Lease, microdollars int64) error {
	_, err := s.ReportUsage(s.t.Context(), connect.NewRequest(&taskv1.ReportUsageRequest{
		Lease: lease, Usage: &taskv1.Usage{Microdollars: microdollars},
	}))
	return err
}

func (s server) expectState(id string, want taskv1.State) {
	s.t.Helper()
	if got := s.get(id).State; got != want {
		s.t.Errorf("%s is %s, want %s", id, got, want)
	}
}

func (s server) expectNote(id, want string) {
	s.t.Helper()
	if got := s.get(id).Outcome.GetValue(); !proto.Equal(got, tt.Pack(tt.Note(want))) {
		s.t.Errorf("%s returned {%v}, want the note %q", id, got, want)
	}
}

// expectHistory checks every transition of a tree, written like "job ready".
// Each must start from where the one before it left the task.
func (s server) expectHistory(root string, want ...string) {
	s.t.Helper()
	var got []string
	states := map[string]taskv1.State{}
	for _, moved := range s.history(root) {
		if moved.From != states[moved.Task] {
			s.t.Errorf("%s moved from %s, but was %s", moved.Task, moved.From, states[moved.Task])
		}
		states[moved.Task] = moved.To
		got = append(got, moved.Task+" "+strings.ToLower(strings.TrimPrefix(moved.To.String(), "STATE_")))
	}
	if !slices.Equal(got, want) {
		s.t.Errorf("history of %s is\n%q, want\n%q", root, got, want)
	}
}

// views returns every view of a contract, oldest first.
func (s server) views(contract string) []*viewv1.View {
	s.t.Helper()
	service := view.NewService(s.pool, s.logs.Logger())
	response, err := service.ListViews(s.t.Context(), connect.NewRequest(&viewv1.ListViewsRequest{Contract: contract}))
	if err != nil {
		s.t.Fatalf("list views: %v", err)
	}
	var views []*viewv1.View
	for _, summary := range slices.Backward(response.Msg.Views) {
		found, err := service.GetView(s.t.Context(), connect.NewRequest(&viewv1.GetViewRequest{Id: summary.Id}))
		if err != nil {
			s.t.Fatalf("get view %d: %v", summary.Id, err)
		}
		views = append(views, found.Msg.View)
	}
	return views
}

// expectViews checks the notes in the views of a contract, oldest first.
func (s server) expectViews(contract string, want ...string) {
	s.t.Helper()
	stored := s.views(contract)
	if len(stored) != len(want) {
		s.t.Fatalf("%s has views %v, want %q", contract, stored, want)
	}
	for i, v := range stored {
		if !proto.Equal(v.Value, tt.Pack(tt.Note(want[i]))) {
			s.t.Errorf("view %d of %s holds {%v}, want %q", i+1, contract, v.Value, want[i])
		}
	}
}

// executor is a pool or a transaction.
type executor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// rewrite changes a stored task behind the scheduler's back, as if time had
// passed or another version of this program had stored it.
func rewrite(t *testing.T, db executor, id string, change func(*taskv1.Task)) {
	t.Helper()
	var record []byte
	if err := db.QueryRow(t.Context(), "SELECT record FROM tasks WHERE id = $1", id).Scan(&record); err != nil {
		t.Fatalf("read %s: %v", id, err)
	}
	stored := &taskv1.Task{}
	if err := proto.Unmarshal(record, stored); err != nil {
		t.Fatal(err)
	}
	change(stored)
	record, err := proto.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var notBefore, deadline *time.Time
	if stored.NotBefore != nil {
		notBefore = new(stored.NotBefore.AsTime())
	}
	if stored.State == tt.Running {
		deadline = new(stored.Attempts[len(stored.Attempts)-1].Deadline.AsTime())
	}
	if _, err := db.Exec(t.Context(), `
		UPDATE tasks SET contract_version = $2, state = $3, not_before = $4, deadline = $5, record = $6 WHERE id = $1`,
		id, stored.ContractVersion, int32(stored.State), notBefore, deadline, record); err != nil {
		t.Fatalf("rewrite %s: %v", id, err)
	}
}

// otherVersion makes a task look as if it was submitted under a version of its
// contract that this program does not have.
func otherVersion(stored *taskv1.Task) { stored.ContractVersion = 7 }

// contents returns every stored row as text.
func contents(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var all strings.Builder
	for _, table := range []string{"trees", "tasks", "transitions", "views"} {
		rows, _ := pool.Query(t.Context(), fmt.Sprintf("SELECT r::text FROM %s r ORDER BY 1", table))
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		fmt.Fprintf(&all, "%s:\n%s\n", table, strings.Join(lines, "\n"))
	}
	return all.String()
}

// expectContents checks that nothing has changed since contents was called.
func (s server) expectContents(before string) {
	s.t.Helper()
	was, is := strings.Split(before, "\n"), strings.Split(contents(s.t, s.pool), "\n")
	for _, line := range is {
		if !slices.Contains(was, line) {
			s.t.Errorf("a row is new: %s", line)
		}
	}
	for _, line := range was {
		if !slices.Contains(is, line) {
			s.t.Errorf("a row is gone: %s", line)
		}
	}
}

func expectError(t *testing.T, err error, code connect.Code, want string) {
	t.Helper()
	if err == nil || connect.CodeOf(err) != code || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %v with %q", err, code, want)
	}
}

// expectHiddenFailure checks that the caller learns only that storage failed,
// while the log says what the scheduler was doing and why it failed.
func (s server) expectHiddenFailure(action string, err error, causes ...string) {
	s.t.Helper()
	if err == nil || err.Error() != "unavailable: storage is unavailable" {
		s.t.Errorf("%s returned %v, want only that storage is unavailable", action, err)
	}
	record := s.logs.Wait(s.t, "storage failed", servertest.Fields{"level": "ERROR", "action": action})
	for _, cause := range causes {
		if logged, _ := record["error"].(string); !strings.Contains(logged, cause) {
			s.t.Errorf("logged %q, want %q", logged, cause)
		}
	}
}

// background runs a call and returns a function that waits for its error.
func background(t *testing.T, call func() error) func() error {
	finished := make(chan error, 1)
	go func() { finished <- call() }()
	return func() error {
		t.Helper()
		return eventually.Receive(t, limit, "a call in the background", finished)
	}
}
