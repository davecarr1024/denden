package cli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/cli"
)

var watchedAt = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

// sight is what a server shows at one look of a watch.
type sight struct {
	unfinished, ended []*taskv1.Task
	trees             map[string][]*taskv1.Task
	// fails and stops name a read: "unfinished", "ended", or the root of a tree.
	// The first fails, and at the second the watch is stopped.
	fails, stops string
}

// scripted is a server that shows one sight after another, and then stops the watch.
type scripted struct {
	taskv1connect.TaskServiceClient
	sights []sight
	now    int
	stop   context.CancelFunc
	asked  [][]*taskv1.ListRequest
	paused []time.Duration
}

func (s *scripted) List(_ context.Context, req *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	shown := s.sights[s.now]
	s.asked[s.now] = append(s.asked[s.now], req.Msg)
	read, tasks := req.Msg.Root, shown.trees[req.Msg.Root]
	switch req.Msg.Progress {
	case taskv1.Progress_PROGRESS_UNFINISHED:
		read, tasks = "unfinished", shown.unfinished
	case taskv1.Progress_PROGRESS_ENDED:
		read, tasks = "ended", shown.ended
	}
	if read == shown.stops {
		s.stop()
	}
	if read == shown.fails || read == shown.stops {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("dial http://SECRET@server: refused"))
	}
	return connect.NewResponse(&taskv1.ListResponse{Tasks: tasks, ReadAt: timestamppb.New(watchedAt)}), nil
}

func (s *scripted) after(pause time.Duration) <-chan time.Time {
	s.paused = append(s.paused, pause)
	if s.now == len(s.sights)-1 {
		s.stop()
		return nil
	}
	s.now++
	next := make(chan time.Time, 1)
	next <- watchedAt
	return next
}

// watching runs a watch over these sights, and returns its lines without their times.
func watching(t *testing.T, sights ...sight) (string, *scripted) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	server := &scripted{sights: sights, stop: stop, asked: make([][]*taskv1.ListRequest, len(sights))}
	out := &bytes.Buffer{}
	person := cli.CLI{Tasks: server, Out: out, Now: func() time.Time { return watchedAt }, After: server.after}
	if err := person.Run(ctx, "watch", nil); err != nil {
		t.Fatal(err)
	}
	const at = `{"at":"2026-12-30T12:00:00Z",`
	if strings.Count(out.String(), at) != strings.Count(out.String(), "\n") {
		t.Errorf("not every line says when it was observed:\n%s", out)
	}
	return strings.ReplaceAll(out.String(), at, "{"), server
}

func said(t *testing.T, got string, lines ...string) {
	t.Helper()
	want := ""
	for _, line := range lines {
		want += line + "\n"
	}
	if got != want {
		t.Errorf("the watch said:\n%s\nwant:\n%s", got, want)
	}
}

func about(root, state, wait, task string) string {
	line := fmt.Sprintf(`{"event":"request","root":%q,"state":%q`, root, state)
	if wait != "" {
		line += fmt.Sprintf(`,"wait":%q`, wait)
	}
	if task != "" {
		line += fmt.Sprintf(`,"task":%q`, task)
	}
	return line + "}"
}

// in gives a task in a state. A running one has a lease that holds.
func in(id string, state taskv1.State) *taskv1.Task {
	task := &taskv1.Task{Id: id, State: state}
	if state == taskv1.State_STATE_RUNNING {
		task.Attempts = []*taskv1.Attempt{{Deadline: timestamppb.New(watchedAt.Add(time.Minute))}}
	}
	return task
}

const (
	blocked   = taskv1.State_STATE_BLOCKED
	queued    = taskv1.State_STATE_READY
	runs      = taskv1.State_STATE_RUNNING
	handedOff = taskv1.State_STATE_HANDED_OFF
	succeeded = taskv1.State_STATE_SUCCEEDED
	failed    = taskv1.State_STATE_FAILED
	cancelled = taskv1.State_STATE_CANCELLED
)

// tree shows one unfinished request with its tasks.
func tree(tasks ...*taskv1.Task) sight {
	return sight{unfinished: tasks[:1:1], trees: map[string][]*taskv1.Task{tasks[0].Id: tasks}}
}

