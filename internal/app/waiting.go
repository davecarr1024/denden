package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/ask"
	"github.com/davecarr1024/denden/internal/work"
)

// waiting logs once that something failed, and once that it works again, however
// often it is tried in between.
type waiting struct {
	log *slog.Logger
	// began and ended are the messages of the two lines.
	began, ended string

	mu sync.Mutex
	on bool
	// failed says whether the current round of a loop has failed, and away whether
	// something that it needs was away in it.
	failed, away bool
	// gap is how long lies between two rounds while something is away.
	gap time.Duration
}

// fail notes a failure. The arguments must hold no text of an error.
func (w *waiting) fail(ctx context.Context, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.failed, w.away = true, true
	if !w.on {
		w.on = true
		w.log.WarnContext(ctx, w.began, args...)
	}
}

func (w *waiting) ok(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.on {
		w.on = false
		w.log.InfoContext(ctx, w.ended)
	}
}

// note takes the outcome of reading a plan's usage.
func (w *waiting) note(ctx context.Context, err error) {
	if err != nil {
		w.fail(ctx, "waiting_for", "Codex to say how full its plan is")
		return
	}
	w.ok(ctx)
}

// spoil notes a failure that is nothing to wait for, so that the round does not
// count as one that went well.
func (w *waiting) spoil() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.failed = true
}

// round is called as a loop starts a round, every so often. The one before it
// went well if nothing failed in it. While something is away, round also holds
// the loop back, so that the time between two rounds doubles up to longestGap.
// The end of ctx ends that wait.
func (w *waiting) round(ctx context.Context, every time.Duration) {
	w.mu.Lock()
	failed := w.failed
	var more time.Duration
	if w.away {
		w.gap = min(max(2*w.gap, every), longestGap)
		more = w.gap - every // The loop itself waits for every.
	} else {
		w.gap = 0
	}
	w.failed, w.away = false, false
	w.mu.Unlock()
	if !failed {
		w.ok(ctx)
	}
	select {
	case <-ctx.Done():
	case <-time.After(more):
	}
}

// longestGap is the most that lies between two rounds of a loop.
const longestGap = 5 * time.Minute

// awayOnce stands before the log of a loop that says at every round that it
// failed. It hands such lines to wait, without the error in them.
type awayOnce struct {
	slog.Handler
	wait *waiting
	// otherwise is what is waited for if the line has no error that says who is
	// away. Without it, such a line is logged as it is.
	otherwise string
}

// Handle implements slog.Handler.
func (h awayOnce) Handle(ctx context.Context, record slog.Record) error {
	var who string
	if record.Message == h.wait.began {
		who = h.otherwise
		record.Attrs(func(a slog.Attr) bool {
			if err, ok := a.Value.Any().(error); ok && work.Away(err) != "" {
				who = work.Away(err) + " to answer"
			}
			return true
		})
		if who == "" {
			h.wait.spoil()
		}
	}
	if who == "" {
		return h.Handler.Handle(ctx, record)
	}
	h.wait.fail(ctx, "waiting_for", who)
	return nil
}

// watchedDesk returns the desk so that an outage is logged once. Every look at
// GitHub begins by asking who the desk is.
func watchedDesk(desk ask.Desk) ask.Desk {
	wait := &waiting{log: desk.Log, began: "could not serve every request on GitHub, and will try again", ended: "serves requests on GitHub again"}
	login := desk.Login
	desk.Login = func(ctx context.Context) (string, error) {
		wait.round(ctx, desk.Every)
		return login(ctx)
	}
	desk.Log = slog.New(awayOnce{Handler: desk.Log.Handler(), wait: wait})
	return desk
}

// lessonRounds notes each round of the watch for lessons, which begins by
// listing the roots.
type lessonRounds struct {
	taskv1connect.TaskServiceClient
	wait  *waiting
	every time.Duration
}

// List implements taskv1connect.TaskServiceClient.
func (l lessonRounds) List(ctx context.Context, request *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if request.Msg.Roots {
		l.wait.round(ctx, l.every)
	}
	return l.TaskServiceClient.List(ctx, request)
}

// watchedLessons returns what the watch for lessons is given, so that a failure
// that lasts is logged once.
func watchedLessons(tasks taskv1connect.TaskServiceClient, log *slog.Logger, every time.Duration) (taskv1connect.TaskServiceClient, *slog.Logger) {
	wait := &waiting{log: log, began: "could not ask for lessons", ended: "asks for lessons again"}
	return lessonRounds{tasks, wait, every}, slog.New(awayOnce{Handler: log.Handler(), wait: wait, otherwise: "tasks to be listed and submitted"})
}
