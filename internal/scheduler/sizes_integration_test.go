//go:build integration

package scheduler_test

import (
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/scheduler"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestTaskSizesSayWhatRecordsAndPiecesHold(t *testing.T) {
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
	if got, want := said(), "tasks 0MB, 0MB of it in a day, pieces 0MB; most: "; got != want {
		t.Errorf("with no tasks, %q, want %q", got, want)
	}
	left.submit("long", tt.Look(words(900_000)))
	left.submit("short", tt.Study("sea"))
	name := func(contract string) string { return contract[strings.LastIndexByte(contract, '.')+1:] }
	want := "tasks 0MB, 0MB of it in a day, pieces 1MB; most: " + name(look) + " 0MB, " + name(study) + " 0MB"
	if got := said(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	left.pool.Close()
	if line, err := scheduler.TaskSizes(t.Context(), left.pool); err == nil || !strings.HasPrefix(err.Error(), "read tasks: ") {
		t.Errorf("with the database unreadable: %q, %v", line, err)
	}
}
