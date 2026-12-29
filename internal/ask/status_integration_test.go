//go:build integration

package ask_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/work"
)

func TestStatusWaitsForTheListAndTakesNoArguments(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.tasks.unlisted.Store(true)
	o.hub.Comment(7, "/denden status")
	o.start()
	o.logged("no list")
	if said := o.hub.Said(); len(said) != 0 {
		t.Fatalf("answered without the list: %q", said)
	}
	o.tasks.unlisted.Store(false)
	expect(t, o.said(1), "<!-- denden outcome 1 -->", "Unfinished tasks: 0\nRead at ")
	for i, asked := range []string{"/denden status extra", "/denden status\nextra"} {
		o.hub.Comment(7, asked)
		expect(t, o.said(i+2), "<!-- denden outcome ", "starts with one of these lines", "/denden status")
	}
}

// Run only the planner. Its write has no worker and the three later steps wait.
func TestStatusCountsChildrenAndOmitsFinishedWork(t *testing.T) {
	t.Parallel()
	o := open(t)
	o.start()
	worker := work.NewWorker("planner", o.real.Tasks, o.logs.Logger(), develop.Implementations()...)
	worker.Poll = 5 * time.Millisecond
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(ctx) }()
	defer func() { stop(); <-done }()
	o.hub.Comment(7, "/denden change -cap 5\nPrivate wish.")
	expect(t, o.said(1), "started ask-1")
	eventually.Within(t, 30*time.Second, "the planner to hand off", func() error {
		res, err := o.real.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: "ask-1"}))
		if err != nil {
			return err
		}
		if res.Msg.Task.State != taskv1.State_STATE_HANDED_OFF {
			return errors.New("not handed off")
		}
		return nil
	})
	o.hub.Comment(7, "/denden status")
	got := o.said(2)
	expect(t, got, "Unfinished tasks: 5\n", "blocked: 3\nhanded off: 1\nready: 1")
	if strings.Contains(got, "Private wish") || strings.Contains(got, "ask-1") {
		t.Errorf("private details in %q", got)
	}
	if _, err := o.real.Tasks.Cancel(ctx, connect.NewRequest(&taskv1.CancelRequest{Id: "ask-1", Reason: "done"})); err != nil {
		t.Fatal(err)
	}
	o.said(3) // The change's outcome.
	o.hub.Comment(7, "/denden status")
	expect(t, o.said(4), "Unfinished tasks: 0\n")
}
