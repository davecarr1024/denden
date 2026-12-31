//go:build integration

package pages_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// landedInTwoRounds serves the world with one request that has just landed.
func landedInTwoRounds(t *testing.T) watched {
	t.Helper()
	at := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(noon.Add(d)) }
	succeeded := func(id, contract, by string, ended time.Duration) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: contract, State: taskv1.State_STATE_SUCCEEDED, SubmittedAt: at(-time.Hour),
			Attempts: []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, Worker: by,
				StartedAt: at(ended - time.Second), EndedAt: at(ended)}}}
	}
	end := &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packedEnding(t, &changev1.Developed{
		Rounds: 2, End: &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 7}},
		Landing: &changev1.Landing{Commit: "0123456789abcdef"},
	})}}
	root := succeeded("job", develop.DevelopChange.Name, "w", -50*time.Minute)
	root.HandedOffTo, root.Outcome = "job/next", end
	root.Attempts[0].State = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	ask := succeeded("job/ask", decision.Decide.Name, decision.Decider, -time.Minute)
	ask.Human = true
	ask.CompleteInput = packedEnding(t, &decisionv1.DecideRequest{Brief: &decisionv1.Brief{Options: []*decisionv1.Option{{Key: "yes", Label: "yes"}}}})
	ask.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packedEnding(t, &decisionv1.Response{Choice: "yes"})}}
	next := succeeded("job/next", develop.NextStep.Name, "w", -time.Second)
	next.Outcome = end
	tasks := []*taskv1.Task{root, succeeded("job/write", develop.WriteChange.Name, "w", -2*time.Minute), ask, next}
	log := (&servertest.Logs{}).Logger()
	server := httptest.NewServer(pages.Handler(around(changing{ended: tasks[:1], tree: tasks}), "denden", "", log))
	t.Cleanup(server.Close)
	return watch(t, server.URL+"/world")
}

// followsTheStory opens the first task, reads how the request went, and goes by a
// line to its task.
func followsTheStory(w watched, press func(browser.Point)) {
	w.t.Helper()
	w.Wait(`document.querySelectorAll(".point.placed").length === 4 && ` + rested)
	press(w.Middle(`[data-task="job"] .shape`))
	w.Wait(inspectorShown + ` && ` + rested)
	w.inspects("It landed as commit 0123456.", "You said: yes", "1 step that only plans or hands on is left out.")
	w.Wait(`document.querySelectorAll("#inspect .story li").length === 3 &&
		document.querySelector('[data-task="job/ask"] strong').textContent === "You said: yes"`)

	const line = `#inspect .story a[href="#job/write"]`
	browser.Eval[bool](w.Tab, `(document.querySelector('`+line+`').scrollIntoView({block: "center"}), true)`)
	press(w.Middle(line))
	w.Wait(`!!document.querySelector('.point.chosen[data-task="job/write"]') && !document.querySelector("#inspect .story")`)
	w.Wait(rested + ` && (() => { const b = document.querySelector('[data-task="job/write"] .shape').getBoundingClientRect();
		return !!document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2)?.closest('[data-task="job/write"]') })()`)
}

func TestAMouseFollowsTheStoryOfARequest(t *testing.T) {
	t.Parallel()
	w := landedInTwoRounds(t)
	w.Resize(1440, 900)
	followsTheStory(w, w.Click)
}

func TestAFingerFollowsTheStoryOfARequest(t *testing.T) {
	t.Parallel()
	w := landedInTwoRounds(t)
	w.Phone(360, 640)
	followsTheStory(w, w.Tap)
}
