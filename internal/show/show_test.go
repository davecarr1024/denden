package show_test

import (
	"testing"

	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/show"
)

func TestAStateSaysWhatATaskWaitsFor(t *testing.T) {
	t.Parallel()
	ready, blocked := taskv1.State_STATE_READY, taskv1.State_STATE_BLOCKED
	for want, given := range map[string]*taskv1.Task{
		"ready":                      {State: ready},
		"waiting for a person":       {State: ready, Human: true},
		"waiting for a limit":        {State: ready, WaitingFor: "a limit"},
		"waiting for budget":         {State: ready, UnaffordableMicrodollars: 5},
		"blocked":                    {State: blocked},
		"waiting for another server": {State: ready, Human: true, Stalled: true},
		"handed off":                 {State: taskv1.State_STATE_HANDED_OFF},
	} {
		if got := show.State(given); got != want {
			t.Errorf("{%v} is %q, want %q", given, got, want)
		}
	}
}

// The effects of a contract can differ between its versions.
func TestAnEffectIsClaimedOnlyForAKnownVersion(t *testing.T) {
	t.Parallel()
	for version, want := range map[int32]bool{0: false, 1: true, 2: false} {
		given := &taskv1.Task{Contract: "denden.drift.v1.DriftService.CheckDrift", ContractVersion: version}
		if spend, store := show.MaySpend(given), show.MayStore(given); spend != want || store != want {
			t.Errorf("version %d may spend: %t, may store: %t, want %t", version, spend, store, want)
		}
	}
}

// Workers say what is shown here, so it is kept short and on one line.
func TestAnAttemptSaysWhatDidTheWork(t *testing.T) {
	t.Parallel()
	for want, build := range map[string]string{
		"-":                     "",
		"not known":             "unknown",
		"0123456789ab":          "0123456789abcdef0123456789abcdef01234567",
		"0123456789ab-modified": "0123456789abcdef0123456789abcdef01234567-modified",
		"a b":                   "a\nb",
	} {
		if got := show.Commit(&taskv1.Attempt{Build: build}); got != want {
			t.Errorf("the commit %q is shown as %q, want %q", build, got, want)
		}
	}
	for want, models := range map[string][]string{
		"-":    nil,
		"a, b": {"a", "b"},
	} {
		if got := show.Models(&taskv1.Attempt{Models: models}); got != want {
			t.Errorf("%q is shown as %q, want %q", models, got, want)
		}
	}
}

func TestAnAmountIsExact(t *testing.T) {
	t.Parallel()
	for micro, want := range map[int64]string{0: "$0.0000", 1_250_000: "$1.2500", 101: "$0.000101", 9_007_199_254_740_993: "$9007199254.740993"} {
		if got := show.Dollars(micro); got != want {
			t.Errorf("%d is %s, want %s", micro, got, want)
		}
	}
}

// A terminal shows all that a person needs to decide, and the keys to answer with.
func TestABriefCanBeReadAtATerminal(t *testing.T) {
	t.Parallel()
	brief := &decisionv1.Brief{
		Title: "Ringing", Summary: "Your phone rings.", Reply: "It is quiet at night.",
		Facts:    []*decisionv1.Fact{{Label: "Risk", Value: "Low"}},
		Sections: []*decisionv1.Section{{Heading: "Why", Text: "You wait.", Details: []*decisionv1.Detail{{Title: "One", Text: "First."}}}},
		Stages:   []*decisionv1.Stage{{Label: "It waits"}, {Label: "It\x1b[2Krings", New: true}},
		Links: []*decisionv1.Link{
			{Label: "Plan", Target: &decisionv1.Link_Url{Url: "https://a.example"}}, {Label: "Work", Target: &decisionv1.Link_Task{Task: "a"}},
			{Label: "Known", Target: &decisionv1.Link_Item{Item: &knowledgev1.Ref{Item: "facts/rail", Version: 2}}},
		},
		Options: []*decisionv1.Option{{Key: "yes", Label: "Build it"}},
	}
	want := "Ringing\n\nYour phone rings.\n\nIt is quiet at night.\n\nRisk: Low\n\nstage 1: It waits\n\nstage 2: It�[2Krings (new)\n\nWhy: You wait.\n\n- One\nFirst.\n\nPlan: https://a.example\n\nWork: a\n\nKnown: facts/rail, version 2\n\nchoice \"yes\": Build it"
	value, err := anypb.New(&decisionv1.DecideRequest{Brief: brief})
	if err != nil {
		t.Fatal(err)
	}
	if got := show.Value(value); got != want {
		t.Errorf("got %q", got)
	}
	if value, err = anypb.New(&decisionv1.ApproveRequest{Brief: brief}); err != nil {
		t.Fatal(err)
	}
	if got := show.Value(value); got != want+"\n\nOnly the owner can say yes, on the page of this decision." {
		t.Errorf("got %q", got)
	}
}

func TestTokensKeepWhatIsNotKnownApartFromNothing(t *testing.T) {
	t.Parallel()
	for want, usage := range map[string]*taskv1.Usage{
		"-":                      nil,
		"none":                   {},
		"not reported":           {Microdollars: 5},
		"0 in (0 cached), 0 out": {CachedInputTokens: new(int64(0))},
		"12 in, 3 out":           {InputTokens: 12, OutputTokens: 3},
		"12 in (0 cached), 3 out (2 reasoning)": {
			InputTokens: 12, OutputTokens: 3, CachedInputTokens: new(int64(0)), ReasoningTokens: new(int64(2)),
		},
		"12 in (4 cached, 5 cache write), 3 out": {
			InputTokens: 12, OutputTokens: 3, CachedInputTokens: new(int64(4)), CacheWriteInputTokens: new(int64(5)),
		},
	} {
		if got := show.Tokens(&taskv1.Attempt{Usage: usage}); got != want {
			t.Errorf("{%v} is %q, want %q", usage, got, want)
		}
	}
}

func TestTextFromOutsideHidesNothing(t *testing.T) {
	t.Parallel()
	if got, want := show.Visible("a\u202eb\x07\n\tc"), "a[U+202E]b[U+0007]\n\tc"; got != want {
		t.Errorf("shown as %q, want %q", got, want)
	}
}
