package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestTheProjectsLineSaysThatItMayBeIncomplete(t *testing.T) {
	t.Parallel()
	// As many ended requests as are read, none of which ended over a minute ago.
	var tasks []*taskv1.Task
	for i := range 9 {
		tasks = append(tasks, done(fmt.Sprint("job-", i), time.Second))
	}
	tasks = append(tasks, &taskv1.Task{Id: "job-9", State: taskv1.State_STATE_CANCELLED})
	world := &clocked{}
	world.set(noon, tasks...)
	answer, _ := open(recorded{clocked: world}, "/world")
	const said = `<p class="project-line"><span class="stale">Old facts: </span>Incomplete: `
	if !strings.Contains(answer.Body.String(), said) {
		t.Errorf("the project's line does not say that it may be incomplete:\n%s", answer.Body)
	}
}
