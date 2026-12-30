package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	reviewing "github.com/davecarr1024/denden/internal/review"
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
		asks("between", "\n  Make the very long thing that goes on past forty runes surely \nmore"),
		asks("long", "Make the very long thing that goes on past forty runes surely and then still further past eighty"),
		asks("word", strings.Repeat("x", 90)),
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
		`<a href="/task?id=between">Make the very long thing that goes on past forty runes surely</a>`,
		`<a href="/task?id=long">Make the very long thing that goes on past forty runes surely and then still…</a>`,
		`<a href="/task?id=word">` + strings.Repeat("x", 80) + `…</a>`,
		`<a href="/task?id=written">Add a small bell</a>`,
		`<a href="/task?id=wish-step-1">The first step</a>`,
		`<a href="/task?id=sync">Reading the documents into Knowledge</a>`,
		`<a href="/task?id=next">Deciding what comes next</a>`,
		`<a href="/task?id=odd">Count the shells</a>`,
		`<a href="/task?id=same">Sing <span class="sr">same</span></a>`,
		`<strong>Sing</strong> <span class="sr">twin</span>`,
		`<strong>Count the shells</strong>`,
		"10 requests are being worked on. All is well.</span>",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("want %q:\n%s", want, body)
		}
	}
}

func TestTheWorldSaysWhatAReviewReviews(t *testing.T) {
	t.Parallel()
	reviews := func(id, head string) *taskv1.Task {
		task := running(id)
		task.Contract = reviewing.ReviewChange.Name
		task.Input = packed(t, &reviewv1.ReviewChangeRequest{Change: &reviewv1.Change{
			Repository: "owner/repository", Base: strings.Repeat("0", 40), Head: head,
		}})
		return task
	}
	preparing := func(id string) *taskv1.Task {
		task := running(id + "/prepare")
		task.Contract = reviewing.Prepare.Name
		return task
	}
	prepared := func(id string, messages ...string) *taskv1.Task {
		material := &reviewv1.Material{}
		for _, message := range messages {
			material.Commits = append(material.Commits, &reviewv1.Commit{Message: message})
		}
		task := done(id+"/prepare", time.Second)
		task.Contract = reviewing.Prepare.Name
		task.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, material)}}
		return task
	}
	unread := running("unread") // Its reading does not say what it was asked.
	unread.Contract = reviewing.ReviewChange.Name
	change := running("change")
	change.Input = packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: "Ring a bell."}})
	world := &clocked{}
	world.set(noon,
		reviews("before", strings.Repeat("a", 40)), preparing("before"),
		reviews("other", strings.Repeat("b", 40)),
		reviews("one", strings.Repeat("c", 40)),
		prepared("one", "Zoom and move the <world> by touch\n\nWith two fingers."),
		reviews("several", strings.Repeat("d", 40)),
		prepared("several", "Add a bell", "Tune it", "Ring it twice"),
		reviews("silent", strings.Repeat("e", 40)), prepared("silent", "An older message", " \n"),
		unread,
		change, reviews("change/review", strings.Repeat("f", 40)), prepared("change/review", "Add a gong"),
	)

	answer, _ := open(world, "/world")

	body := answer.Body.String()
	for _, want := range []string{
		`<a href="/task?id=before">Review of aaaaaaa</a>`,
		`<a href="/task?id=other">Review of bbbbbbb</a>`,
		`<a href="/task?id=one">Review: Zoom and move the &lt;world&gt; by touch</a>`,
		`<a href="/task?id=several">Review of 3 commits: Ring it twice</a>`,
		`<a href="/task?id=silent">Review of eeeeeee</a>`,
		`<a href="/task?id=unread">Reviewing</a>`,
		`<a href="/task?id=change">Ring a bell.</a>`,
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
