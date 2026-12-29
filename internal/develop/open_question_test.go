package develop

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
)

func TestOpenQuestionConflictOnlyAcceptsTheSchedulingCollision(t *testing.T) {
	for name, err := range map[string]error{
		"nil":                  nil,
		"other precondition":   connect.NewError(connect.CodeFailedPrecondition, errors.New("approval unavailable")),
		"different error code": connect.NewError(connect.CodeUnavailable, errors.New("there is already an open question for this key")),
	} {
		t.Run(name, func(t *testing.T) {
			if openQuestionConflict(err) {
				t.Fatalf("unrelated error treated as an open-question collision: %v", err)
			}
		})
	}
}
