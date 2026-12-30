package cli_test

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/cli"
)

var errPrivate = errors.New("dial http://SECRET@server: refused")

// cancellable is a server with some root tasks, which can be cancelled.
type cancellable struct {
	taskv1connect.TaskServiceClient
	mu    sync.Mutex
	tasks map[string]*taskv1.Task
	// unreadable makes every read fail from the one with this number on, if it is set.
	unreadable, reads int
	// arrives is what becomes of a task when its cancellation arrives. Nil cancels it.
	arrives func(t *taskv1.Task, reason string)
	// loses makes the reply to a cancellation get lost.
	loses bool
	asked []*taskv1.CancelRequest
}

func (s *cancellable) Get(_ context.Context, req *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	if s.unreadable != 0 && s.reads >= s.unreadable {
		return nil, connect.NewError(connect.CodeUnavailable, errPrivate)
	}
	found := s.tasks[req.Msg.Id]
	if found == nil {
		return nil, connect.NewError(connect.CodeNotFound, errPrivate)
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: proto.CloneOf(found)}), nil
}

func (s *cancellable) Cancel(_ context.Context, req *connect.Request[taskv1.CancelRequest]) (*connect.Response[taskv1.CancelResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, req.Msg)
	found := s.tasks[req.Msg.Id]
	arrives := s.arrives
	if arrives == nil {
		arrives = cancelledFor
	}
	arrives(found, req.Msg.Reason)
	if s.loses {
		return nil, connect.NewError(connect.CodeUnavailable, errPrivate)
	}
	return connect.NewResponse(&taskv1.CancelResponse{Task: proto.CloneOf(found)}), nil
}

func cancelledFor(t *taskv1.Task, reason string) {
	t.State = cancelled
	t.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Explanation: "cancelled: " + reason}}}
}

func having(t *testing.T, tasks ...*taskv1.Task) *cancellable {
	t.Helper()
	private, err := anypb.New(&changev1.ChangeRequest{Text: "SECRET request"})
	if err != nil {
		t.Fatal(err)
	}
	s := &cancellable{tasks: map[string]*taskv1.Task{}}
	for _, task := range tasks {
		task.Input = private
		s.tasks[task.Id] = task
	}
	return s
}

// appended is a file that several commands append to. It takes only so many lines.
type appended struct {
	mu    sync.Mutex
	text  bytes.Buffer
	lines int
}

func (l *appended) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lines == 0 {
		return 0, errors.New("no room")
	}
	l.lines--
	return l.text.Write(p)
}

var callID = regexp.MustCompile(`"call":"[A-Z2-7]{26}"`)

// written returns the lines without their times and with their call IDs hidden.
func (l *appended) written(t *testing.T) string {
	t.Helper()
	const at = `{"at":"2026-12-30T12:00:00Z",`
	got := l.text.String()
	if strings.Count(got, at) != strings.Count(got, "\n") || strings.Contains(got, "SECRET") {
		t.Errorf("a line has no time, or holds private text:\n%s", got)
	}
	return callID.ReplaceAllString(strings.ReplaceAll(got, at, "{"), `"call":"ID"`)
}

func cancelWatched(t *testing.T, server *cancellable, out *appended, root, state, category string) error {
	t.Helper()
	person := cli.CLI{Tasks: server, Out: out, Now: func() time.Time { return watchedAt }}
	err := person.Run(t.Context(), "watch-cancel", []string{root, state, category})
	if err != nil && strings.Contains(err.Error(), "SECRET") {
		t.Errorf("the error holds private text: %v", err)
	}
	return err
}

const (
	intended  = `{"event":"cancel_intent","root":"ask-1","state":"running","category":"wrong-scope","call":"ID"}`
	lostReply = `{"event":"cancel_reply","root":"ask-1","category":"wrong-scope","call":"ID","reply":"unknown"}`
)

func replied(state, more string) string {
	return `{"event":"cancel_reply","root":"ask-1","state":"` + state + `","category":"wrong-scope","call":"ID","reply":"received"` + more + `}`
}

func observedAs(state, more string) string {
	return `{"event":"cancel_observed","root":"ask-1","state":"` + state + `","category":"wrong-scope","call":"ID"` + more + `}`
}

const (
	byUs     = `,"cancelled_by":"this_call"`
	notShown = `,"cancelled_by":"not_shown"`
)

func TestACancellationFromAWatchIsRefused(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		root, state string
		server      *cancellable
		line        string
	}{
		"a child":            {"ask-1/write", "running", having(t, in("ask-1/write", runs)), `"root":"\"ask-1/write\"","why":"not_a_root"`},
		"no request":         {"build-1", "running", having(t, in("build-1", runs)), `"root":"\"build-1\"","why":"not_a_request"`},
		"a made-up state":    {"ask-1", "SECRET", having(t, in("ask-1", runs)), `"root":"ask-1","why":"unknown_state"`},
		"no state":           {"ask-1", "unspecified", having(t, in("ask-1", runs)), `"root":"ask-1","why":"unknown_state"`},
		"a newer state":      {"ask-1", "running", having(t, in("ask-1", taskv1.State(99))), `"root":"ask-1","why":"unknown_state"`},
		"a missing root":     {"ask-1", "running", having(t), `"root":"ask-1","why":"missing"`},
		"an unreadable root": {"ask-1", "running", &cancellable{unreadable: 1}, `"root":"ask-1","why":"unread"`},
		"an ended root":      {"ask-1", "succeeded", having(t, in("ask-1", succeeded)), `"root":"ask-1","state":"succeeded","why":"ended"`},
		"a changed state":    {"ask-1", "handed off", having(t, in("ask-1", runs)), `"root":"ask-1","state":"running","why":"changed_state"`},
	} {
		out := &appended{lines: 9}
		err := cancelWatched(t, test.server, out, test.root, test.state, "wrong-scope")
		if want := `{"event":"cancel_refused",` + test.line + "}\n"; err == nil || out.written(t) != want {
			t.Errorf("%s: %v, and wrote %s", name, err, out.written(t))
		}
		if len(test.server.asked) != 0 {
			t.Errorf("%s was cancelled", name)
		}
	}
}