func TestAWatchSaysWhatBecomesOfARequestFoundLater(t *testing.T) {
	t.Parallel()
	private, err := anypb.New(&changev1.ChangeRequest{Text: "SECRET request"})
	if err != nil {
		t.Fatal(err)
	}
	root := in("ask-1", handedOff)
	root.Input = private
	asks := in("ask-1/approve", queued)
	asks.Human, asks.CompleteInput = true, private
	later := timestamppb.New(watchedAt.Add(time.Hour))
	planned := in("ask-1/fix", queued)
	planned.NotBefore, planned.WaitingFor = later, "SECRET reason"
	planned.Attempts = []*taskv1.Attempt{{
		Quota: "claude-plan", EndedAt: timestamppb.New(watchedAt), PlanRetryAt: later, Explanation: "SECRET error",
	}}
	broke := in("ask-1", failed)
	broke.Input = private
	broke.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{
		Explanation: "SECRET explanation", Cause: "ask-1/fix",
	}}}

	writing := tree(root, in("ask-1/write", runs))
	writing.unfinished = append(writing.unfinished, in("drift-1", runs))
	got, server := watching(t,
		sight{},
		writing,
		writing,
		tree(root, in("ask-1/write", succeeded), asks),
		tree(root, planned),
		sight{ended: []*taskv1.Task{broke}},
		sight{ended: []*taskv1.Task{broke}},
	)
	said(t, got,
		about("ask-1", "handed off", "", "ask-1/write"),
		about("ask-1", "handed off", "owner", "ask-1/approve"),
		about("ask-1", "handed off", "plan_timer", "ask-1/fix"),
		about("ask-1", "failed", "", "ask-1/fix"),
	)
	// Only what looks like a request is read whole.
	if len(server.asked[1]) != 3 || server.asked[1][2].Root != "ask-1" || server.paused[0] != 10*time.Second {
		t.Errorf("asked %v and paused %v", server.asked[1], server.paused)
	}
}

func TestAWatchNamesEachWait(t *testing.T) {
	t.Parallel()
	all := sight{trees: map[string][]*taskv1.Task{}}
	var want []string
	add := func(wait string, state taskv1.State, task *taskv1.Task) {
		root := in(fmt.Sprintf("ask-%d", len(want)), state)
		task.Id = root.Id + "/step"
		all.unfinished = append(all.unfinished, root)
		all.trees[root.Id] = []*taskv1.Task{root, task}
		id := task.Id
		if wait == "" {
			id = ""
		}
		want = append(want, about(root.Id, strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(state.String(), "STATE_")), "_", " "), wait, id))
	}
	add("other_server", blocked, &taskv1.Task{State: blocked, Stalled: true})
	add("monthly_budget", handedOff, &taskv1.Task{State: queued, MonthlyHeldMicrodollars: 1})
	add("budget", handedOff, &taskv1.Task{State: queued, UnaffordableMicrodollars: 1})
	add("timer", handedOff, &taskv1.Task{State: queued, NotBefore: timestamppb.New(watchedAt.Add(time.Second))})
	add("queued", handedOff, &taskv1.Task{State: queued, NotBefore: timestamppb.New(watchedAt.Add(-time.Second))})
	add("", blocked, &taskv1.Task{State: blocked})
	// A lease that is over is no work, also before that is recorded.
	expired := &taskv1.Task{State: runs, Attempts: []*taskv1.Attempt{{Deadline: timestamppb.New(watchedAt)}}}
	add("", handedOff, expired)

	got, _ := watching(t, all)
	said(t, got, want...)
}

func TestAWatchSeesWhatEndedBeforeItWasSeenRunning(t *testing.T) {
	t.Parallel()
	box := "wish-" + strings.Repeat("a", 26)
	because := func(id, cause string) *taskv1.Task {
		task := in(id, failed)
		task.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Cause: cause}}}
		return task
	}
	got, server := watching(t, sight{}, sight{
		// It ended between the two lists, so the later one counts.
		unfinished: []*taskv1.Task{in(box, runs)},
		ended: []*taskv1.Task{
			// The name of the request before it does not make a cause a task of it.
			because("ask-3", "ask-3/SECRET of a worker"), because("ask-2", "SECRET of a worker"),
			in(box+"-step-2", cancelled), in(box, succeeded),
			in("drift-1", succeeded), in("ask-x", succeeded), in("wish-short", succeeded), in("docs-1-step-1", succeeded),
		},
	})
	said(t, got,
		about(box, "succeeded", "", ""),
		about(box+"-step-2", "cancelled", "", ""),
		about("ask-2", "failed", "", "ask-2"),
		about("ask-3", "failed", "", "ask-3"),
	)
	if len(server.asked[1]) != 2 {
		t.Errorf("asked %v, want only the two lists", server.asked[1])
	}
}

