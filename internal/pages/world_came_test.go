package pages_test

import (
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
)

// stepOf is a step of the request "job" that returned a value.
func stepOf(t *testing.T, key, contract string, input, value proto.Message) *taskv1.Task {
	t.Helper()
	step := &taskv1.Task{Id: "job/" + key, Contract: contract, State: taskv1.State_STATE_SUCCEEDED, SubmittedAt: timestamppb.New(noon)}
	if input != nil {
		step.Input = packed(t, input)
	}
	if value != nil {
		step.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, value)}}
	}
	return step
}

// unfinishedJob is a request that goes on, with these steps.
func unfinishedJob(t *testing.T, steps ...*taskv1.Task) changing {
	t.Helper()
	root := asking(t, "job", "Ring a bell", taskv1.State_STATE_BLOCKED)
	return changing{unfinished: []*taskv1.Task{root}, tree: append([]*taskv1.Task{root}, steps...)}
}

var anyLink = regexp.MustCompile(`<a href="[^"]*">`)

// toldOf is what the inspector of the map says of a step between its name and
// its state, with the links left without their addresses.
func toldOf(t *testing.T, body, key string) string {
	t.Helper()
	_, said, found := strings.Cut(body, "<h3>job/"+key+"</h3>")
	if !found {
		t.Fatalf("the map has no inspector for %s:\n%s", key, body)
	}
	_, said, _ = strings.Cut(said, "</p>")
	said, _, _ = strings.Cut(said, `<i class="lamp"`)
	said = said[:strings.LastIndex(said, "<p class=")]
	return strings.Join(strings.Fields(anyLink.ReplaceAllString(html.UnescapeString(said), "<a>")), " ")
}

// lines are the paragraphs of what was told.
func lines(said ...string) string { return "<p>" + strings.Join(said, "</p> <p>") + "</p>" }

func givenLine(said string) string { return ` <p class="why">` + said + "</p>" }

func finding(rank reviewv1.Rank, file, problem string) *reviewv1.Finding {
	return &reviewv1.Finding{Rank: rank, File: file, Problem: problem}
}

