package pages_test

import (
	"html"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	reviewing "github.com/davecarr1024/denden/internal/review"
)

func packedEnding(t *testing.T, m proto.Message) *anypb.Any {
	t.Helper()
	value, err := anypb.New(m)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func returned(t *testing.T, m proto.Message) *taskv1.Task {
	t.Helper()
	return &taskv1.Task{Id: "job", State: taskv1.State_STATE_SUCCEEDED,
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packedEnding(t, m)}}}
}

func failedFor(id string, reason taskv1.Reason, cause string) *taskv1.Task {
	return &taskv1.Task{Id: id, State: taskv1.State_STATE_FAILED, Outcome: &taskv1.Outcome{
		Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Reason: reason, Cause: cause}}}}
}

// saidOfTheEnd is the sentence on how a request went, on its page.
func saidOfTheEnd(tasks []*taskv1.Task) string {
	answer, _ := open(changing{tree: tasks}, "/task?id=job")
	_, said, _ := strings.Cut(answer.Body.String(), `<h2>How it went</h2><p class="result">`)
	said, _, _ = strings.Cut(said, "</p>")
	return html.UnescapeString(said)
}

func TestEachEndingOfARequestIsSaidInOneSentence(t *testing.T) {
	t.Parallel()
	const (
		commit  = "0123456789abcdef"
		unknown = "It succeeded. What came of it is not known."
		left    = "Left for a person to land: pull request #7."
		unnamed = "It succeeded. It has a result, which its task page shows."
	)
	pull := &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 7}}
	stopped := func(why changev1.Developed_Stopped) *changev1.Developed {
		return &changev1.Developed{Rounds: 3, End: &changev1.Developed_Stopped_{Stopped: why}}
	}
	yes, no := &decisionv1.Response{Choice: decision.Yes}, &decisionv1.Response{Choice: decision.No}
	reviewed := returned(t, &reviewv1.Findings{})
	reviewed.Contract = reviewing.ReviewChange.Name
	running := &taskv1.Task{Id: "job", Contract: develop.WriteChange.Name, State: taskv1.State_STATE_RUNNING,
		Attempts: []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, Deadline: timestamppb.New(noon.Add(time.Minute))}}}
	cancelledStep := failedFor("job/a", taskv1.Reason_REASON_CANCELLED, "")
	cancelledStep.State = taskv1.State_STATE_CANCELLED
	for name, test := range map[string]struct {
		tasks []*taskv1.Task
		want  string
	}{
		"landed": {[]*taskv1.Task{returned(t, &changev1.Developed{End: pull, Landing: &changev1.Landing{Commit: commit}})},
			"Landed as 0123456789ab."},
		"landed by itself":     {[]*taskv1.Task{returned(t, &changev1.Landing{Commit: commit})}, "Landed as 0123456789ab."},
		"a pull request":       {[]*taskv1.Task{returned(t, &changev1.Developed{End: pull})}, left},
		"a pull request alone": {[]*taskv1.Task{returned(t, &changev1.PullRequest{Number: 7})}, left},
		"one reason": {[]*taskv1.Task{returned(t, &changev1.Developed{End: pull,
			Landing: &changev1.Landing{Reasons: []string{"a person\nlands."}}})},
			left + " It did not land by itself: a person lands."},
		"more reasons": {[]*taskv1.Task{returned(t, &changev1.Developed{End: pull,
			Landing: &changev1.Landing{Reasons: []string{"a person lands", "b", "c"}}})},
			left + " It did not land by itself: a person lands (and 2 more reasons)."},
		"not landed": {[]*taskv1.Task{returned(t, &changev1.Landing{Reasons: []string{"a person lands", "b"}})},
			"Left for a person to land. It did not land by itself: a person lands (and 1 more reason)."},
		"no reason": {[]*taskv1.Task{returned(t, &changev1.Landing{})}, "Left for a person to land."},
		"the last round": {[]*taskv1.Task{returned(t, stopped(changev1.Developed_STOPPED_ROUND_LIMIT))},
			"It stopped after 3 rounds: the last round that was allowed still failed the check."},
		"nothing changed": {[]*taskv1.Task{returned(t, stopped(changev1.Developed_STOPPED_NOTHING_CHANGED))},
			"It stopped after 3 rounds: the fix of a failed check changed nothing."},
		"approved": {[]*taskv1.Task{returned(t, &proposalv1.Decided{Approved: true,
			Proposal: &proposalv1.Proposal{Steps: []*proposalv1.Step{{}, {}}}})},
			"The proposal was answered with yes, with 2 steps."},
		"not approved": {[]*taskv1.Task{returned(t, &proposalv1.Decided{})},
			"Ended well without a change: the proposal was not approved."},
		"a review":       {[]*taskv1.Task{reviewed}, "Nothing was found."},
		"a yes":          {[]*taskv1.Task{returned(t, yes)}, "It was answered with yes."},
		"a no":           {[]*taskv1.Task{returned(t, &decisionv1.Approval{Response: no})}, "It was answered with no."},
		"other words":    {[]*taskv1.Task{returned(t, &decisionv1.Response{Text: "later"})}, "It was answered."},
		"no end":         {[]*taskv1.Task{returned(t, &changev1.Developed{})}, unnamed},
		"another result": {[]*taskv1.Task{returned(t, &changev1.Patch{})}, unnamed},
		"no value":       {[]*taskv1.Task{{Id: "job", State: taskv1.State_STATE_SUCCEEDED}}, unknown},
		"cancelled":      {[]*taskv1.Task{{Id: "job", State: taskv1.State_STATE_CANCELLED}}, "It was cancelled."},
		"a newer reason": {[]*taskv1.Task{failedFor("job", taskv1.Reason(999), "")},
			"It failed: a reason that this program does not know."},
		"failed for another": {[]*taskv1.Task{
			failedFor("job", taskv1.Reason_REASON_DEPENDENCY_FAILED, "job/a"),
			failedFor("job/a", taskv1.Reason_REASON_BUDGET_EXHAUSTED, ""),
		}, "It failed: there was not enough left to pay for it."},
		"failed for a cancelled step": {[]*taskv1.Task{
			failedFor("job", taskv1.Reason_REASON_DEPENDENCY_FAILED, "job/a"), cancelledStep,
		}, "It failed: a required step was cancelled."},
		"failed for one that is gone": {[]*taskv1.Task{failedFor("job", taskv1.Reason_REASON_DEPENDENCY_FAILED, "job/a")},
			"It failed: a required step did not complete."},
		"running":       {[]*taskv1.Task{running}, "Running now: Writing the change."},
		"waiting":       {[]*taskv1.Task{{Id: "job", State: taskv1.State_STATE_READY}}, "Nothing runs now."},
		"waits for you": {[]*taskv1.Task{{Id: "job", State: taskv1.State_STATE_READY, Human: true}}, "Nothing runs now: it waits for you."},
	} {
		if got := saidOfTheEnd(test.tasks); got != test.want {
			t.Errorf("%s: the page says %q, want %q", name, got, test.want)
		}
	}
	want := map[taskv1.Reason]string{
		taskv1.Reason_REASON_UNSPECIFIED:              "It failed. The reason is not known.",
		taskv1.Reason_REASON_INVALID_INPUT:            "It failed: what it was given was wrong.",
		taskv1.Reason_REASON_INSUFFICIENT_INFORMATION: "It failed: it was not told enough.",
		taskv1.Reason_REASON_NOT_POSSIBLE:             "It failed: what it was asked for cannot be done.",
		taskv1.Reason_REASON_NOT_PERMITTED:            "It failed: it may not do that.",
		taskv1.Reason_REASON_BUDGET_EXHAUSTED:         "It failed: there was not enough left to pay for it.",
		taskv1.Reason_REASON_ATTEMPTS_EXHAUSTED:       "It failed: no tries were left.",
		taskv1.Reason_REASON_DEPENDENCY_FAILED:        "It failed: a required step did not complete.",
		taskv1.Reason_REASON_CANCELLED:                "It failed: a required step was cancelled.",
	}
	for number, name := range taskv1.Reason_name {
		reason := taskv1.Reason(number)
		got := saidOfTheEnd([]*taskv1.Task{failedFor("job", reason, "")})
		if sentence := want[reason]; sentence == "" || got != sentence {
			t.Errorf("%s: the page says %q, want %q", name, got, sentence)
		}
	}
}

