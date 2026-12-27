//go:build integration

package scheduler_test

import (
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestAFailureAtAnyStepSavesNothing(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Study("rail"))
	job := left.claim("job", offer(study))
	left.submitChild(job, "facts", tt.Look("rail"))
	left.submitChild(job, "draft", tt.Draft("plain").Fill("sources", "facts"))
	facts := left.claim("job/facts", offer(look))
	// This one command does everything a command can: it saves tasks,
	// transitions, and a view, and looks for a view to reuse.
	finish := func(s server) error { _, err := s.tryFinish(facts, note("fact")); return err }
	before := contents(t, left.pool)

	for _, step := range []struct{ statement, logged string }{
		{"begin", "canceled"},
		{"INSERT INTO trees", "create tree"},
		{"FOR UPDATE", "lock tree"},
		{"SELECT clock_timestamp()", "read the clock"},
		{"SELECT record FROM tasks", "load tasks"},
		{"FROM views", "find view"},
		{"INSERT INTO tasks", "save task job/draft"},
		{"INSERT INTO transitions", "save transition"},
		{"INSERT INTO views", "save view of job/facts"},
		{"commit", "canceled"},
	} {
		t.Run(step.statement, func(t *testing.T) {
			broken := serve(t, dbtest.Breaking(t, left.pool, step.statement), lease)
			broken.expectHiddenFailure("finish", finish(broken), step.logged, "canceled")
			left.in(t).expectContents(before)
		})
	}

	if err := finish(left); err != nil {
		t.Fatalf("finishing after the failures: %v", err)
	}
	left.expectState("job/draft", tt.Ready)
	left.expectViews(look, "fact")
}

func TestAFailedSubmitCanBeRepeated(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	broken := serve(t, dbtest.Breaking(t, left.pool, "INSERT INTO transitions"), lease)
	before := contents(t, left.pool)

	_, err := broken.trySubmit(tt.Look("rail").Request("job", nil))

	broken.expectHiddenFailure("submit", err, "save transition")
	left.expectContents(before)
	left.submit("job", tt.Look("rail"))
	left.expectHistory("job", "job blocked", "job ready")
}

func TestAFailedClaimLeavesItsTask(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("rail"))
	broken := serve(t, dbtest.Breaking(t, left.pool, "FOR UPDATE"), lease)

	_, err := broken.tryClaim("ann", offer(look))

	broken.expectHiddenFailure("claim", err, "lock tree")
	left.claim("job", offer(look))
}

// Requests cannot carry such text, because decoding them rejects it.
func TestTextThatCannotBeEncodedIsNeverStored(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("rail"))
	before := contents(t, left.pool)

	func() {
		defer func() {
			if recover() == nil {
				t.Error("text that is not UTF-8 was accepted")
			}
		}()
		_, _ = left.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: "job", Reason: "\xff"}))
	}()

	left.expectContents(before)
	left.claim("job", offer(look))
}

func TestOneUnreadableTreeDoesNotStopClaims(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	for _, key := range []string{"a", "b", "c"} {
		left.submit(key, tt.Look(key))
	}
	for _, key := range []string{"a", "c"} {
		if _, err := left.pool.Exec(t.Context(), `UPDATE tasks SET record = '\xff' WHERE id = $1`, key); err != nil {
			t.Fatal(err)
		}
	}

	left.claim("b", offer(look))

	_, err := left.tryClaim("ann", offer(look))
	left.expectHiddenFailure("claim", err, "load tasks")
	for _, key := range []string{"a", "c"} {
		left.logs.Wait(t, "storage failed", servertest.Fields{"action": "claim", "task": key})
	}
}

// A machine can freeze, or its network can fail, while it holds a lock.
func TestAFrozenServerDoesNotHoldUpTheOthers(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("rail"))
	pool, pause := dbtest.Pausing(t, left.pool, "FOR UPDATE")
	frozen := serve(t, pool, lease)
	late := background(t, func() error { return frozen.tryCancel("job") })
	pause.Wait()

	left.claim("job", offer(look))

	pause.End()
	frozen.expectHiddenFailure("cancel", late(), "idle-in-transaction timeout")
	left.expectState("job", tt.Running)
}

// The work is done, so it is worth finding a server that can check the result.
func TestAResultThatOneServerCannotCheckIsAcceptedByAnother(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	job := left.claim("job", offer(look))
	rewrite(t, left.pool, "job", otherVersion)

	_, err := left.tryFinish(job, note("seen"))
	expectError(t, err, connect.CodeAborted, "needs version 7 of "+look)

	rewrite(t, left.pool, "job", func(stored *taskv1.Task) { stored.ContractVersion = 1 })
	right.finish(job, note("seen"))
	left.expectNote("job", "seen")
}