func TestTheInspectorSaysWhatCameOfEachKindOfStep(t *testing.T) {
	t.Parallel()
	const (
		blocking = reviewv1.Rank_RANK_BLOCKING
		minor    = reviewv1.Rank_RANK_MINOR
		result   = "It has a result, which its task page shows."
		diff     = "diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1 +1,2 @@\n-a\n+b\n+c\n"
	)
	request := &changev1.ChangeRequest{Text: "Ring it\nand more"}
	rules := []*reviewv1.File{{Path: "a.md"}, {Path: "b.md"}, {Path: "c.md"}, {Path: "a.md"}, {Path: "d.md"}}
	material := &reviewv1.Material{Commits: []*reviewv1.Commit{{Message: "Add a bell\n\nWith a rope."}}, Rules: rules}
	five := &reviewv1.Findings{Findings: []*reviewv1.Finding{
		finding(blocking, "bell.go", "It is mute. It was not tried."),
		finding(reviewv1.Rank_RANK_SHOULD_FIX, "", "The rope is short."),
		finding(reviewv1.Rank_RANK_UNSPECIFIED, "tower.go", "It leans."),
		finding(minor, "a.go", "Four."), finding(minor, "a.go", "Five."),
	}}
	first, second := strings.Repeat("a", 150)+".", strings.Repeat("B", 150)+"."
	endless := strings.Repeat("ding ", 100) + "end."
	cases := []struct {
		key, contract string
		input, value  proto.Message
		want          string
	}{
		{"write", develop.WriteChange.Name,
			&changev1.WriteChangeRequest{Request: request, Lessons: []*changev1.GivenLesson{{Ref: &knowledgev1.Ref{Item: "lessons/x", Version: 1}}}},
			&changev1.Patch{Title: "Ring the bell", Explanation: "The bell was mute. It now rings. A third one.", Diff: diff},
			lines("Ring the bell", "The bell was mute. It now rings.", "1 file, 2 lines added and 1 taken out.") +
				givenLine("Given the request: Ring it · Documents: <a>lessons/x</a>")},
		{"fix", develop.FixChange.Name,
			&changev1.FixChangeRequest{Patch: &changev1.Patch{Request: request}, Findings: five.Findings[:1]},
			&changev1.Patch{},
			lines(result) + givenLine("Given the finding: It is mute. It was not tried.")},
		{"repair", develop.FixChange.Name,
			&changev1.FixChangeRequest{Patch: &changev1.Patch{Request: request}, Findings: five.Findings}, &changev1.Patch{},
			lines(result) + givenLine("Given 5 findings, the first: It is mute. It was not tried.")},
		{"both", "denden.review.v1.ReviewService.CombineFindings",
			&reviewv1.CombineFindingsRequest{
				Defects:         &reviewv1.Findings{Findings: five.Findings[:2]},
				Simplifications: &reviewv1.Findings{Findings: five.Findings[3:4]},
			}, &reviewv1.Findings{},
			lines("Nothing was found.") + givenLine("Given 3 findings, the first: It is mute. It was not tried.")},
		{"long", develop.WriteChange.Name, nil, &changev1.Patch{Explanation: first + " " + second}, lines(first)},
		{"endless", develop.WriteChange.Name, nil, &changev1.Patch{Explanation: endless},
			lines(strings.TrimSpace(strings.Repeat("ding ", 64)) + "…")},
		{"update", "denden.change.v1.ChangeService.UpdateChange",
			&changev1.UpdateChangeRequest{Patch: &changev1.Patch{Request: request}}, &changev1.Patch{Title: "Not told"},
			lines(result) + givenLine("Given the request: Ring it")},
		{"review", "denden.review.v1.ReviewService.FindDefects", &reviewv1.FindDefectsRequest{Material: material}, five,
			lines("Blocking, bell.go: It is mute.", "Should fix: The rope is short.", "Unknown rank, tower.go: It leans.",
				"And 2 more, 5 findings in all.") + givenLine("Given the commit: Add a bell · Documents: a.md, b.md, c.md and 1 more")},
		{"two", "denden.review.v1.ReviewService.CombineFindings", nil, &reviewv1.Findings{Findings: five.Findings[:2]},
			lines("2 findings:", "Blocking, bell.go: It is mute.", "Should fix: The rope is short.")},
		{"none", "denden.review.v1.ReviewService.FindDefects", nil, &reviewv1.Findings{}, lines("Nothing was found.")},
		{"rule", "denden.review.v1.ReviewService.FindProjectDefects", nil,
			&reviewv1.ProjectReport{Verdict: reviewv1.Verdict_VERDICT_FAIL, Evidence: "It rings twice. Always.",
				Defects: &reviewv1.Findings{Findings: five.Findings[:3]}},
			lines("The rule is broken: It rings twice.", "Blocking, bell.go: It is mute.", "Should fix: The rope is short.",
				"And 1 more, 3 findings in all.")},
		{"norule", "denden.review.v1.ReviewService.FindProjectDefects", nil, &reviewv1.ProjectReport{}, lines(result)},
		{"passed", "denden.change.v1.ChangeService.CheckChange", nil,
			&changev1.Checked{Result: changev1.Checked_RESULT_PASSED}, lines("GitHub's check passed.")},
		{"failed", "denden.change.v1.ChangeService.CheckChange", nil,
			&changev1.Checked{Result: changev1.Checked_RESULT_FAILED, Log: "--- FAIL: TestBell (0.00s)\n    bell_test.go:3: no\n"},
			lines("GitHub's check failed.", "First: TestBell in bell_test.go, line 3.")},
		{"unchecked", "denden.change.v1.ChangeService.CheckChange", nil, &changev1.Checked{}, lines(result)},
		{"ordinary", "denden.change.v1.ChangeService.AssessChange", nil, &changev1.Assessment{Ordinary: true},
			lines("Ordinary: a rule may approve it.")},
		{"guarded", "denden.change.v1.ChangeService.AssessChange", nil,
			&changev1.Assessment{Reasons: []string{"it changes main.go.", "it is long"}},
			lines("Not ordinary: it changes main.go (and 1 more reason).")},
		{"judged", "denden.change.v1.ChangeService.JudgeChange", nil,
			&changev1.Judgment{Answer: changev1.Judgment_ANSWER_YES, Reason: "It is small. Very."},
			lines("Yes, it may land: It is small.")},
		{"unjudged", "denden.change.v1.ChangeService.JudgeChange", nil, &changev1.Judgment{}, lines(result)},
		{"chose", "denden.planning.v1.PlanningService.ChooseNext", nil,
			&planningv1.Choice{Pick: &planningv1.Pick{Reason: "The plan says so."}, Change: &proposalv1.Step{Title: "Ring at noon"}},
			lines("Chose “Ring at noon”: The plan says so.")},
		{"picked", "denden.planning.v1.PlanningService.PickNext",
			&planningv1.PickNextRequest{Project: &proposalv1.Project{Documents: []*proposalv1.Document{{Path: "docs/plan.md"}}}},
			&planningv1.Pick{Piece: &planningv1.Piece{Aim: "Ring at noon. Later, more."}, Reason: "It is due"},
			lines("Picked “Ring at noon”: It is due.") + givenLine("Documents: docs/plan.md")},
		{"idle", "denden.planning.v1.PlanningService.PickNext", nil, &planningv1.Pick{Reason: "All is done!"},
			lines("Nothing to do now: All is done!")},
		{"unchosen", "denden.planning.v1.PlanningService.ChooseNext", nil, &planningv1.Choice{}, lines(result)},
		{"answer", "denden.decision.v1.DecisionService.Decide",
			&decisionv1.DecideRequest{Brief: &decisionv1.Brief{Title: "Ring?"}}, &decisionv1.Response{Choice: "yes"},
			lines("It was answered with yes.") + givenLine("Given the question: Ring?")},
		{"approval", "denden.decision.v1.DecisionService.Approve", nil,
			&decisionv1.Approval{Response: &decisionv1.Response{Choice: "no"}}, lines("It was answered with no.")},
		{"landed", "denden.change.v1.ChangeService.LandChange", nil, &changev1.Landing{Commit: "0123456789abcdef"},
			lines("Landed as 0123456789ab.")},
		{"left", "denden.change.v1.ChangeService.LandChange", nil, &changev1.Landing{Reasons: []string{"a test is gone"}},
			lines("Left for a person to land: a test is gone.")},
		{"wished", "denden.proposal.v1.ProposalService.DraftProposal", &proposalv1.ProposeRequest{Wish: "<b>Sing</b>"},
			&proposalv1.Parts{}, lines(result) + givenLine("Given the request: <b>Sing</b>")},
		{"empty", "denden.testing.v1.WritingService.Draft", nil, nil, ""},
	}
	var steps []*taskv1.Task
	for _, c := range cases {
		steps = append(steps, stepOf(t, c.key, c.contract, c.input, c.value))
	}
	unknown := stepOf(t, "unknown", "denden.nope.v1.Service.Do", nil, nil)
	unknown.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: &anypb.Any{TypeUrl: "type.googleapis.com/denden.nope.v1.Thing"}}}
	handed := stepOf(t, "handed", develop.WriteChange.Name, nil, &changev1.Patch{Title: "Another's"})
	handed.HandedOffTo = "job/write"
	broken := stepOf(t, "broken", develop.WriteChange.Name, &changev1.WriteChangeRequest{Request: request}, nil)
	broken.State, broken.Outcome = taskv1.State_STATE_FAILED, failedFor("job/broken", taskv1.Reason_REASON_NOT_POSSIBLE, "").Outcome

	answer, _ := open(unfinishedJob(t, append(steps, unknown, handed, broken)...), "/world")
	if answer.Code != http.StatusOK {
		t.Fatalf("the map = %d %s", answer.Code, answer.Body)
	}
	body := answer.Body.String()
	for _, c := range cases {
		if got := toldOf(t, body, c.key); got != c.want {
			t.Errorf("of %s the inspector says\n%q, want\n%q", c.key, got, c.want)
		}
	}
	for key, want := range map[string]string{"unknown": lines(result), "handed": "", "broken": ""} {
		if got := toldOf(t, body, key); got != want {
			t.Errorf("of %s the inspector says %q, want %q", key, got, want)
		}
	}
}

