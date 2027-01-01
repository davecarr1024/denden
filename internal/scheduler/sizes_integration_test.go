//go:build integration

package scheduler_test

import (
	"strings"
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/scheduler"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestTaskSizesSayHowMuchIsKeptTwice(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	said := func() string {
		t.Helper()
		line, err := scheduler.TaskSizes(t.Context(), left.pool)
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	if got, want := said(), "tasks 0MB, changed in a day 0MB, input twice 0MB; most: "; got != want {
		t.Errorf("with no tasks, %q, want %q", got, want)
	}
	left.submit("long", tt.Look(strings.Repeat("rail ", 160_000)))
	left.submit("short", tt.Study("sea"))
	// A record from before a filled-in input was left out holds the input twice.
	rewrite(t, left.pool, "long", func(stored *taskv1.Task) {
		stored.CompleteInput, stored.CompleteInputIsInput = stored.Input, false
	})
	name := func(contract string) string { return contract[strings.LastIndexByte(contract, '.')+1:] }
	want := "tasks 2MB, changed in a day 2MB, input twice 1MB; most: " + name(look) + " 2MB, " + name(study) + " 0MB"
	if got := said(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, err := left.pool.Exec(t.Context(), `UPDATE tasks SET record = '\x00' WHERE id = 'short'`); err != nil {
		t.Fatal(err)
	}
	for _, unreadable := range []string{"a record", "the database"} {
		if line, err := scheduler.TaskSizes(t.Context(), left.pool); err == nil || !strings.HasPrefix(err.Error(), "read tasks: ") {
			t.Errorf("with %s unreadable: %q, %v", unreadable, line, err)
		}
		left.pool.Close()
	}
}