func TestARefusedIDCannotForgeALineOrFillTheLog(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("9", 100_000)
	for name, test := range map[string]struct{ id, root, why string }{
		"a new line":          {"x\n{\"event\":\"gap\"}", `"\"x\\n{\\\"event\\\":\\\"gap\\\"}\""`, "not_a_request"},
		"a reversal":          {"x\u202ey", `"\"x\\u202ey\""`, "not_a_request"},
		"a long one":          {"x" + long, `"\"x` + long[:99] + `\"..."`, "not_a_request"},
		"a long request name": {"ask-" + long, `"\"ask-` + long[:96] + `\"..."`, "missing"},
	} {
		out := &appended{lines: 9}
		err := cancelWatched(t, having(t), out, test.id, "running", "wrong-scope")
		want := `{"event":"cancel_refused","root":` + test.root + `,"why":"` + test.why + "\"}\n"
		if got := out.written(t); err == nil || got != want {
			t.Errorf("%s: %v, and wrote %s", name, err, got)
		}
	}
}

func TestACancellationFromAWatchNeedsAKnownCategory(t *testing.T) {
	t.Parallel()
	server, out := having(t, in("ask-1", runs)), &appended{lines: 9}
	if err := cancelWatched(t, server, out, "ask-1", "running", "SECRET"); !errors.Is(err, cli.ErrUsage) {
		t.Errorf("error %v, want the usage", err)
	}
	said(t, out.written(t))
}

func TestNothingIsCancelledIfTheIntentCannotBeWritten(t *testing.T) {
	t.Parallel()
	server := having(t, in("ask-1", runs))
	if err := cancelWatched(t, server, &appended{}, "ask-1", "running", "wrong-scope"); err == nil || len(server.asked) != 0 {
		t.Errorf("error %v after asking %v", err, server.asked)
	}
}

func TestWhatCameOfACancellationFromAWatchIsRecorded(t *testing.T) {
	t.Parallel()
	completes := func(t *taskv1.Task, _ string) { t.State = succeeded }
	another := func(t *taskv1.Task, _ string) { cancelledFor(t, "SECRET reason of another") }
	nothing := func(*taskv1.Task, string) {}
	for name, test := range map[string]struct {
		arrives    func(*taskv1.Task, string)
		loses      bool
		unreadable int
		confirmed  bool
		reply      string
		observed   string
	}{
		"success":                       {nil, false, 0, true, replied("cancelled", byUs), observedAs("cancelled", byUs)},
		"completion won":                {completes, false, 0, false, replied("succeeded", ""), observedAs("succeeded", "")},
		"another cancelled first":       {another, false, 0, false, replied("cancelled", notShown), observedAs("cancelled", notShown)},
		"a lost reply":                  {nil, true, 0, true, lostReply, observedAs("cancelled", byUs)},
		"a lost reply, still running":   {nothing, true, 0, false, lostReply, observedAs("running", "")},
		"a lost reply, after the end":   {completes, true, 0, false, lostReply, observedAs("succeeded", "")},
		"a lost reply, and no reading":  {nil, true, 2, false, lostReply, observedAs("unknown", "")},
		"a reply, but no later reading": {nil, false, 2, true, replied("cancelled", byUs), observedAs("unknown", "")},
	} {
		server, out := having(t, in("ask-1", runs)), &appended{lines: 9}
		server.arrives, server.loses, server.unreadable = test.arrives, test.loses, test.unreadable
		err := cancelWatched(t, server, out, "ask-1", "running", "wrong-scope")
		if (err == nil) != test.confirmed {
			t.Errorf("%s: error %v", name, err)
		}
		if want := intended + "\n" + test.reply + "\n" + test.observed + "\n"; out.written(t) != want {
			t.Errorf("%s wrote:\n%s\nwant:\n%s", name, out.written(t), want)
		}
		if len(server.asked) != 1 || server.asked[0].Id != "ask-1" || strings.Contains(server.asked[0].Reason, "SECRET") {
			t.Errorf("%s asked %v, want the root once", name, server.asked)
		}
	}
}

func TestAResultThatCannotBeWrittenIsNotAskedForAgain(t *testing.T) {
	t.Parallel()
	server := having(t, in("ask-1", runs))
	out := &appended{lines: 1}
	if err := cancelWatched(t, server, out, "ask-1", "running", "wrong-scope"); err == nil || len(server.asked) != 1 {
		t.Errorf("error %v after asking %v", err, server.asked)
	}
	said(t, out.written(t), intended)
}

func TestCancellingOneOfTwoRootsLeavesTheOther(t *testing.T) {
	t.Parallel()
	server := having(t, in("ask-1", runs), in("ask-2", runs), in("ask-3", runs))
	out := &appended{lines: 9}
	var both sync.WaitGroup
	for _, root := range []string{"ask-1", "ask-2"} {
		both.Go(func() {
			if err := cancelWatched(t, server, out, root, "running", "repeated-failure"); err != nil {
				t.Error(err)
			}
		})
	}
	both.Wait()
	got := out.written(t)
	if len(server.asked) != 2 || server.tasks["ask-3"].State != runs || strings.Count(got, `"root":"ask-1"`) != 3 ||
		strings.Count(got, `"root":"ask-2"`) != 3 || strings.Count(got, byUs) != 4 {
		t.Errorf("asked %v and wrote:\n%s", server.asked, got)
	}
}
