package work

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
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

// Away returns who cannot answer now, if that is why something failed, and otherwise nothing.
// An error says so itself with a method Away, which returns nothing if it is another kind of
// failure. So this package need not know whom the work talks to. Of errors that are joined,
// one is enough.
func Away(err error) string {
	switch err := err.(type) { //nolint:errorlint // It looks at each error of the tree itself.
	case interface{ Away() string }:
		if who := err.Away(); who != "" {
			return who
		}
	case *connect.Error:
		if err.Code() == connect.CodeUnavailable || err.Code() == connect.CodeDeadlineExceeded {
			return "Denden's server"
		}
	}
	switch err := err.(type) { //nolint:errorlint // As above.
	case interface{ Unwrap() error }:
		return Away(err.Unwrap())
	case interface{ Unwrap() []error }:
		for _, one := range err.Unwrap() {
			if who := Away(one); who != "" {
				return who
			}
		}
	}
	return ""
}

// toAnswer ends what a task waits for while somebody is away.
const toAnswer = " to answer"

// outlast returns a postponement in the place of an error that an outage explains, and any
// other error as it is. It decides only when to try again: the next attempt does everything
// from the start. So an attempt that cost something, or may have, is not repeated like this.
// It breaks, which bounds how often it is paid for, and its cost counts against the cap.
//
// How long the task has met nothing but outages follows from its attempts, whose times are
// all by the scheduler's clock. Whoever was away counts, or two that take turns would have it
// wait for ever. Any other end of an attempt starts that time again. Only a broken one does
// not: once the time is up, each further error breaks an attempt, until the task ends.
//
// The text of an error can name an address, which can hold a password, and tasks are shown in
// public. So what comes back says only who is away.
func (w *Worker) outlast(err error, t *Task, attempts []*taskv1.Attempt) error {
	var failure *Failure
	var postponement *Postponement
	if errors.As(err, &failure) || errors.As(err, &postponement) {
		return err
	}
	who := Away(err)
	if who == "" {
		return err
	}
	var now, since time.Time
	var reserved int64
	pause := w.Pause
back:
	for _, attempt := range slices.Backward(attempts) {
		switch {
		case attempt.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE: // This one.
			now, since, reserved = attempt.StartedAt.AsTime(), attempt.StartedAt.AsTime(), attempt.ReservedMicrodollars
		case attempt.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED:
		case attempt.State == taskv1.AttemptState_ATTEMPT_STATE_POSTPONED && strings.HasSuffix(attempt.Explanation, toAnswer):
			since, pause = attempt.EndedAt.AsTime(), min(2*pause, longestPause)
		default:
			break back
		}
	}
	if !t.free(reserved) {
		return fmt.Errorf("%s did not answer, and the attempt may have cost something", who)
	}
	if now.Sub(since) >= longestOutage {
		const minute = "2006-01-02 15:04"
		return fmt.Errorf("%s did not answer, and no attempt got further from %s to %s UTC",
			who, since.Format(minute), now.Format(minute))
	}
	return &Postponement{Delay: pause, WaitingFor: who + toAnswer}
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
