package pages

import (
	"fmt"
	"slices"
	"strings"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
)

// unknownEnd is said of a request whose records do not say what came of it.
const unknownEnd = "It succeeded. What came of it is not known."

// result says in one sentence what came of a request, or what runs now. It reads
// only its tasks. The first of them has the state and the outcome of the task
// that ended the request.
func (r *request) result() string {
	if !r.Ended {
		return r.now()
	}
	switch r.Root.State {
	case taskv1.State_STATE_CANCELLED:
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
	// A result of an unknown type says nothing.
	message, _ := r.Root.Outcome.GetValue().UnmarshalNew()
	switch m := message.(type) {
	case *changev1.Developed:
		return developedWords(m)
	case *changev1.Landing:
		if commit := m.Commit; commit != "" {
			return landedWords(commit)
		}
		if len(m.Reasons) > 0 {
			return "It did not land" + keptFrom(m.Reasons) + "."
		}
	case *changev1.PullRequest:
		return "A pull request is open."
	case *proposalv1.Decided:
		if m.Approved {
			return "It was answered with yes."
		}
		return "It was answered with no."
	case *decisionv1.Response:
		return answerWords(m)
	case *decisionv1.Approval:
		return answerWords(m.Response)
	}
	return unknownEnd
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

func developedWords(d *changev1.Developed) string {
	if commit := d.GetLanding().GetCommit(); commit != "" {
		return landedWords(commit)
	}
	if d.GetPullRequest() != nil {
		if reasons := d.GetLanding().GetReasons(); len(reasons) > 0 {
			return "A pull request is open, and it did not land" + keptFrom(reasons) + "."
		}
		return "A pull request is open."
	}
	stopped := fmt.Sprintf("It stopped after %d %s: ", d.Rounds, plural(int(d.Rounds), "round"))
	switch d.GetStopped() {
	case changev1.Developed_STOPPED_ROUND_LIMIT:
		return stopped + "the last round still failed the check."
	case changev1.Developed_STOPPED_NOTHING_CHANGED:
		return stopped + "the fix of a failed check changed nothing."
	}
	return unknownEnd
}

func landedWords(commit string) string {
	return "It landed as commit " + commit[:min(len(commit), 7)] + "."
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

// answerWords is the sentence for a request that is a question, which the name
// of its shape answers more fully.
func answerWords(r *decisionv1.Response) string {
	if choice := r.GetChoice(); choice == decision.Yes || choice == decision.No {
		return "It was answered with " + choice + "."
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
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(reason.String(), "REASON_"), "_", " "))
}
