package app_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/ask"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

// expectOnce checks that each line was logged once, and no text of an error.
func expectOnce(t *testing.T, logs *servertest.Logs, messages ...string) {
	t.Helper()
	for _, message := range messages {
		if found := logs.Find(message, nil); len(found) != 1 {
			t.Errorf("%q: %v, want once", message, found)
		}
	}
	if strings.Contains(logs.String(), "private") {
		t.Errorf("logged the text of an error: %s", logs)
	}
}

// finish waits for a loop that was told to stop.
func finish(t *testing.T, done <-chan struct{}) {
	t.Helper()
	eventually.Receive(t, 30*time.Second, "the loop to stop", done)
}

func TestTheDeskSaysOnceThatGitHubIsAwayAndGoesOn(t *testing.T) {
	t.Parallel()
	// Once GitHub answers, a look has to succeed, so the server lists no tasks.
	logs, url := &servertest.Logs{}, scheduler{}.start(t)
	var looks atomic.Int32
	desk := app.WatchedDesk(ask.Desk{
		Hub: githubtest.New(t, nil).Client(),
		Login: func(context.Context) (string, error) {
			if looks.Add(1) <= 3 {
				return "", &work.Outage{Of: "GitHub", Err: errors.New("private address")}
			}
			return githubtest.Bot, nil
		},
		Tasks: taskv1connect.NewTaskServiceClient(http.DefaultClient, url),
		Plans: planv1connect.NewPlanServiceClient(http.DefaultClient, url),
		Log:   slog.New(slog.NewJSONHandler(logs, nil)), Every: time.Millisecond, Now: time.Now,
	})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan struct{})

	go func() { defer close(done); desk.Run(ctx) }()

	logs.Wait(t, "serves requests on GitHub again", nil)
	stop()
	finish(t, done)
	expectOnce(t, logs, "could not serve every request on GitHub, and will try again", "serves requests on GitHub again")
}

// What is no outage is logged as the desk says it.
func TestAnotherFailureOfTheDeskKeepsItsLine(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	desk := app.WatchedDesk(ask.Desk{Log: slog.New(slog.NewJSONHandler(logs, nil))})

	desk.Log.WarnContext(t.Context(), "could not serve every request on GitHub, and will try again", "error", errors.New("no such thing"))

	if found := logs.Find("could not serve every request on GitHub, and will try again", servertest.Fields{"error": "no such thing"}); len(found) != 1 {
		t.Errorf("logged %s", logs)
	}
}

// awayTasks is a server that is away for the first lists.
type awayTasks struct {
	taskv1connect.TaskServiceClient
	lists atomic.Int32
}

func (a *awayTasks) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if a.lists.Add(1) <= 3 {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("private address"))
	}
	return connect.NewResponse(&taskv1.ListResponse{}), nil
}

func TestTheWatchForLessonsSaysOnceThatItFailsAndGoesOn(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	tasks, log := app.WatchedLessons(&awayTasks{}, slog.New(slog.NewJSONHandler(logs, nil)), time.Millisecond)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan struct{})

	go func() { defer close(done); publish.WatchLessons(ctx, tasks, log, time.Millisecond) }()

	logs.Wait(t, "asks for lessons again", nil)
	stop()
	finish(t, done)
	expectOnce(t, logs, "could not ask for lessons", "asks for lessons again")
}

// listTimes is a server that notes when it is asked, and can be away.
type listTimes struct {
	taskv1connect.TaskServiceClient
	away atomic.Bool
	mu   sync.Mutex
	at   []time.Time
}

func (l *listTimes) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	l.mu.Lock()
	l.at = append(l.at, time.Now())
	l.mu.Unlock()
	if l.away.Load() {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("private address"))
	}
	return connect.NewResponse(&taskv1.ListResponse{}), nil
}

// gaps returns the times between the calls.
func (l *listTimes) gaps() (gaps []time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := 1; i < len(l.at); i++ {
		gaps = append(gaps, l.at[i].Sub(l.at[i-1]))
	}
	return gaps
}

