package app_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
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

// nobody is a server that has none of what it is asked for.
func nobody(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	return server.URL
}

func TestTheDeskSaysOnceThatGitHubIsAwayAndGoesOn(t *testing.T) {
	t.Parallel()
	logs, url := &servertest.Logs{}, nobody(t)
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
	tasks, log := app.WatchedLessons(&awayTasks{}, slog.New(slog.NewJSONHandler(logs, nil)))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan struct{})

	go func() { defer close(done); publish.WatchLessons(ctx, tasks, log, time.Millisecond) }()

	logs.Wait(t, "asks for lessons again", nil)
	stop()
	finish(t, done)
	expectOnce(t, logs, "could not ask for lessons", "asks for lessons again")
}

// awayPlans is a server that is away for the first readings.
type awayPlans struct {
	planv1connect.PlanServiceClient
	reports int
}

func (a *awayPlans) ReportReading(context.Context, *connect.Request[planv1.ReportReadingRequest]) (*connect.Response[planv1.ReportReadingResponse], error) {
	if a.reports++; a.reports <= 2 {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("private address"))
	}
	return connect.NewResponse(&planv1.ReportReadingResponse{}), nil
}

func TestReadingsAreSaidOnceToBeUnstoredAndStoredAgain(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	report, unstored := app.WatchedReadings(&awayPlans{}, slog.New(slog.NewJSONHandler(logs, nil)))

	for _, want := range []bool{true, true, false, false} {
		report(t.Context(), nil)
		if got := unstored(); got != want {
			t.Errorf("unstored = %t, want %t", got, want)
		}
	}

	expectOnce(t, logs, "a reading of a plan was not stored", "readings of a plan are stored again")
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
