//go:build integration

package trouble_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/trouble"
)

func TestAHeldRequestsWorkIsNotStuck(t *testing.T) {
	ready := func(id, contract string) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: contract, State: taskv1.State_STATE_READY}
	}
	tasks := &lister{tasks: []*taskv1.Task{
		ready("job", "denden.Write"), ready("job/child", "denden.Read"), ready("other", "denden.Land"),
	}}
	s := without(trouble.New(dbtest.New(t), tasks, running, slog.New(slog.DiscardHandler)))
	s.Held = func(_ context.Context, root string) (bool, error) { return root == "job", nil }

	// Long enough for work to count as not moving.
	for ago := 12 * time.Minute; ago >= 0; ago -= 2 * time.Minute {
		tasks.at = time.Now().Add(-ago)
		if err := s.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	var about []string
	for _, c := range report(t, s).Cases {
		about = append(about, c.Task)
	}
	if !slices.Equal(about, []string{"other"}) {
		t.Errorf("cases about %q, want only the other request", about)
	}

	s.Held = func(context.Context, string) (bool, error) { return false, errors.New("broken") }
	if err := s.Look(t.Context()); err == nil {
		t.Error("looked without knowing what is held")
	}
}
