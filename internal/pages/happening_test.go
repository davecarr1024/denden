package pages_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
	reviewing "github.com/davecarr1024/denden/internal/review"
)

// present is a scheduler with open and ended requests, each given with all of
// its tasks. Each of its two readings for what happens now may fail.
type present struct {
	taskv1connect.TaskServiceClient
	open, ended                       []*taskv1.Task
	failOpen, failEnded, failsHistory bool
}

func (p present) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	tasks := append(append([]*taskv1.Task{}, p.open...), p.ended...)
	switch r.Msg.Progress {
	case taskv1.Progress_PROGRESS_UNFINISHED:
		if p.failOpen {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
		}
		tasks = p.open
	case taskv1.Progress_PROGRESS_ENDED:
		if p.failEnded {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
		}
		tasks = p.ended
	}
	response := &taskv1.ListResponse{ReadAt: timestamppb.New(noon)}
	for _, t := range tasks {
		root, _, below := strings.Cut(t.Id, "/")
		if root == r.Msg.Root || (r.Msg.Root == "" && !below) {
			response.Tasks = append(response.Tasks, t)
		}
	}
	return connect.NewResponse(response), nil
}

func (p present) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if p.failsHistory {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return connect.NewResponse(&taskv1.HistoryResponse{}), nil
}

// happeningPart reads the page of changes, and returns what it says happens now.
func happeningPart(t *testing.T, scheduler present) string {
	t.Helper()
	answer, _ := open(scheduler, "/changes")
	body := answer.Body.String()
	_, after, found := strings.Cut(body, `<div id="happening">`)
	part, rest, ends := strings.Cut(after, "</div>")
	if answer.Code != http.StatusOK || !found || !ends || !strings.Contains(rest, `<h1 id="list">Changes</h1>`) ||
		strings.Contains(body, "secret") {
		t.Fatalf("status = %d, want what happens above the list, and no detail:\n%s", answer.Code, body)
	}
	return part
}

// reviewOf is a request that is no change.
func reviewOf(id string, state taskv1.State) *taskv1.Task {
	return &taskv1.Task{Id: id, Contract: reviewing.ReviewChange.Name, ContractVersion: 3, State: state, SubmittedAt: timestamppb.New(noon)}
}

// over gives a task an attempt that ended this long ago.
func over(task *taskv1.Task, ago time.Duration) *taskv1.Task {
	task.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_CANCELLED, EndedAt: timestamppb.New(noon.Add(-ago))}}
	return task
}

func TestWhatIsOpenSaysWhereItStands(t *testing.T) {
	t.Parallel()
	ready, handed := taskv1.State_STATE_READY, taskv1.State_STATE_HANDED_OFF
	writing := &taskv1.Task{
		Id: "runs/write", Contract: develop.WriteChange.Name, State: taskv1.State_STATE_RUNNING,
		Attempts: []*taskv1.Attempt{{Worker: "ann", Deadline: timestamppb.New(noon.Add(time.Minute))}},
	}
	asks := &taskv1.Task{Id: "asks/choose", Contract: "denden.x.v1.AskService.Choose", State: ready, Human: true, SubmittedAt: timestamppb.New(noon)}
	postponed := func(id string) *taskv1.Task {
		task := reviewOf(id, ready)
		task.NotBefore, task.WaitingFor = timestamppb.New(noon.Add(time.Hour)), "GitHub"
		return task
	}
	stalled := reviewOf("stuck", ready)
	stalled.Stalled = true

	part := happeningPart(t, present{open: []*taskv1.Task{
		asking(t, "runs", "Add a bell", handed), writing,
		reviewOf("later", handed), postponed("later/one"), postponed("later/two"),
		stalled,
		reviewOf("passed", handed), reviewOf("passed/done", taskv1.State_STATE_SUCCEEDED),
		asking(t, "asks", "Paint it", handed), asks,
	}})

	lines := []string{
		`<li><a href="#change-asks">Paint it</a>: waits for you: Choose</li>`,
		`<li><a href="#change-runs">Add a bell</a>: being worked on</li>`,
		`<li><a href="/task?id=later">Reviewing <span class="why">later</span></a>: nothing runs. It waits at Reviewing, postponed: <span class="why">because of GitHub, until <time`,
		`(1 more task waits too)</li>`,
		`<li><a href="/task?id=stuck">Reviewing <span class="why">stuck</span></a>: nothing runs. It waits at Reviewing, held up: <span class="why">because only a server with version 3 of `,
		`<span class="why">passed</span></a>: nothing of it runs, and what it waits for is not known</li>`,
	}
	shows(t, part, lines...)
	at := 0
	for _, line := range lines {
		next := strings.Index(part, line)
		if next < at {
			t.Errorf("want what waits for the owner first, then what runs:\n%s", part)
		}
		at = next
	}
	if strings.Contains(part, "Nothing runs.") || strings.Contains(part, " more</p>") {
		t.Errorf("want something running, and every line:\n%s", part)
	}
}

