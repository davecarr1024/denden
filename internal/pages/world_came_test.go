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
			&changev1.FixChangeRequest{Patch: &changev1.Patch{Request: request, Diff: diff}, Findings: five.Findings[:1]},
			&changev1.Patch{Diff: diff},
			lines("For 1 finding: It is mute.", "It changed nothing.")},
		{"repair", develop.FixChange.Name,
			&changev1.FixChangeRequest{Patch: &changev1.Patch{Request: request, Diff: diff}, Findings: five.Findings},
			&changev1.Patch{Diff: diff},
			lines("For 5 findings, the first: It is mute.", "It changed nothing.")},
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

// changing1 is the part of a difference that changes a line of a file.
func changing1(file, line string) string {
	return "diff --git a/" + file + " b/" + file + "\nindex 1111111..2222222 100644\n--- a/" + file +
		"\n+++ b/" + file + "\n@@ -1 +1 @@\n-a\n+" + line + "\n"
}

// damaged is a value of the type of a message that cannot be read.
func damaged(t *testing.T, message proto.Message) *anypb.Any {
	t.Helper()
	value := packed(t, message)
	value.Value = []byte{0xff}
	return value
}

// checkSteps compares what the inspector says of each step of one request.
func checkSteps(t *testing.T, want map[string]string, steps ...*taskv1.Task) {
	t.Helper()
	answer, _ := open(unfinishedJob(t, steps...), "/world")
	if answer.Code != http.StatusOK {
		t.Fatalf("the map = %d %s", answer.Code, answer.Body)
	}
	for key, said := range want {
		if got := toldOf(t, answer.Body.String(), key); got != said {
			t.Errorf("of %s the inspector says\n%q, want\n%q", key, got, said)
		}
	}
}

func TestTheInspectorSaysWhatARepairDid(t *testing.T) {
	t.Parallel()
	const (
		result     = "It has a result, which its task page shows."
		uncompared = "What it changed could not be compared."
	)
	patch := func(parts ...string) *changev1.Patch {
		return &changev1.Patch{Title: "Not told", Explanation: "Nor this.", Diff: strings.Join(parts, "")}
	}
	a, b := changing1("a.go", "x"), changing1("b.go", "x")
	mute := []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "a.go", "It is mute.")}
	failed := &changev1.Checked{Result: changev1.Checked_RESULT_FAILED, Log: "--- FAIL: TestBell (0.00s)\n    bell_test.go:3: no\n"}
	repair := func(key string, in *changev1.FixChangeRequest, out *changev1.Patch) *taskv1.Task {
		return stepOf(t, key, develop.FixChange.Name, in, out)
	}
	badInput := repair("input", nil, patch(a))
	badInput.Input = damaged(t, &changev1.FixChangeRequest{})
	badValue := repair("value", &changev1.FixChangeRequest{Patch: patch(a)}, patch(a))
	badValue.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: damaged(t, &changev1.Patch{})}}
	// The verdict that is made for a conflict with main, without GitHub.
	conflict := &changev1.Checked{Result: changev1.Checked_RESULT_FAILED,
		Log: "Main changed the same lines as this change, in a.go. Keep both changes, and remove every conflict marker."}
	checkSteps(t, map[string]string{
		"conflict": lines("It was for a conflict with main.", "It changed a.go."),
		"nodiffs":  lines("For 1 finding: It is mute.", uncompared),
		"check": lines("It was for GitHub's failed check.", "First: TestBell in bell_test.go, line 3.", "It changed a.go, b.go.") +
			givenLine("Given the finding: It is mute."),
		"many":    lines("It changed a.go, b.go, c.go and 2 more."),
		"same":    lines("It changed nothing."),
		"gone":    lines(uncompared),
		"unread":  lines(uncompared),
		"reason":  lines("For 1 finding: It is mute.", uncompared),
		"nopatch": lines("For 1 finding: It is mute.", uncompared),
		"input":   lines(result),
		"value":   lines(result),
	},
		repair("check", &changev1.FixChangeRequest{Patch: patch(a), Checked: failed, Findings: mute}, patch(changing1("a.go", "y"), b)),
		repair("many", &changev1.FixChangeRequest{Patch: patch(a, b, changing1("c.go", "x"), changing1("d.go", "x"), changing1("e.go", "x"))},
			patch(changing1("d.go", "y"), changing1("c.go", "y"), changing1("b.go", "y"), changing1("a.go", "y"))),
		// The order of the files is no change.
		repair("same", &changev1.FixChangeRequest{Patch: patch(a, b)}, patch(b, a)),
		// A difference that was given and none returned shows no file as changed.
		repair("gone", &changev1.FixChangeRequest{Patch: patch(a, b)}, patch()),
		repair("unread", &changev1.FixChangeRequest{Patch: patch(a)}, patch("not a difference")),
		repair("reason", &changev1.FixChangeRequest{Patch: patch("not a difference"), Findings: mute}, patch(a)),
		repair("nopatch", &changev1.FixChangeRequest{Findings: mute}, patch(a)),
		badInput, badValue,
		repair("conflict", &changev1.FixChangeRequest{Patch: patch(changing1("a.go", "<<<<<<< main")), Checked: conflict}, patch(a)),
		// Two patches without a difference show nothing about the files.
		repair("nodiffs", &changev1.FixChangeRequest{Patch: patch(), Findings: mute}, patch()),
	)
}

