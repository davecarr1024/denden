// Package model is how the implementation of a task asks a language model.
package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/work"
)

// Count reads one optional token count of a provider's answer. One that is
// absent, or not a count, is not known. It is read apart from the rest, so that
// an unexpected shape loses the count and not the answer or its cost.
func Count(raw json.RawMessage) *int64 {
	var n *int64
	if json.Unmarshal(raw, &n) != nil || n == nil || *n < 0 {
		return nil
	}
	return n
}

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

// Editor is a model that can also change files.
type Editor interface {
	Model
	// Edit has the files of a directory changed as asked, and returns an answer
	// about it. The caller runs the program that does it: run gets a function that
	// makes the command for a directory. Errors are as for Ask, and an error of the
	// caller comes back unless the model says itself why it failed.
	//
	// denied are what the model may not change: files, and folders that end with a
	// slash, by their paths from the directory. The model is refused while it works,
	// as far as it can be, so the caller still has to check what was changed.
	Edit(ctx context.Context, question, schema string,
		run func(ctx context.Context, prepare func(dir string) *exec.Cmd) error, denied ...string) (Answer, error)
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

// Ask asks a question for a running task and reads the output as a T. It records
// which models answered and what that cost, also if there is an error, so call it
// at most once in an attempt.
func Ask[T any](ctx context.Context, t *work.Task, m Model, question, schema string) (T, error) {
	answer, err := m.Ask(ctx, question, schema)
	return read[T](ctx, t, m, answer, err)
}

// Edit has files changed for a running task, and otherwise does what Ask does.
func Edit[T any](ctx context.Context, t *work.Task, e Editor, question, schema string,
	run func(ctx context.Context, prepare func(dir string) *exec.Cmd) error, denied ...string,
) (T, error) {
	answer, err := e.Edit(ctx, question, schema, run, denied...)
	return read[T](ctx, t, e, answer, err)
}

func read[T any](ctx context.Context, t *work.Task, m Model, answer Answer, err error) (T, error) {
	var value, none T
	t.AnsweredBy(answer.Models...)
	if answer.Usage != nil {
		if reportErr := t.ReportUsage(ctx, answer.Usage); reportErr != nil {
			// The model's error says what the task should do, so it comes first.
			return none, errors.Join(err, fmt.Errorf("report usage: %w", reportErr))
		}
	}
	if err != nil {
		return none, err
	}
	if err := json.Unmarshal(answer.Output, &value); err != nil {
		return none, fmt.Errorf("%s gave an unreadable answer: %w", m.Name(), err)
	}
	return value, nil
}
