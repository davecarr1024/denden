//go:build integration

package trouble_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/trouble"
)

// lister stands in for the scheduler.
type lister struct {
	taskv1connect.TaskServiceClient
	tasks         []*taskv1.Task
	history       []*taskv1.Transition
	at            time.Time
	err, historys error
	asked         int
	only          string // If set, only this request's history fails.
}

func (l *lister) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{Tasks: l.tasks, ReadAt: timestamppb.New(l.at)}), l.err
}

func (l *lister) History(_ context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	l.asked++
	err := l.historys
	if l.only != "" && r.Msg.Root != l.only {
		err = nil
	}
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: l.history}), err
}

func running(context.Context) (bool, error) { return false, nil }

// noDisk is a path that does not exist, so that no size of a disk is read.
const noDisk = "/no/such/disk"

// without returns a service that the disk it runs on gives no case.
func without(s *trouble.Service) *trouble.Service {
	s.Root = noDisk
	return s
}

func report(t *testing.T, s *trouble.Service) trouble.Report {
	t.Helper()
	got, err := s.Report(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestACaseIsNamedOnceWhileItLasts(t *testing.T) {
	pool := dbtest.New(t)
	tasks := &lister{}
	s := without(trouble.New(pool, tasks, running, slog.New(slog.DiscardHandler)))
	if got := report(t, s); !got.Stale || !got.Looked.IsZero() || len(got.Cases) != 0 {
		t.Fatal(got)
	}
	look := func(ago time.Duration, ready ...string) []string {
		t.Helper()
		// Ahead of the clock, so that no look is stale.
		tasks.at, tasks.tasks = time.Now().Add(40*time.Minute-ago), nil
		for _, id := range ready {
			tasks.tasks = append(tasks.tasks, &taskv1.Task{Id: id, Contract: "denden.Write", State: taskv1.State_STATE_READY})
		}
		if err := s.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
		names, err := s.ToTell(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	// The ten minutes are of one task: others that come and go do not add up.
	for i := range 8 {
		if names := look(time.Duration(40-2*i)*time.Minute, fmt.Sprint("ask-", i)); len(names) != 0 {
			t.Fatal(names)
		}
	}
	for ago := 24 * time.Minute; ago > 14*time.Minute; ago -= 2 * time.Minute {
		look(ago, "ask-a")
	}
	first := look(14*time.Minute, "ask-a")
	if len(first) != 1 || !strings.HasPrefix(first[0], "trouble:stuck|untaken|denden.Write@") {
		t.Fatal(first)
	}
	// After a gap, a task must wait anew.
	if names := look(8*time.Minute, "ask-a"); len(names) != 0 {
		t.Fatal(names)
	}
	// The case keeps its name when it is found again soon.
	for ago := 6 * time.Minute; ago >= 0; ago -= 2 * time.Minute {
		look(ago, "ask-a")
	}
	look(-2*time.Minute, "ask-a")
	again := look(-4*time.Minute, "ask-a")
	if len(again) != 1 || again[0] != first[0] {
		t.Fatal(again, first)
	}
	// A look that ran earlier and ends later moves nothing back.
	if names := look(0, "ask-a"); len(names) != 1 {
		t.Fatal(names)
	}
	// Once it has been gone for long, it is forgotten, by the look after the one
	// that missed it.
	look(-time.Hour)
	look(-time.Hour - time.Minute)
	var kept int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM troubles").Scan(&kept); err != nil || kept != 0 {
		t.Fatal(kept, err)
	}
	if got := report(t, s); got.Stale || len(got.Cases) != 0 {
		t.Fatal(got)
	}
}

func TestWhatIsOldOrWasThereFromTheStartIsShownAndNotTold(t *testing.T) {
	pool := dbtest.New(t)
	now := time.Now()
	tasks := &lister{history: []*taskv1.Transition{{Task: "wish-1", At: timestamppb.New(now.Add(-2 * time.Hour))},
		{Task: "wish-2", At: timestamppb.New(now.Add(-time.Hour))}}}
	s := without(trouble.New(pool, tasks, running, slog.New(slog.DiscardHandler)))
	look := func(at time.Time, failed ...string) []string {
		t.Helper()
		tasks.at, tasks.tasks = at, nil
		for _, id := range failed {
			tasks.tasks = append(tasks.tasks, &taskv1.Task{Id: id, State: taskv1.State_STATE_FAILED})
		}
		if err := s.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
		names, err := s.ToTell(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	// The very first look tells nothing of what it finds. A failure without an
	// attempt is seen, and its history is read once.
	for range 2 {
		if names := look(now, "wish-1"); len(names) != 0 {
			t.Fatal(names)
		}
	}
	// Quiet is only about telling: the case needs the owner all the same.
	if got := report(t, s); len(got.Cases) != 1 || !got.Cases[0].Quiet || !got.Cases[0].NeedsOwner || got.Cases[0].Do == "" {
		t.Fatal(got)
	}
	// The other request and the same trouble twice are news, and wish-1 stays quiet.
	if names := look(now, "wish-1", "wish-2"); len(names) != 1 || !strings.HasPrefix(names[0], "trouble:ended|wish-2@") {
		t.Fatal(names)
	}
	if got := report(t, s); len(got.Cases) != 2 || tasks.asked != 2 {
		t.Fatal(got, tasks.asked)
	}
	// What was seen too long ago is shown as old, and not told.
	if _, err := pool.Exec(t.Context(), "UPDATE trouble_looks SET at = at - interval '1 hour'"); err != nil {
		t.Fatal(err)
	}
	if names, err := s.ToTell(t.Context()); err != nil || len(names) != 0 || !report(t, s).Stale {
		t.Fatal(names, err)
	}
}

func TestFailuresAreReported(t *testing.T) {
	pool := dbtest.New(t)
	log := slog.New(slog.DiscardHandler)
	broken := errors.New("broken")
	ready := []*taskv1.Task{{Id: "wish-1", State: taskv1.State_STATE_READY}}
	breaking := func(text string, tasks *lister) *trouble.Service {
		tasks.at = time.Now()
		return without(trouble.New(dbtest.Breaking(t, pool, text), tasks, running, log))
	}
	for name, s := range map[string]*trouble.Service{
		"stop":  trouble.New(pool, &lister{}, func(context.Context) (bool, error) { return false, broken }, log),
		"list":  trouble.New(pool, &lister{err: broken}, running, log),
		"first": breaking("FROM trouble_looks", &lister{}),
		"wait":  breaking("INSERT INTO trouble_waits", &lister{tasks: ready}),
		"keep": breaking("INSERT INTO troubles", &lister{tasks: []*taskv1.Task{{Id: "wish-2", State: taskv1.State_STATE_FAILED}},
			history: []*taskv1.Transition{{Task: "wish-2", At: timestamppb.Now()}}}),
		"forget": breaking("DELETE FROM troubles", &lister{}),
		"waits":  breaking("DELETE FROM trouble_waits", &lister{}),
		"unread": breaking("UPDATE troubles", &lister{historys: broken,
			tasks: []*taskv1.Task{{Id: "wish-2", State: taskv1.State_STATE_FAILED}}}),
		"time": breaking("INSERT INTO trouble_looks", &lister{}),
	} {
		if err := s.Look(t.Context()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	for _, text := range []string{"FROM trouble_looks", "FROM troubles"} {
		if _, err := breaking(text, &lister{}).Report(t.Context()); err == nil {
			t.Errorf("%s: no error", text)
		}
	}
}

func TestAnUnreadableHistoryHidesNothing(t *testing.T) {
	pool := dbtest.New(t)
	now := time.Now()
	failed := &taskv1.Task{Id: "wish-1", State: taskv1.State_STATE_FAILED}
	other := &taskv1.Task{Id: "wish-2", State: taskv1.State_STATE_FAILED}
	ends := []*taskv1.Transition{{Task: "wish-1", At: timestamppb.New(now)}, {Task: "wish-2", At: timestamppb.New(now)}}
	tasks := &lister{at: now, historys: errors.New("broken"), history: ends, only: "wish-1",
		tasks: []*taskv1.Task{failed, other}}
	look := func(after time.Duration) []trouble.Open {
		t.Helper()
		tasks.at = now.Add(after)
		// A service that has just started remembers no history.
		s := without(trouble.New(pool, tasks, running, slog.New(slog.DiscardHandler)))
		if err := s.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
		return report(t, s).Cases
	}
	// The unreadable one is not known to be a case, and the other one is found.
	if got := look(0); len(got) != 1 || got[0].Task != "wish-2" {
		t.Fatal(got)
	}
	tasks.historys = nil
	if got := look(time.Minute); len(got) != 2 {
		t.Fatal(got)
	}
	tasks.historys = errors.New("broken")
	if got := look(2 * time.Minute); len(got) != 2 {
		t.Fatal(got)
	}
	// Not past the day after it was found.
	if got := look(25 * time.Hour); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestACaseThatWasGoneForLongIsNamedAnew(t *testing.T) {
	pool := dbtest.New(t)
	now := time.Now()
	failed := []*taskv1.Task{{Id: "wish-1", State: taskv1.State_STATE_FAILED}}
	tasks := &lister{history: []*taskv1.Transition{{Task: "wish-1", At: timestamppb.New(now)}}}
	s := without(trouble.New(pool, tasks, running, slog.New(slog.DiscardHandler)))
	var names []string
	// Seen, then missed by a look, and found again after just over half an hour.
	for _, look := range []struct {
		after time.Duration
		found []*taskv1.Task
	}{{0, nil}, {time.Minute, failed}, {30 * time.Minute, nil}, {32 * time.Minute, failed}} {
		tasks.at, tasks.tasks = now.Add(look.after), look.found
		if err := s.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
		told, err := s.ToTell(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, told...)
	}
	if len(names) != 2 || names[0] == names[1] {
		t.Fatal(names)
	}
}

func TestADiskWhoseSizeCannotBeReadHidesNothing(t *testing.T) {
	pool := dbtest.New(t)
	now := time.Now()
	tasks := &lister{at: now, history: []*taskv1.Transition{{Task: "wish-1", At: timestamppb.New(now)}}}
	var logged strings.Builder
	s := without(trouble.New(pool, tasks, running, slog.New(slog.NewTextHandler(&logged, nil))))
	if err := s.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	// It makes no case of its own, and one that the last look saw stays.
	if got := report(t, s).Cases; len(got) != 0 {
		t.Fatal(got)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO troubles (key, title, task, found_at, seen_at, quiet)
		SELECT 'disk|low', 'Title', '', now(), at, false FROM trouble_looks`); err != nil {
		t.Fatal(err)
	}
	tasks.at, tasks.tasks = now.Add(time.Minute), []*taskv1.Task{{Id: "wish-1", State: taskv1.State_STATE_FAILED}}
	if err := s.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, c := range report(t, s).Cases {
		found = append(found, c.Key)
	}
	slices.Sort(found)
	if want := []string{"disk|low", "ended|wish-1"}; !slices.Equal(found, want) {
		t.Errorf("cases %q, want %q", found, want)
	}
	if said := logged.String(); !strings.Contains(said, "level=WARN") || !strings.Contains(said, "size of the disk") ||
		strings.Contains(said, noDisk) {
		t.Error(said)
	}
}

func TestItLooksUntilItStops(t *testing.T) {
	looks := make(chan struct{}, 100)
	s := trouble.New(dbtest.New(t), &lister{}, func(context.Context) (bool, error) {
		select {
		case looks <- struct{}{}:
		default:
		}
		return false, errors.New("broken")
	}, slog.New(slog.DiscardHandler))
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.Watch(ctx, time.Millisecond) }()
	for range 2 {
		eventually.Receive(t, 30*time.Second, "a look", looks)
	}
	stop()
	<-done
}
