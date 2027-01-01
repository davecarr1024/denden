package work

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// This is how every worker recovers from an outage. The outages of Den and GitHub so far
// took from seconds to 19 minutes. An attempt that waits costs nothing.
const (
	// firstPause is the least that a task waits for who is away. It doubles from there.
	firstPause = 30 * time.Second
	// longestPause is the most, so that work goes on soon after a long outage.
	longestPause = 5 * time.Minute
	// longestOutage is how long a task waits before its errors count again. It outlasts a
	// bad day, and a fault that never passes still ends the work.
	longestOutage = 24 * time.Hour
)

// Outage is an error because somebody whom the work needs cannot answer now, so that the
// same attempt may succeed later. The task then waits, as long as the attempt cost nothing.
type Outage struct {
	// Of says who is away, such as "GitHub".
	Of  string
	Err error
}

func (o *Outage) Error() string { return o.Err.Error() }

func (o *Outage) Unwrap() error { return o.Err }

// Away says who is away.
func (o *Outage) Away() string { return o.Of }

// away returns who cannot answer now, if that is why an attempt failed. An error says so
// itself with a method Away, which returns nothing if it is another kind of failure. So this
// package need not know whom the work talks to.
func away(err error) string {
	var failure *Failure
	var postponement *Postponement
	if errors.As(err, &failure) || errors.As(err, &postponement) {
		return ""
	}
	var outage interface{ Away() string }
	if errors.As(err, &outage) {
		return outage.Away()
	}
	// Only an answer of a service has a code. That of any other error is unknown.
	switch connect.CodeOf(err) {
	case connect.CodeUnavailable, connect.CodeDeadlineExceeded:
		return "Denden's server"
	}
	return ""
}

// outlast returns a postponement in the place of an error that an outage explains, and any
// other error as it is. It decides only when to try again: the next attempt does everything
// from the start. So an attempt that cost something, or may have, is not repeated like this.
// It breaks, which bounds how often it is paid for, and its cost counts against the cap.
//
// How long the outage has lasted follows from the attempts of the task, whose times are all
// by the scheduler's clock. Any other end than an outage of the same starts that time again.
// Only a broken attempt does not: once the time is up, each further error breaks one, until
// the task ends.
func (w *Worker) outlast(err error, t *Task, attempts []*taskv1.Attempt) error {
	who := away(err)
	if who == "" {
		return err
	}
	waitingFor := who + " to answer"
	var now, since time.Time
	var reserved int64
	pause := w.Pause
back:
	for _, attempt := range slices.Backward(attempts) {
		switch {
		case attempt.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE: // This one.
			now, since, reserved = attempt.StartedAt.AsTime(), attempt.StartedAt.AsTime(), attempt.ReservedMicrodollars
		case attempt.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED:
		case attempt.State == taskv1.AttemptState_ATTEMPT_STATE_POSTPONED && attempt.Explanation == waitingFor:
			since, pause = attempt.EndedAt.AsTime(), min(2*pause, longestPause)
		default:
			break back
		}
	}
	if !t.free(reserved) {
		return err
	}
	// The text of an error can name an address, which can hold a password, and tasks are
	// shown in public. So only who is away is recorded, and the log has the rest.
	if lasted := now.Sub(since); lasted >= longestOutage {
		return fmt.Errorf("%s has not answered for %s", who, lasted.Round(time.Minute))
	}
	return &Postponement{Delay: pause, WaitingFor: waitingFor}
}

// free reports whether this attempt surely cost nothing. One that could have cost something
// and has not said what it did cost counts with all that was set aside for it.
func (t *Task) free(reserved int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.usage == nil {
		return reserved == 0
	}
	return cmp.Or(t.usage.Microdollars, t.usage.InputTokens, t.usage.OutputTokens) == 0
}
