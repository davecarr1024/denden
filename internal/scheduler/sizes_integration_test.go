//go:build integration

package scheduler_test

import (
	"strconv"
	"strings"
	"testing"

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
	if got, want := said(), "tasks 0MB, 0MB in a day; once: whole 0MB, cut 0MB; most: "; got != want {
		t.Errorf("with no tasks, %q, want %q", got, want)
	}
	left.submit("long", tt.Look(strings.Repeat("rail ", 160_000)))
	left.submit("short", tt.Study("sea"))
	name := func(contract string) string { return contract[strings.LastIndexByte(contract, '.')+1:] }
	// The input and the filled-in input of "long" are stored once, and its one
	// repeated word makes equal pieces.
	want := "tasks 2MB, 2MB in a day; once: whole 1MB, cut 0MB; most: " + name(look) + " 2MB, " + name(study) + " 0MB"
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

func TestTaskSizesSayWhatCuttingWouldShare(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	var text strings.Builder
	for i := 0; text.Len() < 900_000; i++ {
		text.WriteString(strconv.Itoa(i*i) + " ")
	}
	// The second holds the first, so only cutting stores their common part once.
	left.submit("one", tt.Look(text.String()))
	left.submit("two", tt.Look("before "+text.String()))
	line, err := scheduler.TaskSizes(t.Context(), left.pool)
	if want := "tasks 4MB, 4MB in a day; once: whole 2MB, cut 1MB; most: "; err != nil || !strings.HasPrefix(line, want) {
		t.Errorf("got %q, %v, want it to start with %q", line, err, want)
	}
}