func TestTheInspectorSaysWhatPublishingAndPreparingCameTo(t *testing.T) {
	t.Parallel()
	const (
		result  = "It has a result, which its task page shows."
		update  = "denden.change.v1.ChangeService.UpdateChange"
		publish = "denden.change.v1.ChangeService.PublishChange"
		prepare = "denden.review.v1.ReviewService.PrepareReview"
		read    = "denden.review.v1.InvariantService.ReadInvariant"
		commit  = "0123456789abcdef0123456789abcdef01234567"
		brought = "It was brought up to 0123456789ab on main."
		same    = "The added and removed lines are the same after it."
		differs = "The added and removed lines differ after it."
		unknown = "What it changed could not be compared."
	)
	on := func(diff string) *changev1.Patch {
		return &changev1.Patch{Request: &changev1.ChangeRequest{Repository: &changev1.Repository{Commit: commit}}, Diff: diff}
	}
	before := &changev1.UpdateChangeRequest{Patch: &changev1.Patch{Diff: changing1("a.go", "x")}}
	// Only what moves with the commit differs.
	moved := strings.NewReplacer("1111111", "3333333", "@@ -1 +1 @@\n", "@@ -9,2 +9,2 @@\n around\n").Replace(changing1("a.go", "x"))
	// The same lines, in a file whose mode the change also set before.
	moded := &changev1.UpdateChangeRequest{Patch: &changev1.Patch{
		Diff: strings.Replace(changing1("a.go", "x"), "index ", "old mode 100644\nnew mode 100755\nindex ", 1)}}
	// A hunk that has fewer lines than it declares, and one that has more.
	short := strings.Replace(changing1("a.go", "x"), "@@ -1 +1 @@", "@@ -1,2 +1,2 @@", 1) + changing1("b.go", "x")
	long := changing1("a.go", "x") + "+y\n"
	two := &changev1.UpdateChangeRequest{Patch: &changev1.Patch{Diff: changing1("a.go", "x") + changing1("b.go", "x")}}
	// The new line now ends without a newline, so the file ends otherwise.
	unended := changing1("a.go", "x") + "\\ No newline at end of file\n"
	head := &changev1.Head{Repository: &changev1.Repository{Commit: commit}}
	material := &reviewv1.Material{Files: []*reviewv1.File{{Path: "a.go"}, {Path: "b.go"}}, Unshown: []string{"c.go"}}
	rule := &reviewv1.ReadInvariantRequest{Ref: &knowledgev1.Ref{Item: "rules/bell", Version: 1}}
	badHead := stepOf(t, "damaged", publish, nil, head)
	badHead.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: damaged(t, &changev1.Head{})}}
	// A damaged input leaves the commit, which the value gives.
	badUpdate := stepOf(t, "badinput", update, nil, on(moved))
	badUpdate.Input = damaged(t, &changev1.UpdateChangeRequest{})
	checkSteps(t, map[string]string{
		"badinput":  lines(brought, unknown),
		"same":      lines(brought, same),
		"differs":   lines(brought, differs),
		"unread":    lines(brought, unknown),
		"gone":      lines(brought, unknown),
		"nocommit":  lines(result),
		"published": lines("It published 0123456789ab for GitHub's check."),
		"nohead":    lines(result),
		"damaged":   lines(result),
		"reordered": lines(brought, same),
		"unended":   lines(brought, differs),
		"moded":     lines(brought, same, "What it does to a file besides them differs, such as its mode."),
		"short":     lines(brought, unknown),
		"long":      lines(brought, unknown),
		"prepared":  lines("It holds 3 changed files ready for review, 1 of them not in full."),
		"whole":     lines("It holds 1 changed file ready for review."),
		"empty":     lines(result),
		"rule":      lines("It holds the rule rules/bell ready.") + givenLine("Documents: <a>rules/bell</a>"),
		"norule":    lines(result),
	},
		stepOf(t, "same", update, before, on(moved)),
		stepOf(t, "differs", update, before, on(changing1("a.go", "y"))),
		stepOf(t, "unread", update, &changev1.UpdateChangeRequest{}, on(moved)),
		stepOf(t, "gone", update, before, on("")),
		stepOf(t, "nocommit", update, before, &changev1.Patch{}),
		stepOf(t, "published", publish, nil, head),
		stepOf(t, "nohead", publish, nil, &changev1.Head{}),
		badHead, badUpdate,
		stepOf(t, "reordered", update, two, on(changing1("b.go", "x")+changing1("a.go", "x"))),
		stepOf(t, "unended", update, before, on(unended)),
		stepOf(t, "moded", update, moded, on(moved)),
		stepOf(t, "short", update, before, on(short)),
		stepOf(t, "long", update, before, on(long)),
		stepOf(t, "prepared", prepare, nil, material),
		stepOf(t, "whole", prepare, nil, &reviewv1.Material{Files: []*reviewv1.File{{Path: "a.go"}}}),
		stepOf(t, "empty", prepare, nil, &reviewv1.Material{}),
		stepOf(t, "rule", read, rule, &reviewv1.ProjectInvariant{Statement: "A bell rings."}),
		stepOf(t, "norule", read, nil, &reviewv1.ProjectInvariant{Statement: "A bell rings."}),
	)
}

