package trouble_test

import (
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/trouble"
)

// Only such a case is repaired without a press.
func TestOnlyACauseThatIsStillOnCanBeNewWithARelease(t *testing.T) {
	tasks := []*taskv1.Task{broken("ask-1", "new", "no file", time.Hour), broken("ask-2", "new", "no file", time.Minute)}
	release := trouble.Release{Commit: "new", Since: now.Add(-2 * time.Hour)}
	for key, want := range map[string]bool{
		"cause|ask-2|no file":      true,
		"over|cause|ask-2|no file": false,
		"ended|wish-x":             false,
		"stuck|untaken|no file":    false,
		"copy|no file":             false,
	} {
		got := release.Released([]trouble.Case{{Key: key}}, tasks, now)
		if len(got) != 1 || got[0].New != want {
			t.Errorf("%s: %+v", key, got)
		}
	}
}
