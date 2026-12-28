// Package model is how the implementation of a task asks a language model.
package model

import (
	"context"
	"encoding/json"
	"fmt"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/work"
)

// Model answers questions with JSON that has a given schema.
type Model interface {
	Name() string
	// MaxMicrodollars is the most that one answer may cost.
	MaxMicrodollars() int64
	// Ask asks one question. The answer says who gave it and what it cost, also
	// if there is an error, as far as that is known.
	//
	// The error says what the task should do. A *work.Postponement means that
	// the model cannot be asked for now, because a usage limit was reached or
	// its login is refused. A *work.Failure means that asking again cannot help,
	// as when the answer would cost too much. After any other error, the attempt
	// failed and may be tried again.
	Ask(ctx context.Context, question, schema string) (Answer, error)
}

// Answer is what came of asking a model.
type Answer struct {
	// Output is what the model said, as JSON with the schema of the question.
	Output json.RawMessage
	// Models names the models that answered, as the provider reports them.
	Models []string
	// Usage is what the answer cost, or nil if that is not known.
	Usage *taskv1.Usage
}

// Ask asks a question for a running task and reads the output as a T. It reports
// what the answer cost, also if there is an error, so call it at most once in an
// attempt. The answer is returned with an error too, for the names of the models.
func Ask[T any](ctx context.Context, t *work.Task, m Model, question, schema string) (T, Answer, error) {
	var value, none T
	answer, err := m.Ask(ctx, question, schema)
	if answer.Usage != nil {
		if reportErr := t.ReportUsage(ctx, answer.Usage); reportErr != nil {
			return none, answer, fmt.Errorf("report usage: %w", reportErr)
		}
	}
	if err != nil {
		return none, answer, err
	}
	if err := json.Unmarshal(answer.Output, &value); err != nil {
		return none, answer, fmt.Errorf("%s gave an unreadable answer: %w", m.Name(), err)
	}
	return value, answer, nil
}
