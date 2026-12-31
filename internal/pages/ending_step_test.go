package pages_test

import (
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	reviewing "github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/upkeep"
)

// alignment is what a look at the design returned.
func alignment(answers ...*upkeepv1.Answer) *upkeepv1.Alignment {
	return &upkeepv1.Alignment{Answers: answers}
}

func TestARequestOfOneStepIsToldWhatCameOfIt(t *testing.T) {
	t.Parallel()
	const unnamed = "It succeeded. It has a result, which its task page shows."
	holds := &upkeepv1.Answer{Verdict: upkeepv1.Answer_VERDICT_HOLDS}
	untold := &upkeepv1.Answer{Verdict: upkeepv1.Answer_VERDICT_CANNOT_TELL}
	missing := &upkeepv1.Answer{Verdict: upkeepv1.Answer_VERDICT_ONLY_MISSING, Evidence: "The bell is not told of. Nor the rope."}
	broken := &upkeepv1.Answer{Verdict: upkeepv1.Answer_VERDICT_BREAKS_THE_IDEA, Evidence: "It leans."}
	two := &reviewv1.Findings{Findings: []*reviewv1.Finding{
		finding(reviewv1.Rank_RANK_BLOCKING, "bell.go", "It is mute."),
		finding(reviewv1.Rank_RANK_SHOULD_FIX, "", "The rope is short"),
	}}
	for name, test := range map[string]struct {
		contract string
		value    proto.Message
		want     string
	}{
		"picked": {"denden.planning.v1.PlanningService.PickNext",
			&planningv1.Pick{Piece: &planningv1.Piece{Aim: "Ring at noon. Later."}, Reason: "It is due"},
			"Picked “Ring at noon”: It is due."},
		"chosen": {"denden.planning.v1.PlanningService.ChooseNext",
			&planningv1.Choice{Pick: &planningv1.Pick{Reason: "The plan says so."}, Change: &proposalv1.Step{Title: "Ring at noon"}},
			"Chose “Ring at noon”: The plan says so."},
		"findings": {reviewing.ReviewChange.Name, two,
			"2 findings: Blocking, bell.go: It is mute. Should fix: The rope is short."},
		"a rule": {"denden.review.v1.ReviewService.FindProjectDefects",
			&reviewv1.ProjectReport{Verdict: reviewv1.Verdict_VERDICT_PASS, Evidence: "It rings once."},
			"The rule holds: It rings once."},
		"assessed": {"denden.change.v1.ChangeService.AssessChange", &changev1.Assessment{Ordinary: true},
			"Ordinary: a rule may approve it."},
		"judged": {"denden.change.v1.ChangeService.JudgeChange",
			&changev1.Judgment{Answer: changev1.Judgment_ANSWER_YES, Reason: "It is small."},
			"Yes, it may land: It is small."},
		"checked": {"denden.change.v1.ChangeService.CheckChange",
			&changev1.Checked{Result: changev1.Checked_RESULT_FAILED, Log: "--- FAIL: TestBell (0.00s)\n    bell_test.go:3: no\n"},
			"GitHub's check failed. First: TestBell in bell_test.go, line 3."},
		"written": {develop.WriteChange.Name, &changev1.Patch{Title: "Ring the bell", Explanation: "It was mute."},
			"Ring the bell. It was mute."},
		"two found":   {upkeep.ReviewAlignment.Name, alignment(holds, missing, broken), "2 findings, the first: The bell is not told of."},
		"one found":   {upkeep.ReviewAlignment.Name, alignment(broken, untold), "1 finding: It leans."},
		"none found":  {upkeep.ReviewAlignment.Name, alignment(holds), "It found nothing."},
		"some untold": {upkeep.ReviewAlignment.Name, alignment(holds, untold), "It found nothing, and could not tell for 1 of 2 questions."},
		"no words":    {"denden.proposal.v1.ProposalService.DraftProposal", &proposalv1.Parts{}, unnamed},
	} {
		task := returned(t, test.value)
		task.Contract = test.contract
		if got := saidOfTheEnd([]*taskv1.Task{task}); got != test.want {
			t.Errorf("%s: the page says %q, want %q", name, got, test.want)
		}
	}

	unknown := returned(t, &proposalv1.Parts{})
	unknown.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: &anypb.Any{TypeUrl: "type.googleapis.com/denden.nope.v1.Thing"}}}
	if got := saidOfTheEnd([]*taskv1.Task{unknown}); got != unnamed {
		t.Errorf("of an unknown type the page says %q, want %q", got, unnamed)
	}
	damaged := returned(t, &proposalv1.Parts{})
	damaged.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: &anypb.Any{
		TypeUrl: "type.googleapis.com/denden.upkeep.v1.Alignment", Value: []byte{0xff}}}}
	if got, want := saidOfTheEnd([]*taskv1.Task{damaged}), "It succeeded. What came of it is not known."; got != want {
		t.Errorf("of a damaged value the page says %q, want %q", got, want)
	}
}

func TestAReaderIsToldNoTextOfWhatCameOfARequest(t *testing.T) {
	t.Parallel()
	task := returned(t, alignment(&upkeepv1.Answer{Verdict: upkeepv1.Answer_VERDICT_BREAKS_THE_IDEA, Evidence: "secret evidence."}))
	task.Contract = upkeep.ReviewAlignment.Name
	tasks := changing{tree: []*taskv1.Task{task}}
	api := around(tasks)
	api.Tasks = authority.ReadTasks{TaskServiceClient: tasks}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/task?id=job", http.NoBody), httptest.NewRecorder()
	request.Header.Set("Tailscale-User-Login", "eve")
	handler.ServeHTTP(answer, request)
	body := html.UnescapeString(answer.Body.String())
	if answer.Code != http.StatusOK || !strings.Contains(body, `<p class="result">1 finding: …</p>`) || strings.Contains(body, "secret") {
		t.Errorf("a reader is told = %d %s", answer.Code, body)
	}
}
