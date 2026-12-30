package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestTheWorldNamesEachRequestByWhatItIsAbout(t *testing.T) {
	t.Parallel()
	asks := func(id, text string) *taskv1.Task {
		task := running(id)
		task.Input = packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: text}})
		return task
	}
	writes := func(id, title string) *taskv1.Task {
		task := done(id, time.Second)
		task.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, &changev1.Patch{Title: title})}}
		return task
	}
	under := func(id, contract string) *taskv1.Task {
		task := running(id)
		task.Contract = contract
		return task
	}
	world := &clocked{}
	world.set(noon,
		asks("long", "\n  Make the very long thing that goes on past forty runes surely \nmore"),
		asks("word", strings.Repeat("x", 50)),
		asks("written", "Ring a bell."), writes("written/write", "Add a bell"), writes("written/fix", "Add a small bell"),
		asks("wish-step-1", "The first step\n\nIts text."), writes("wish-step-1/write", "Another title"),
		under("sync", "denden.review.v1.ProjectService.ReconcileDocuments"),
		under("next", "denden.change.v1.ChangeService.NextStep"),
		under("odd", "denden.odd.v1.OddService.CountTheShells"),
		under("same", "denden.odd.v1.OddService.Sing"), under("twin", "denden.odd.v1.OddService.Sing"),
	)

	answer, _ := open(world, "/world")

	body := answer.Body.String()
	for _, want := range []string{
		`<a href="/task?id=long">Make the very long thing that goes on…</a>`,
		`<a href="/task?id=word">` + strings.Repeat("x", 40) + `…</a>`,
		`<a href="/task?id=written">Add a small bell</a>`,
		`<a href="/task?id=wish-step-1">The first step</a>`,
		`<a href="/task?id=sync">Reading the documents into Knowledge</a>`,
		`<a href="/task?id=next">Deciding what comes next</a>`,
		`<a href="/task?id=odd">Count the shells</a>`,
		`<a href="/task?id=same">Sing <span class="sr">same</span></a>`,
		`<strong>Sing</strong> <span class="sr">twin</span>`,
		`<strong>Count the shells</strong>`,
		"9 requests are being worked on. All is well.</span>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("want %q:\n%s", want, body)
		}
	}
}

func TestTheWorldSaysAtAGlanceHowThingsAre(t *testing.T) {
	t.Parallel()
	question := func(id string) *taskv1.Task {
		return &taskv1.Task{
			Id: id, Contract: "denden.testing.v1.WritingService.Review",
			State: taskv1.State_STATE_READY, Human: true, CompleteInput: &anypb.Any{},
		}
	}
	var many []*taskv1.Task
	for i := range 10 {
		many = append(many, done(fmt.Sprint("job-", i), time.Second))
	}
	for name, test := range map[string]struct {
		tasks []*taskv1.Task
		want  []string
	}{
		"nothing": {nil, []string{"No request is being worked on. All is well."}},
		"one":     {[]*taskv1.Task{running("job")}, []string{"1 request is being worked on. All is well."}},
		"a failure and a question": {
			[]*taskv1.Task{running("job"), {Id: "job/part", State: taskv1.State_STATE_FAILED}, running("other"), question("other/ask")},
			[]string{"2 requests are being worked on. Something has failed in 1 request. 1 question waits for you.<"},
		},
		"questions that read alike": {
			[]*taskv1.Task{running("job"), question("job/one"), question("job/two")},
			[]string{
				"2 questions wait for you.<",
				`<strong>Review</strong> <span class="why">A task</span> <span class="sr">job/one</span>`,
			},
		},
		"work that only waits": {
			[]*taskv1.Task{{Id: "job", State: taskv1.State_STATE_READY, CompleteInput: &anypb.Any{}}},
			[]string{"No request is being worked on. 1 request waits, and nothing of it runs.</span>"},
		},
		"an incomplete reading": {many, []string{
			`<p class="glance incomplete">This reading may be incomplete: only the ten requests`,
			"How things are is not known.",
		}},
	} {
		world := &clocked{}
		world.set(noon, test.tasks...)
		answer, _ := open(world, "/world")
		body := answer.Body.String()
		for _, want := range test.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s: want %q:\n%s", name, want, body)
			}
		}
	}
}
