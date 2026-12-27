package scheduler_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// unreachable returns a scheduler whose database cannot be reached, for tests
// of what happens without one.
func unreachable(t *testing.T) server {
	t.Helper()
	pool, err := postgres.Open(t.Context(), "postgres://127.0.0.1:1/denden")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return serve(t, pool, lease)
}

// calls makes every request about the task with an ID.
func calls(s server, id string) map[string]func() error {
	held := &taskv1.Lease{Task: id, Attempt: 1}
	return map[string]func() error{
		"submit": func() error {
			_, err := s.trySubmit(tt.Look("rail").Request("child", held))
			return err
		},
		"get": func() error {
			_, err := s.Get(s.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
			return err
		},
		"list": func() error {
			_, err := s.List(s.t.Context(), connect.NewRequest(&taskv1.ListRequest{Root: id}))
			return err
		},
		"history": func() error {
			_, err := s.History(s.t.Context(), connect.NewRequest(&taskv1.HistoryRequest{Root: id}))
			return err
		},
		"cancel": func() error { return s.tryCancel(id) },
		"answer": func() error {
			_, err := s.tryAnswer(id, tt.Yes)
			return err
		},
		"renew": func() error {
			_, err := s.tryRenew(held)
			return err
		},
		"finish": func() error {
			_, err := s.tryFinish(held, note("text"))
			return err
		},
		"report usage": func() error { return s.tryReportUsage(held, 1) },
	}
}

func TestAnIDCannotContainAZeroByte(t *testing.T) {
	t.Parallel()
	for name, call := range calls(unreachable(t), "a\x00") {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expectError(t, call(), connect.CodeInvalidArgument, "the task ID contains a zero byte")
		})
	}
}

func TestAClaimCannotContainAZeroByte(t *testing.T) {
	t.Parallel()
	s := unreachable(t)
	for name, change := range map[string]func(*taskv1.ClaimRequest){
		"worker":                 func(r *taskv1.ClaimRequest) { r.Worker = "a\x00" },
		"contract":               func(r *taskv1.ClaimRequest) { r.Offers[1].Contract = "a\x00" },
		"implementation":         func(r *taskv1.ClaimRequest) { r.Offers[1].Implementation = "a\x00" },
		"implementation version": func(r *taskv1.ClaimRequest) { r.Offers[1].ImplementationVersion = "a\x00" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			request := &taskv1.ClaimRequest{Worker: "ann", Offers: []*taskv1.Offer{offer(look), offer(draft)}}
			change(request)
			_, err := s.Claim(t.Context(), connect.NewRequest(request))
			expectError(t, err, connect.CodeInvalidArgument, "the offer contains a zero byte")
		})
	}
}

func TestStorageFailuresHideTheirCause(t *testing.T) {
	t.Parallel()
	s := unreachable(t)
	requests := calls(s, "job")
	requests["look for work"] = func() error {
		_, err := s.tryClaim("ann", offer(look))
		return err
	}
	for action, call := range requests {
		t.Run(action, func(t *testing.T) {
			s.in(t).expectHiddenFailure(action, call(), "failed to connect")
		})
	}
}

func TestWatchGoesOnWhenItFails(t *testing.T) {
	t.Parallel()
	s := unreachable(t)
	ctx, stop := context.WithCancel(t.Context())
	stopped := background(t, func() error { s.Watch(ctx, time.Millisecond); return nil })

	eventually.Within(t, limit, "a second failure", func() error {
		if failures := s.logs.Find("expiring leases failed", nil); len(failures) < 2 {
			return context.DeadlineExceeded
		}
		return nil
	})
	stop()
	_ = stopped()
}

func TestStoppingAWatchIsNotAFailure(t *testing.T) {
	t.Parallel()
	s := unreachable(t)
	ctx, stop := context.WithCancel(t.Context())
	stop()

	s.Watch(ctx, time.Hour)

	if got := s.logs.String(); got != "" {
		t.Errorf("logged %s, want nothing", got)
	}
}