func TestALoopWaitsLongerWhileItsServerIsAway(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		server := &listTimes{}
		server.away.Store(true)
		// The log has to take warnings, which is how the watch says that it failed.
		tasks, log := app.WatchedLessons(server, (&servertest.Logs{}).Logger(), 30*time.Second)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		done := make(chan struct{})
		go func() { defer close(done); publish.WatchLessons(ctx, tasks, log, 30*time.Second) }()

		<-time.After(20 * time.Minute)
		synctest.Wait()
		s := time.Second
		want := []time.Duration{30 * s, 60 * s, 120 * s, 240 * s, 300 * s, 300 * s}
		if got := server.gaps(); len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
			t.Errorf("waited %v, want first %v", got, want)
		}
		server.away.Store(false)
		<-time.After(10 * time.Minute)
		synctest.Wait()
		if got := server.gaps(); got[len(got)-1] != 30*s {
			t.Errorf("waited %v once the server was back", got)
		}
		server.away.Store(true)
		<-time.After(20 * time.Minute)
		synctest.Wait()
		stopped := time.Now()
		stop()
		<-done
		if took := time.Since(stopped); took != 0 {
			t.Errorf("stopping took %s", took)
		}
	})
}

// What is no outage leaves the round failed, so nothing is said to work again.
func TestTheDeskDoesNotSayThatItServesAfterARoundThatFailed(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	desk := app.WatchedDesk(ask.Desk{
		Login: func(context.Context) (string, error) { return "", nil },
		Log:   slog.New(slog.NewJSONHandler(logs, nil)),
	})
	fail := func(err error) {
		_, _ = desk.Login(t.Context())
		desk.Log.WarnContext(t.Context(), "could not serve every request on GitHub, and will try again", "error", err)
	}

	fail(&work.Outage{Of: "GitHub", Err: errors.New("no answer")})
	fail(errors.New("refused"))
	_, _ = desk.Login(t.Context())

	if found := logs.Find("serves requests on GitHub again", nil); len(found) != 0 {
		t.Errorf("logged %s", logs)
	}
	_, _ = desk.Login(t.Context())
	if found := logs.Find("serves requests on GitHub again", nil); len(found) != 1 {
		t.Errorf("logged %s, want a recovery after a round without a failure", logs)
	}
}

// awayPlans is a server that fails the first readings with a code.
type awayPlans struct {
	planv1connect.PlanServiceClient
	code    connect.Code
	reports int
}

func (a *awayPlans) ReportReading(context.Context, *connect.Request[planv1.ReportReadingRequest]) (*connect.Response[planv1.ReportReadingResponse], error) {
	if a.reports++; a.reports <= 2 {
		return nil, connect.NewError(a.code, errors.New("private address"))
	}
	return connect.NewResponse(&planv1.ReportReadingResponse{}), nil
}

func TestReadingsAreSaidOnceToBeUnstoredAndStoredAgain(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	report, unstored := app.WatchedReadings(&awayPlans{code: connect.CodeUnavailable}, slog.New(slog.NewJSONHandler(logs, nil)))

	for _, want := range []bool{true, true, false, false} {
		report(t.Context(), nil)
		if got := unstored(); got != want {
			t.Errorf("unstored = %t, want %t", got, want)
		}
	}

	expectOnce(t, logs, "a reading of a plan was not stored", "readings of a plan are stored again")
}

func TestARefusedReadingHurriesNothing(t *testing.T) {
	t.Parallel()
	report, unstored := app.WatchedReadings(&awayPlans{code: connect.CodePermissionDenied}, slog.New(slog.DiscardHandler))

	report(t.Context(), nil)

	if unstored() {
		t.Error("a refusal is taken for something that passes")
	}
}

func TestAPlanThatCannotBeReadIsSaidOnce(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	note := app.UnreadPlan(slog.New(slog.NewJSONHandler(logs, nil)))

	note(t.Context(), errors.New("private"))
	note(t.Context(), errors.New("private"))
	note(t.Context(), nil)

	expectOnce(t, logs, "not read", "read again")
}
