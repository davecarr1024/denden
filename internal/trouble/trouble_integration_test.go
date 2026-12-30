//go:build integration

package trouble_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
	tasks []*taskv1.Task
	at    time.Time
	err   error
}

func (l *lister) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{Tasks: l.tasks, ReadAt: timestamppb.New(l.at)}), l.err
}

func running(context.Context) (bool, error) { return false, nil }

func page(t *testing.T, s *trouble.Service) (int, string) {
	t.Helper()
	got := httptest.NewRecorder()
	s.ServeHTTP(got, httptest.NewRequest(http.MethodGet, trouble.Path, nil))
	return got.Code, got.Body.String()
}

func TestACaseIsShownAndNamedOnceWhileItLasts(t *testing.T) {
	pool := dbtest.New(t)
	tasks := &lister{}
	s := trouble.New(pool, tasks, running, slog.New(slog.DiscardHandler))
	look := func(ago time.Duration, ready ...string) []string {
		t.Helper()
		tasks.at, tasks.tasks = time.Now().Add(-ago), nil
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
	// Waiting becomes a case only after ten minutes.
	if names := look(12*time.Minute, "ask-1"); len(names) != 0 {
		t.Fatal(names)
	}
	for ago := 10 * time.Minute; ago > 0; ago -= 2 * time.Minute {
		look(ago, "ask-1")
	}
	first := look(0, "ask-1")
	if len(first) != 1 || !strings.HasPrefix(first[0], "trouble:stuck|untaken|denden.Write@") {
		t.Fatal(first)
	}
	if code, body := page(t, s); code != http.StatusOK || !strings.Contains(body, "No worker takes denden.Write") {
		t.Fatal(code, body)
	}
	// It keeps its name, whichever task waits now.
	if names := look(0, "ask-2"); len(names) != 1 || names[0] != first[0] {
		t.Fatal(names, first)
	}
	// Once it has been gone for long, it is forgotten, and can be told anew.
	look(-time.Hour)
	var kept int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM troubles").Scan(&kept); err != nil || kept != 0 {
		t.Fatal(kept, err)
	}
	if _, body := page(t, s); !strings.Contains(body, "Nothing that Denden notices") {
		t.Fatal(body)
	}
	// After a gap, it must last again.
	if names := look(15*time.Minute, "ask-1"); len(names) != 0 {
		t.Fatal(names)
	}
	if names := look(0, "ask-1"); len(names) != 0 {
		t.Fatal(names)
	}
}

func TestFailuresAreReported(t *testing.T) {
	pool := dbtest.New(t)
	log := slog.New(slog.DiscardHandler)
	broken := errors.New("broken")
	ready := &taskv1.Task{Id: "ask-1", State: taskv1.State_STATE_READY}
	for name, s := range map[string]*trouble.Service{
		"stop":   trouble.New(pool, &lister{}, func(context.Context) (bool, error) { return false, broken }, log),
		"list":   trouble.New(pool, &lister{err: broken}, running, log),
		"keep":   trouble.New(dbtest.Breaking(t, pool, "INSERT INTO troubles"), &lister{tasks: []*taskv1.Task{ready}, at: time.Now()}, running, log),
		"forget": trouble.New(dbtest.Breaking(t, pool, "DELETE FROM troubles"), &lister{at: time.Now()}, running, log),
	} {
		if err := s.Look(t.Context()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	unread := trouble.New(dbtest.Breaking(t, pool, "FROM troubles"), &lister{}, running, log)
	if _, err := unread.ToTell(t.Context()); err == nil {
		t.Error("no error")
	}
	if code, _ := page(t, unread); code != http.StatusServiceUnavailable {
		t.Error(code)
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
