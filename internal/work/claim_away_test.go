package work_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/worktest"
)

// The server is away from the start, for longer than the waits take to grow.
func TestAWorkerSaysOnceThatItWaitsAndThenDoesItsWork(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		o.Tasks.Next("Claim", worktest.Times(1000, worktest.Unavailable)...)
		o.Worker("w", echo()).Start()

		<-time.After(time.Hour)
		synctest.Wait()
		// The wait doubles from 20ms to 5 minutes, and stays there.
		if calls := o.Tasks.Calls("Claim"); calls < 20 || calls > 30 {
			t.Errorf("claimed %d times in an hour", calls)
		}
		o.Tasks.Repair("Claim")

		// No wait is longer than this, so the work is done by then.
		<-time.After(5*time.Minute + time.Second)
		synctest.Wait()
		o.ExpectAttempts(asked.ID, succeeded)

		o.ExpectNote(asked, "asked")
		for _, message := range []string{"claim failed", "claims work again"} {
			if found := o.Logs.Find(message, nil); len(found) != 1 {
				t.Errorf("%q: %v, want once", message, found)
			}
		}
		if strings.Contains(o.Logs.String(), "no server") {
			t.Errorf("logged the text of an error: %s", o.Logs)
		}
	})
}

func TestAStopEndsTheWaitForTheServer(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		o.Tasks.Next("Claim", worktest.Times(1000, worktest.Unavailable)...)
		w := o.Worker("w", echo()).Start()
		<-time.After(time.Hour)
		synctest.Wait()
		stopped := time.Now()

		w.Stop()
		w.Wait()

		if took := time.Since(stopped); took != 0 {
			t.Errorf("stopping took %s", took)
		}
	})
}
