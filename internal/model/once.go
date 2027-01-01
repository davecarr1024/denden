package model

import (
	"errors"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/work"
)

// AtOnce ends a task for which nobody is to wait: an error that only puts a question to a
// model off, such as because its plan is used up or it is away, becomes a failure. Any other
// stays as it is.
func AtOnce(m Model, err error) error {
	var later *work.Postponement
	var outage *work.Outage
	waitingFor := ""
	switch {
	case errors.As(err, &later):
		waitingFor = later.WaitingFor
	case errors.As(err, &outage):
		waitingFor = outage.Of + " to answer"
	default:
		return err
	}
	return &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: m.Name() + " was out, waiting for " + waitingFor}
}
