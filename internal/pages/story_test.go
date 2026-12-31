package pages_test

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestHowItWentHasALineForEachStepThatDidSomething(t *testing.T) {
	t.Parallel()
	at := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(noon.Add(d * time.Minute)) }
	packed := func(m proto.Message) *anypb.Any {
		value, err := anypb.New(m)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	var history []*taskv1.Transition
	ready := func(id string, minute time.Duration) {
		history = append(history, &taskv1.Transition{Task: id, To: taskv1.State_STATE_READY, At: at(minute)})
	}
	tried := func(state taskv1.AttemptState, worker string, from, to time.Duration, models ...string) *taskv1.Attempt {
		return &taskv1.Attempt{State: state, Worker: worker, StartedAt: at(from), EndedAt: at(to), Models: models}
	}
	const (
		done = taskv1.State_STATE_SUCCEEDED
		ok   = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
	)
	question := func(id, worker, key, label string, from, to time.Duration) *taskv1.Task {
		ready(id, from)
		return &taskv1.Task{
			Id: id, Contract: "x." + map[bool]string{true: "Ask", false: "Choose"}[key == "yes"], Human: true, State: done,
			CompleteInput: packed(&decisionv1.DecideRequest{Brief: &decisionv1.Brief{Options: []*decisionv1.Option{{Key: key, Label: label}}}}),
			Outcome:       &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(&decisionv1.Response{Choice: key})}},
			Attempts:      []*taskv1.Attempt{tried(ok, worker, to, to)},
		}
	}
	ready("job/write", -59)
	ready("job/write", -57)
	ready("job/check", -45)
	ready("job/running", -2)
	running := tried(taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, "w", -2, 0)
	running.EndedAt = nil
	failure := func(reason taskv1.Reason) *taskv1.Outcome {
		return &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Reason: reason}}}
	}
	// A program that the page has words for is named so, and no worker by its ID.
	const worker = "48248b61f2d7"
	checked := tried(taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, worker, -44, -44)
	checked.Implementation = "github"
	quick := tried(ok, "", -5, -5)
	quick.EndedAt = timestamppb.New(noon.Add(-5*time.Minute + 10*time.Millisecond))
	tasks := []*taskv1.Task{
		{Id: "job", Contract: "x.Plan", State: taskv1.State_STATE_HANDED_OFF, HandedOffTo: "job/write",
			Attempts: []*taskv1.Attempt{tried(taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF, "w", -60, -59)}},
		{Id: "job/write", Contract: "x.Write", State: done, Attempts: []*taskv1.Attempt{
			tried(taskv1.AttemptState_ATTEMPT_STATE_FAILED, "a", -58, -57, "sol"), tried(ok, "b", -50, -45, "sol"),
		}},
		{Id: "job/check", Contract: "x.CheckChange", State: taskv1.State_STATE_READY,
			Attempts: []*taskv1.Attempt{checked}},
		question("job/ask", "dave", "yes", "Yes, go", -44, -40),
		question("job/hidden", "…", "…", "…", -30, -30),
		{Id: "job/running", Contract: "x.Judge", State: taskv1.State_STATE_RUNNING, Attempts: []*taskv1.Attempt{running}},
		{Id: "job/dropped", Contract: "x.Review", State: taskv1.State_STATE_CANCELLED, Outcome: failure(taskv1.Reason_REASON_CANCELLED),
			Attempts: []*taskv1.Attempt{tried(taskv1.AttemptState_ATTEMPT_STATE_CANCELLED, "w", -3, -2)}},
		{Id: "job/broke", Contract: "x.Fix", State: taskv1.State_STATE_FAILED, Outcome: failure(taskv1.Reason_REASON_ATTEMPTS_EXHAUSTED)},
		{Id: "job/quick", Contract: "x.Look", State: done, Attempts: []*taskv1.Attempt{quick}},
		{Id: "job/idle", Contract: "x.Idle", State: taskv1.State_STATE_BLOCKED},
	}
	answer, _ := open(changing{tree: tasks, history: history}, "/task?id=job")
	_, section, found := strings.Cut(answer.Body.String(), `<section id="went">`)
	section, after, _ := strings.Cut(section, "</section>")
	if !found {
		t.Fatalf("the page does not say how it went:\n%s", answer.Body)
	}
	for _, want := range []string{
		">Write</a> · by sol · 2 tries · took 6m0s · waited 8m0s for a worker</li>",
		">Check change</a> · by GitHub · waited 44m0s for a time or something outside</li>",
		">Ask</a> · by dave · waited 4m0s for a person · answered: Yes, go</li>",
		">Choose</a> · by … · answered: …</li>",
		">Judge</a> · running for 2m0s</li>",
		">Review</a> · took 1m0s · <b>cancelled</b></li>",
		">Fix</a> · <b>failed: attempts exhausted</b></li>",
		">Look</a> · took under 1s</li>",
		"1 step that only plans or hands on is left out.",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("how it went does not say %q:\n%s", want, section)
		}
	}
	if strings.Contains(section, worker) {
		t.Errorf("how it went names a worker by its ID:\n%s", section)
	}
	if got := strings.Count(section, "<li>"); got != 8 {
		t.Errorf("%d lines, want 8:\n%s", got, section)
	}
	if !strings.Contains(after, "<details><summary>What happened</summary>") {
		t.Errorf("the history is not folded:\n%s", after)
	}

	answer, _ = open(changing{tree: tasks, history: history}, "/task?id=job/write")
	body := answer.Body.String()
	if strings.Contains(body, `id="went"`) || strings.Contains(body, "<details><summary>What happened") || !strings.Contains(body, "<h2>What happened</h2>") {
		t.Errorf("the page of a step has changed:\n%s", body)
	}
}

func TestTheResultAndInputOfATaskAreFolded(t *testing.T) {
	t.Parallel()
	const address = "https://github.com/o/r/pull/7"
	link := `<a href="` + address + `">Pull request #7</a></p><details><summary>The raw result, `
	pull := &changev1.PullRequest{Number: 7, Url: address}
	for name, test := range map[string]struct {
		result proto.Message
		linked bool
	}{
		"a pull request":            {pull, true},
		"a change that opened one":  {&changev1.Developed{End: &changev1.Developed_PullRequest{PullRequest: pull}}, true},
		"an address kept back":      {&changev1.PullRequest{Number: 7, Url: "…"}, false},
		"a change that opened none": {&changev1.Developed{}, false},
	} {
		value, err := anypb.New(test.result)
		if err != nil {
			t.Fatal(err)
		}
		answer, _ := open(changing{tree: []*taskv1.Task{{
			Id: "job", State: taskv1.State_STATE_SUCCEEDED, Input: value,
			Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}},
		}}}, "/task?id=job")
		body := answer.Body.String()
		for _, want := range []string{"<details><summary>The raw result, ", "<details><summary>The raw input, ", " characters</summary><pre>"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the page does not say %q:\n%s", name, want, body)
			}
		}
		if strings.Contains(body, link) != test.linked || strings.Contains(body, ">Pull request #7</a>") != test.linked {
			t.Errorf("%s: want a link above the fold: %t\n%s", name, test.linked, body)
		}
	}
}