func TestTheInspectorSaysWhatTheLastStepOfAHandoffCameTo(t *testing.T) {
	t.Parallel()
	const review = "denden.review.v1.ReviewService.ReviewChange"
	found := &reviewv1.Findings{}
	handing := func(key, to string) *taskv1.Task {
		step := stepOf(t, key, review, nil, found)
		step.HandedOffTo = "job/" + to
		return step
	}
	checkSteps(t, map[string]string{
		"one":      lines("Nothing was found."),
		"one/mid":  lines("Nothing was found."),
		"unread":   "",
		"itself":   "",
		"unworded": "",
	},
		handing("one", "one/mid"), handing("one/mid", "one/mid/last"), stepOf(t, "one/mid/last", review, nil, found),
		handing("unread", "unread/gone"),
		handing("itself", "itself"),
		handing("unworded", "unworded/last"), stepOf(t, "unworded/last", review, nil, &changev1.Patch{}),
	)
	failed := stepOf(t, "failed/last", review, nil, nil)
	failed.State = taskv1.State_STATE_FAILED
	checkSteps(t, map[string]string{"failed": ""}, handing("failed", "failed/last"), failed)
}

func TestAReaderIsToldNoFileThatARepairChanged(t *testing.T) {
	t.Parallel()
	request := &changev1.ChangeRequest{Repository: &changev1.Repository{Commit: strings.Repeat("0123456789", 4)}}
	before := &changev1.Patch{Request: request, Diff: changing1("secret.go", "x")}
	after := &changev1.Patch{Request: request, Diff: changing1("secret.go", "y")}
	tasks := unfinishedJob(t,
		stepOf(t, "fix", develop.FixChange.Name, &changev1.FixChangeRequest{Patch: before,
			Findings: []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "secret.go", "secret problem.")}}, after),
		stepOf(t, "update", "denden.change.v1.ChangeService.UpdateChange", &changev1.UpdateChangeRequest{Patch: before}, after),
		// A reader cannot be told whether GitHub or a conflict with main failed it.
		stepOf(t, "failed", develop.FixChange.Name, &changev1.FixChangeRequest{Patch: before,
			Checked: &changev1.Checked{Result: changev1.Checked_RESULT_FAILED, Log: "secret log"}}, after),
	)
	api := around(tasks)
	api.Tasks = authority.ReadTasks{TaskServiceClient: tasks}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	get, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/world", http.NoBody), httptest.NewRecorder()
	get.Header.Set("Tailscale-User-Login", "eve")
	handler.ServeHTTP(answer, get)
	for key, want := range map[string]string{
		"fix":    lines("For 1 finding: …", "What it changed could not be compared."),
		"update": lines("It was brought up to 012345678901 on main.", "What it changed could not be compared."),
		"failed": lines("The head before it did not pass.", "What it changed could not be compared."),
	} {
		if got := toldOf(t, answer.Body.String(), key); got != want {
			t.Errorf("of %s a reader is told %q, want %q", key, got, want)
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