func TestOnlySevenOpenRequestsHaveALine(t *testing.T) {
	t.Parallel()
	var tasks []*taskv1.Task
	for i := range 9 {
		tasks = append(tasks, reviewOf(fmt.Sprintf("open-%d", i), taskv1.State_STATE_READY))
	}
	part := happeningPart(t, present{open: tasks})
	shows(t, part, "<p>Nothing runs.</p>", "<p>and 2 more</p>")
	if n := strings.Count(part, "<li>"); n != 7 {
		t.Errorf("%d lines, want 7:\n%s", n, part)
	}
}

func TestWhatEndedSaysWhatCameOfIt(t *testing.T) {
	t.Parallel()
	succeeded := taskv1.State_STATE_SUCCEEDED
	change := func(id string, hours time.Duration, value *changev1.Developed) *taskv1.Task {
		return over(developed(t, id, id, value), hours*time.Hour)
	}
	garbled := over(asking(t, "garbled", "garbled", succeeded), 5*time.Hour)
	garbled.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, &changev1.Landing{})}}
	broke := over(reviewOf("broke", taskv1.State_STATE_FAILED), 7*time.Hour)
	broke.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Explanation: "no luck"}}}

	part := happeningPart(t, present{ended: []*taskv1.Task{
		change("landed", 1, &changev1.Developed{End: pulled(1, ""), Landing: &changev1.Landing{Commit: "abc"}}),
		change("left", 2, &changev1.Developed{End: pulled(2, ""), Landing: &changev1.Landing{Reasons: []string{"held"}}}),
		change("stop", 3, &changev1.Developed{End: stopped(changev1.Developed_STOPPED_ROUND_LIMIT)}),
		change("empty", 4, &changev1.Developed{}),
		garbled,
		over(reviewOf("review", succeeded), 6*time.Hour),
		broke,
		over(reviewOf("dropped", taskv1.State_STATE_CANCELLED), 8*time.Hour),
		over(reviewOf("old", succeeded), 24*time.Hour),
	}})

	shows(t, part,
		`<a href="#change-landed">landed</a>: landed</li>`,
		`<a href="#change-left">left</a>: left for a person to land</li>`,
		`<a href="#change-stop">stop</a>: ended without a result: the last round that was allowed still failed the check</li>`,
		`<a href="#change-empty">empty</a>: ended well without a change</li>`,
		`<a href="#change-garbled">garbled</a>: ended well, and what came of it cannot be read</li>`,
		`<span class="why">review</span></a>: ended well without a change</li>`,
		`<span class="why">broke</span></a>: ended without a result, failed: no luck</li>`,
		`<span class="why">dropped</span></a>: ended without a result, cancelled: the reason is not recorded</li>`,
	)
	if strings.Contains(part, "/task?id=old") || strings.Contains(part, "reach back") || strings.Contains(part, "cannot be read, so") {
		t.Errorf("want only the last 24 hours, read whole:\n%s", part)
	}
}

func TestWhatEndedSaysWhenItMayBeIncomplete(t *testing.T) {
	t.Parallel()
	ten := func(oldest time.Duration) []*taskv1.Task {
		var tasks []*taskv1.Task
		for i := range 10 {
			ago := time.Hour
			if i == 9 {
				ago = oldest
			}
			tasks = append(tasks, over(reviewOf(fmt.Sprintf("done-%d", i), taskv1.State_STATE_SUCCEEDED), ago))
		}
		return tasks
	}
	const short, undated = "they may not reach back 24 hours", "When some requests ended cannot be read"
	shows(t, happeningPart(t, present{ended: ten(time.Hour)}), short)
	if part := happeningPart(t, present{ended: ten(25 * time.Hour)}); strings.Contains(part, short) {
		t.Errorf("the ten reach back far enough:\n%s", part)
	}
	// Only the history can say when one that was cancelled while it waited ended.
	cancelled := []*taskv1.Task{reviewOf("dropped", taskv1.State_STATE_CANCELLED)}
	for _, fails := range []bool{false, true} {
		part := happeningPart(t, present{ended: cancelled, failsHistory: fails})
		shows(t, part, undated)
		if strings.Contains(part, "Nothing ended") {
			t.Errorf("want nothing claimed about what ended:\n%s", part)
		}
	}
}

func TestAPartOfWhatHappensThatCannotBeReadSaysSo(t *testing.T) {
	t.Parallel()
	scheduler := present{
		open:  []*taskv1.Task{reviewOf("open", taskv1.State_STATE_READY)},
		ended: []*taskv1.Task{over(reviewOf("done", taskv1.State_STATE_SUCCEEDED), time.Hour)},
	}
	scheduler.failOpen = true
	shows(t, happeningPart(t, scheduler), "Denden cannot read what is open now.", "/task?id=done")
	scheduler.failOpen, scheduler.failEnded = false, true
	shows(t, happeningPart(t, scheduler), "Denden cannot read what ended lately.", "/task?id=open")
}

func TestNothingHappensInOneSentenceEach(t *testing.T) {
	t.Parallel()
	part := happeningPart(t, present{})
	shows(t, part, "<p>Nothing runs.</p>", "<p>Nothing ended in the last 24 hours.</p>")
	if strings.Contains(part, "<li>") || strings.Contains(part, `class="flag"`) {
		t.Errorf("want nothing else:\n%s", part)
	}
}
