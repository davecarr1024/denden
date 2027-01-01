package trouble_test

import (
	"strings"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/trouble"
)

// Nobody asked for what Denden started by itself, so its failure is not the
// owner's lost request. Its steps were approved by a person, and are.
func TestTheFailureOfDendensOwnRepairIsNotTheOwnersRequest(t *testing.T) {
	for id, owners := range map[string]bool{"fix-release-abc": false, "fix-release-abc-step-1": true, "fix-abc": true} {
		failed := &taskv1.Task{Id: id, State: taskv1.State_STATE_FAILED}
		got := trouble.Find([]*taskv1.Task{failed}, map[string]time.Time{id: now}, now, false)
		if len(got) != 1 || strings.HasPrefix(got[0].Key, "ended|") != owners || got[0].Phone != owners {
			t.Errorf("%s: %+v", id, got)
		}
	}
}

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