func TestARequestThatIsAQuestionKeepsWhatItAsks(t *testing.T) {
	t.Parallel()
	asked := returned(t, &decisionv1.Response{Choice: "go"})
	asked.Contract, asked.Human = decision.Decide.Name, true
	asked.CompleteInput = packedEnding(t, &decisionv1.DecideRequest{Brief: &decisionv1.Brief{
		Title: "Ship it?", Options: []*decisionv1.Option{{Key: "go", Label: "Go ahead."}}}})
	at := timestamppb.New(noon)
	asked.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, Worker: decision.Decider,
		StartedAt: at, EndedAt: at}}
	tasks := []*taskv1.Task{asked}
	if got, want := saidOfTheEnd(tasks), "It was answered: Go ahead."; got != want {
		t.Errorf("the page says %q, want %q", got, want)
	}
	history := []*taskv1.Transition{{Task: "job", To: taskv1.State_STATE_READY, At: at}}
	answer, _ := open(changing{tree: tasks, history: history}, "/task?id=job")
	body := answer.Body.String()
	if !strings.Contains(body, ">Ship it?</a>") || strings.Contains(body, "You said:") {
		t.Errorf("the request is not called by what it asks:\n%s", body)
	}
}

func TestAnAnsweredQuestionIsCalledByItsAnswer(t *testing.T) {
	t.Parallel()
	brief := &decisionv1.DecideRequest{Brief: &decisionv1.Brief{Options: []*decisionv1.Option{{Key: "yes", Label: "yes"}}}}
	tasks := []*taskv1.Task{{Id: "job", State: taskv1.State_STATE_READY}}
	var history []*taskv1.Transition
	for id, worker := range map[string]string{"job/you": decision.Decider, "job/ann": "ann", "job/nobody": "", "job/view": ""} {
		asked := &taskv1.Task{Id: id, Contract: decision.Decide.Name, Human: true, State: taskv1.State_STATE_SUCCEEDED,
			CompleteInput: packedEnding(t, brief),
			Outcome:       &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packedEnding(t, &decisionv1.Response{Choice: "yes"})}}}
		if worker != "" {
			asked.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, Worker: worker}}
		}
		if id == "job/view" {
			asked.ReusedView = 3
		}
		tasks = append(tasks, asked)
		history = append(history, &taskv1.Transition{Task: id, To: taskv1.State_STATE_READY, At: timestamppb.New(noon)})
	}
	answer, _ := open(changing{tree: tasks, history: history}, "/task?id=job")
	body := answer.Body.String()
	for _, want := range []string{">You said: yes</a>", ">ann said: yes</a>", ">Answered: yes</a>", ">A reused view said: yes</a>"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page does not say %q:\n%s", want, body)
		}
	}
}

func TestTheMapLeavesOutAWaitThatOnlyATransitionRecords(t *testing.T) {
	t.Parallel()
	before := timestamppb.New(noon.Add(-31 * time.Minute))
	tasks := []*taskv1.Task{
		{Id: "job", Contract: develop.WriteChange.Name, State: taskv1.State_STATE_READY, SubmittedAt: before,
			Attempts: []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, StartedAt: before, EndedAt: before}}},
		{Id: "job/part", State: taskv1.State_STATE_SUCCEEDED, SubmittedAt: before},
		// Asked after the root began to wait, so it is not what was waited for.
		{Id: "job/ask", Contract: decision.Decide.Name, State: taskv1.State_STATE_READY, Human: true,
			SubmittedAt: timestamppb.New(noon.Add(-30 * time.Minute))},
	}
	answer, _ := open(changing{unfinished: tasks[:1], tree: tasks}, "/world")
	body := answer.Body.String()
	for _, want := range []string{
		`<p class="result">Nothing runs now: it waits for you.</p>`, `data-go="job">Writing the change</a>`,
		`data-go="job/ask">Waiting for your decision</a></li>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the map does not say %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "something outside</li>") {
		t.Errorf("the map guesses what was waited for:\n%s", body)
	}
}
