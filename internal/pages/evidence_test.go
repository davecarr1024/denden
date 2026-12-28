package pages_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
)

// inRepository says which repository a request for a change is for.
func inRepository(t *testing.T, name string, asked *taskv1.Task) *taskv1.Task {
	t.Helper()
	asked.Input = packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{
		Repository: &changev1.Repository{Name: name}, Text: asked.Id,
	}})
	return asked
}

// evidenceOf reads the page of changes and returns its summary.
func evidenceOf(t *testing.T, scheduler taskv1connect.TaskServiceClient) string {
	t.Helper()
	answer, _ := open(scheduler, "/changes")
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
	}
	_, after, _ := strings.Cut(answer.Body.String(), `<section id="evidence">`)
	section, _, _ := strings.Cut(after, "</section>")
	return section
}

// history is a mixed reading of changes to one repository.
func history(t *testing.T, repository string) []*taskv1.Task {
	t.Helper()
	landed := &changev1.Landing{Commit: "0123456789abcdef"}
	refused := &changev1.Landing{Reasons: []string{"held"}}
	ended := func(id string, value *changev1.Developed) *taskv1.Task {
		return inRepository(t, repository, developed(t, id, id, value))
	}
	asked := func(id string, state taskv1.State) *taskv1.Task {
		return inRepository(t, repository, asking(t, id, id, state))
	}
	unread := asked("unread", taskv1.State_STATE_SUCCEEDED)
	return []*taskv1.Task{
		ended("simpler", &changev1.Developed{End: pulled(111, ""), Landing: landed}),
		ended("repaired", &changev1.Developed{End: pulled(20, ""), Landing: landed, RepairFailed: "no luck"}),
		ended("ask-8165893202", &changev1.Developed{End: pulled(104, ""), Landing: refused}),
		ended("ask-8166665819", &changev1.Developed{End: pulled(109, "")}),
		ended("ask-8166480581", &changev1.Developed{End: pulled(110, ""), Landing: refused}),
		asked("ask-8166629969", taskv1.State_STATE_FAILED),
		ended("stuck", &changev1.Developed{End: stopped(changev1.Developed_STOPPED_ROUND_LIMIT)}),
		asked("gone", taskv1.State_STATE_CANCELLED),
		asked("open", taskv1.State_STATE_READY),
		unread,
	}
}

// linked is how a count names the requests that make it up.
func linked(ids ...string) string {
	links := make([]string, len(ids))
	for i, id := range ids {
		links[i] = fmt.Sprintf(`<a href="/task?id=%s">%s</a>`, id, id)
	}
	return fmt.Sprintf("(%s)</li>", strings.Join(links, ", "))
}

func TestTheChangesTallyEveryRequestOnce(t *testing.T) {
	t.Parallel()
	tasks := history(t, "davecarr1024/denden")
	// A request that is listed twice is still one.
	scheduler := underWay{tasks: append(tasks, tasks[0])}
	got := evidenceOf(t, scheduler)

	for _, want := range []string{
		"not all repository work",
		"Requests for a change: 10</p>",
		"Self-landed, as the request records: 2 " + linked("simpler", "repaired"),
		"Pull request opened, no landing recorded: 3 " + linked("ask-8165893202", "ask-8166665819", "ask-8166480581"),
		"Stopped without a pull request: 1 " + linked("stuck"),
		"Failed without a recorded pull request: 1 " + linked("ask-8166629969"),
		"Cancelled: 1 " + linked("gone"),
		"Unfinished: 1 " + linked("open"),
		"Ended, but what came of it cannot be read: 1 " + linked("unread"),
		"A repair or update failed after a head had passed: 1 " + linked("repaired"),
		"Repeat requests: 2 documented " + linked("simpler", "ask-8166665819"),
		"Abandonments: 2 documented " + linked("ask-8166665819", "ask-8166480581"),
		"Outside coordination: 1 documented " + linked("ask-8165893202"),
		"retrospective testimony",
		`(#111): The third and simpler try at that wish. A session thought of the simpler one. Planner: a session. Rescuer: unknown. See <a href="/task?id=ask-8166629969">the first try</a>. See <a href="/task?id=ask-8166665819">#109</a>.`,
		`Planner: unknown. Rescuer: unknown. See <a href="/task?id=ask-8166665819">#109</a>. See <a href="/task?id=simpler">#111</a>.`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the summary does not show %s:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "data-note="); n != 5 {
		t.Errorf("%d notes, want 5:\n%s", n, got)
	}
	if again := evidenceOf(t, scheduler); again != got {
		t.Errorf("a second reading differs:\n%s\n%s", got, again)
	}
}

func TestNotesStayWithTheirRepository(t *testing.T) {
	t.Parallel()
	got := evidenceOf(t, underWay{tasks: history(t, "someone/else")})
	for _, want := range []string{
		"Repeat requests: none documented here, and whether there were any is unknown",
		"Abandonments: none documented here, and whether there were any is unknown",
		"Outside coordination: none documented here, and whether there were any is unknown",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the summary does not show %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "data-note=") {
		t.Errorf("notes on another repository are shown:\n%s", got)
	}
}

func TestTheTallySaysWhatItDidNotRead(t *testing.T) {
	t.Parallel()
	// A note may name a request that this reading does not hold.
	alone := history(t, "davecarr1024/denden")[:1]
	got := evidenceOf(t, underWay{tasks: alone})
	for _, want := range []string{
		"See the first try, not in this reading.",
		"A repair or update failed after a head had passed: none recorded",
		"Abandonments: none documented here",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the summary does not show %s:\n%s", want, got)
		}
	}
	// An outcome that no request has is not counted as zero.
	if strings.Contains(got, "Cancelled") {
		t.Errorf("an outcome without requests is shown:\n%s", got)
	}

	empty := evidenceOf(t, underWay{})
	if !strings.Contains(empty, "nothing to tally") || strings.Contains(empty, "Requests for a change:") {
		t.Errorf("an empty reading is tallied:\n%s", empty)
	}

	var many []*taskv1.Task
	for i := range 201 {
		many = append(many, asking(t, fmt.Sprintf("job-%03d", i), "Work", taskv1.State_STATE_FAILED))
	}
	partial := evidenceOf(t, long{tasks: many})
	for _, want := range []string{"Older root requests were left out.", "Requests for a change: 200</p>"} {
		if !strings.Contains(partial, want) {
			t.Errorf("a partial reading does not show %s", want)
		}
	}
}
