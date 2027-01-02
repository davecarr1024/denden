package pages

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/reflect/protoregistry"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/propose"
)

// unknownEnd is said of a request whose records do not say what came of it.
const unknownEnd = "It succeeded. What came of it is not known."

// result says in a sentence or a few what came of a request, or what runs now. It reads
// only its tasks. The first of them has the state and the outcome of the task
// that ended the request.
func (r *request) result() string {
	if !r.Ended {
		return r.now()
	}
	switch r.Root.State {
	case taskv1.State_STATE_CANCELLED:
		if cause := find(r.Root, r.Root.Outcome.GetFailure().GetCause()); cause != nil && propose.LapsedQuestion(cause.Task) {
			return "The question was not answered within a week."
		}
		return "It was cancelled."
	case taskv1.State_STATE_FAILED:
		failure := r.Root.Outcome.GetFailure()
		// One that failed because another did has the reason of that one.
		for range r.All {
			if failure.GetReason() != taskv1.Reason_REASON_DEPENDENCY_FAILED {
				break
			}
			cause := find(r.Root, failure.GetCause())
			if cause == nil || cause.Outcome.GetFailure() == nil {
				break
			}
			failure = cause.Outcome.GetFailure()
		}
		if failure.GetReason() == taskv1.Reason_REASON_UNSPECIFIED {
			return "It failed. The reason is not known."
		}
		return "It failed: " + reasonWords(failure.GetReason()) + "."
	}
	// Without a value, or with a damaged one, nothing is known. One of a type that
	// this program does not know is a result all the same.
	message, err := r.Root.Outcome.GetValue().UnmarshalNew()
	if err != nil && !errors.Is(err, protoregistry.NotFound) {
		return unknownEnd
	}
	said := cameOf(r.Root.Task)
	var reasons []string // Why it did not land by itself.
	switch m := message.(type) {
	case *changev1.Developed:
		if end, ok := m.End.(*changev1.Developed_Stopped_); ok && said == "" {
			return fmt.Sprintf("It stopped after %d %s: %s.", m.Rounds, plural(int(m.Rounds), "round"), whyStopped(end.Stopped))
		}
		if m.GetLanding().GetCommit() == "" && m.GetPullRequest() != nil {
			reasons = m.GetLanding().GetReasons()
		}
	case *changev1.Landing:
		if m.Commit == "" {
			reasons = m.Reasons
		}
	case *changev1.PullRequest:
		said = leftForPerson(m)
	case *decisionv1.Response:
		return answerWords(r.Root.Task, m)
	case *decisionv1.Approval:
		return answerWords(r.Root.Task, m.Response)
	case *reviewv1.Findings:
		said = "" // They are told as those of a step are.
	}
	if said == "" {
		return asAStep(r.Root.Task)
	}
	said = strings.ToUpper(said[:1]) + said[1:] + "."
	if len(reasons) > 0 {
		said += " It did not land by itself" + keptFrom(reasons) + "."
	}
	return said
}

// asAStep says what came of a request in the words that the map has for a step,
// each line ended so that they can be read one after another.
func asAStep(t *taskv1.Task) string {
	lines, _ := resultLines(t)
	if lines[0] == unworded {
		return "It succeeded. " + unworded
	}
	for i, line := range lines {
		if !strings.HasSuffix(line, ":") {
			lines[i] = because(line)
		}
	}
	return strings.Join(lines, " ")
}

// now says what runs of a request that goes on, in the words of its shapes.
func (r *request) now() string {
	var running []string
	for _, n := range r.All {
		if n.Sign.Look == "lit" && !slices.Contains(running, n.Name) {
			running = append(running, n.Name)
		}
	}
	switch {
	case len(running) > 0:
		return "Running now: " + strings.Join(running, ", ") + "."
	case r.Asking > 0:
		return "Nothing runs now: it waits for you."
	}
	return "Nothing runs now."
}

// keptFrom says the first reason that kept a change from landing, on one line,
// and how many more there are.
func keptFrom(reasons []string) string {
	said := ": " + strings.TrimRight(strings.Join(strings.Fields(reasons[0]), " "), ".")
	if more := len(reasons) - 1; more > 0 {
		said += fmt.Sprintf(" (and %d more %s)", more, plural(more, "reason"))
	}
	return said
}

// answerWords is the sentence for a request that is itself a question, with the
// answer if that is recorded.
func answerWords(t *taskv1.Task, r *decisionv1.Response) string {
	if choice := r.GetChoice(); choice == decision.Yes || choice == decision.No {
		return "It was answered with " + choice + "."
	}
	if said := beginning(answered(t)); said != "" {
		return "It was answered: " + strings.TrimRight(said, ".") + "."
	}
	return "It was answered."
}

// answerName is what a question that was answered is called, or "" if the task
// is none or its answer is not recorded.
func answerName(t *taskv1.Task) string {
	if !t.Human {
		return ""
	}
	said := beginning(answered(t))
	if said == "" {
		return ""
	}
	by := ""
	if n := len(t.Attempts); n > 0 {
		by = t.Attempts[n-1].Worker
	} else if t.ReusedView != 0 {
		by = "A reused view"
	}
	switch by {
	case "":
		return "Answered: " + said
	case decision.Decider:
		return "You said: " + said
	}
	return by + " said: " + said
}

// reasonWords is why a task failed or was cancelled, in words.
func reasonWords(reason taskv1.Reason) string {
	words := map[taskv1.Reason]string{
		taskv1.Reason_REASON_UNSPECIFIED:              "no reason was given",
		taskv1.Reason_REASON_INVALID_INPUT:            "what it was given was wrong",
		taskv1.Reason_REASON_INSUFFICIENT_INFORMATION: "it was not told enough",
		taskv1.Reason_REASON_NOT_POSSIBLE:             "what it was asked for cannot be done",
		taskv1.Reason_REASON_NOT_PERMITTED:            "it may not do that",
		taskv1.Reason_REASON_BUDGET_EXHAUSTED:         "there was not enough left to pay for it",
		taskv1.Reason_REASON_ATTEMPTS_EXHAUSTED:       "no tries were left",
		taskv1.Reason_REASON_DEPENDENCY_FAILED:        "a required step did not complete",
		taskv1.Reason_REASON_CANCELLED:                "a required step was cancelled",
	}
	if phrase, ok := words[reason]; ok {
		return phrase
	}
	return "a reason that this program does not know"
}
