//go:build integration

package trouble_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/trouble"
)

func TestTheTenMinutesCountAnewAfterGoOn(t *testing.T) {
	for name, c := range map[string]struct {
		wentOn time.Duration // How long ago the request went on.
		cases  int
	}{
		"lately":   {5 * time.Minute, 0},
		"long ago": {11 * time.Minute, 1},
	} {
		t.Run(name, func(t *testing.T) {
			tasks := &lister{tasks: []*taskv1.Task{{Id: "job", Contract: "denden.Write", State: taskv1.State_STATE_READY}}}
			s := without(trouble.New(dbtest.New(t), tasks, running, slog.New(slog.DiscardHandler)))
			s.Held = func(context.Context, string) (bool, error) { return false, nil }
			now := time.Now()
			s.LetGoOn = func(context.Context, string) (time.Time, error) { return now.Add(-c.wentOn), nil }

			// The task has been ready for more than ten minutes.
			for ago := 12 * time.Minute; ago >= 0; ago -= 2 * time.Minute {
				tasks.at = now.Add(-ago)
				if err := s.Look(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if got := report(t, s).Cases; len(got) != c.cases {
				t.Errorf("cases = %+v, want %d", got, c.cases)
			}

			s.LetGoOn = func(context.Context, string) (time.Time, error) { return time.Time{}, errors.New("broken") }
			if err := s.Look(t.Context()); err == nil {
				t.Error("looked without knowing when the request went on")
			}
		})
	}
}