func TestAWatchReadsABoundedNumberAndSaysWhatItLeavesOut(t *testing.T) {
	t.Parallel()
	many := sight{trees: map[string][]*taskv1.Task{}}
	var first, next []string
	for i := range 101 {
		id := fmt.Sprintf("ask-%d", i)
		many.unfinished = append(many.unfinished, in(id, queued))
		many.trees[id] = many.unfinished[i:]
		switch {
		case i < 20:
			first = append(first, about(id, "ready", "queued", id))
		case i < 40:
			next = append(next, about(id, "ready", "queued", id))
		}
	}
	got, server := watching(t, many, many)
	want := append(first, `{"event":"partial","reasons":["open_list_full","requests_unread"]}`)
	// The next look reads the next ones, and does not repeat what is partial.
	said(t, got, append(want, next...)...)
	for i, asked := range server.asked {
		if len(asked) != 22 || asked[0].Limit != 101 || asked[1].Limit != 50 || !asked[0].Roots || !asked[1].Roots {
			t.Errorf("look %d asked %d times: %v", i, len(asked), asked[:2])
		}
	}
}

func TestAWatchReadsInTurnAllThatItFound(t *testing.T) {
	t.Parallel()
	some := sight{trees: map[string][]*taskv1.Task{}}
	ends := sight{trees: map[string][]*taskv1.Task{}}
	for i := range 21 {
		id := fmt.Sprintf("ask-%d", i)
		some.unfinished = append(some.unfinished, in(id, queued))
		some.trees[id] = some.unfinished[i:]
		ends.trees[id] = []*taskv1.Task{in(id, succeeded)}
	}
	got, _ := watching(t, some, some, ends, ends)
	// The one left out has its turn at the next look. Those that are no longer
	// listed are read in turn too, to say what became of them.
	if !strings.Contains(got, about("ask-20", "ready", "queued", "ask-20")) ||
		strings.Count(got, `"state":"succeeded"`) != 21 || !strings.HasSuffix(got, `{"event":"covered"}`+"\n") {
		t.Errorf("the watch said:\n%s", got)
	}
}

func TestAWatchRemembersARequestThatItCouldNotRead(t *testing.T) {
	t.Parallel()
	unread := tree(in("ask-1", runs))
	unread.fails = "ask-1"
	got, _ := watching(t, unread, sight{trees: map[string][]*taskv1.Task{"ask-1": {in("ask-1", succeeded)}}})
	said(t, got,
		`{"event":"partial","reasons":["requests_unread"]}`,
		about("ask-1", "succeeded", "", ""),
		`{"event":"covered"}`,
	)
}

func TestAWatchSaysThatItMayHaveMissedEndedWork(t *testing.T) {
	t.Parallel()
	ended := func(from int) sight {
		var s sight
		for i := range 50 {
			s.ended = append(s.ended, in(fmt.Sprintf("drift-%d", from+i), succeeded))
		}
		return s
	}
	got, _ := watching(t, ended(0), ended(49), ended(99))
	said(t, got, `{"event":"gap"}`)
}

func TestAWatchReportsADisconnectAndRecovery(t *testing.T) {
	t.Parallel()
	running := tree(in("ask-1", runs))
	with := func(change func(*sight)) sight {
		s := running
		change(&s)
		return s
	}
	got, _ := watching(t,
		with(func(s *sight) { s.fails = "unfinished" }),
		with(func(s *sight) { s.fails = "ended" }),
		running,
		with(func(s *sight) { s.fails = "unfinished" }),
		running,
		with(func(s *sight) { s.fails = "ask-1" }),
		with(func(s *sight) { s.trees = nil }),
		running,
		// Absent from both lists is no end.
		sight{trees: running.trees},
	)
	said(t, got,
		`{"event":"disconnected"}`,
		`{"event":"recovered"}`,
		about("ask-1", "running", "", "ask-1"),
		`{"event":"disconnected"}`,
		`{"event":"recovered"}`,
		`{"event":"partial","reasons":["requests_unread"]}`,
		`{"event":"covered"}`,
	)
}

func TestAStoppedWatchSaysNothingOfWhatItCouldNotRead(t *testing.T) {
	t.Parallel()
	for _, read := range []string{"unfinished", "ended", "ask-1"} {
		interrupted := tree(in("ask-1", runs))
		interrupted.stops = read
		got, _ := watching(t, interrupted)
		said(t, got)
	}
}

// full is a log that takes no more.
type full struct{}

func (full) Write([]byte) (int, error) { return 0, errors.New("no room") }

func TestAWatchStopsOnWhatItCannotDo(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"-every", "1s"}, {"-every", "6m"}, {"-every", "soon"}, {"-every=10s", "more"}} {
		if err := (cli.CLI{Out: &bytes.Buffer{}}).Run(t.Context(), "watch", args); err == nil {
			t.Errorf("watch %v ran", args)
		}
	}
	server := &scripted{sights: []sight{{fails: "unfinished"}}, asked: make([][]*taskv1.ListRequest, 1)}
	person := cli.CLI{Tasks: server, Out: full{}, Now: time.Now}
	if err := person.Run(t.Context(), "watch", []string{"-every", "30s"}); err == nil || err.Error() != "no room" {
		t.Errorf("a watch that cannot write gave %v", err)
	}
}