func TestAReaderIsToldNoTextOfAStep(t *testing.T) {
	t.Parallel()
	read := func(login string) string {
		// Made anew each time, because what is kept from a reader is taken out in place.
		tasks := unfinishedJob(t,
			stepOf(t, "write", develop.WriteChange.Name, &changev1.WriteChangeRequest{Request: &changev1.ChangeRequest{Text: "secret request"}},
				&changev1.Patch{Title: "secret title", Explanation: "secret reasons.", Diff: "diff --git a/secret b/secret\n"}),
			stepOf(t, "review", "denden.review.v1.ReviewService.CombineFindings", nil,
				&reviewv1.Findings{Findings: []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "secret.go", "secret problem.")}}),
			stepOf(t, "check", "denden.change.v1.ChangeService.CheckChange", nil,
				&changev1.Checked{Result: changev1.Checked_RESULT_FAILED, Log: "--- FAIL: TestSecret (0.00s)\n"}),
		)
		api := around(tasks)
		api.Tasks = authority.ReadTasks{TaskServiceClient: tasks}
		handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/world", http.NoBody), httptest.NewRecorder()
		request.Header.Set("Tailscale-User-Login", login)
		handler.ServeHTTP(answer, request)
		if answer.Code != http.StatusOK {
			t.Fatalf("the map = %d %s", answer.Code, answer.Body)
		}
		return answer.Body.String()
	}
	if got := toldOf(t, read("ann"), "write"); !strings.Contains(got, "secret title") {
		t.Errorf("who may act is not told the title: %q", got)
	}
	body := read("eve")
	for key, want := range map[string]string{
		"write":  lines("…", "…") + givenLine("Given the request: …"),
		"review": lines("1 finding:", "Blocking, …: …"),
		"check":  lines("GitHub's check failed."),
	} {
		if got := toldOf(t, body, key); got != want {
			t.Errorf("of %s a reader is told %q, want %q", key, got, want)
		}
	}
}
