package show_test

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/show"
)

func TestPlansShowWhatIsKnownAndNothingElse(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(now.Add(d)) }

	got := show.Plans(&planv1.ListReadingsResponse{ReadAt: at(0), Readings: []*planv1.Reading{{
		Plan: "codex-plan", ReadAt: at(-10 * time.Second), StopPercent: 80, Windows: []*planv1.Window{
			{Name: "5-hour", UsedPercent: 42, ResetsAt: at(90 * time.Minute)},
			{Name: "weekly", UsedPercent: 7, ResetsAt: at(50 * time.Hour)},
			{Name: "old", UsedPercent: 99, ResetsAt: at(-time.Second)},
			{Name: "open", UsedPercent: 5},
			{Name: "other weekly", UsedPercent: 5},
		},
	}, {
		Plan: "another", ReadAt: at(-3 * time.Minute), StopPercent: 100,
		Windows: []*planv1.Window{{Name: "w", UsedPercent: 1, ResetsAt: at(time.Minute)}},
	}}})

	want := []show.PlanRow{
		{"another", "w", "1%", "100%", "in 1 min", "3 min ago"},
		{"claude-plan", "-", "not known", "-", "-", "never"},
		{"codex-plan", "5-hour", "42%", "80%", "in 1 h 30 min, about 21% unused by then", "just now"},
		{"codex-plan", "weekly", "7%", "80%", "in 2 d 2 h, about 68% unused by then", "just now"},
		{"codex-plan", "old", "not known", "80%", "since it was read", "just now"},
		{"codex-plan", "open", "5%", "80%", "not known", "just now"},
		{"codex-plan", "other weekly", "5%", "80%", "not known", "just now"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

func TestPlansSayWhetherAWindowLastsUntilItResets(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	// The comments give what is left at the reset before it is rounded down.
	for _, test := range []struct {
		used   int32
		resets time.Duration
		want   string
	}{
		{42, 84 * time.Hour, "in 3 d 12 h, about 2% unused by then"}, // 2.3
		{43, 84 * time.Hour, "in 3 d 12 h, just enough"},             // 0.6
		{62, 42 * time.Hour, "in 1 d 18 h, just enough"},             // -0.4
		{44, 84 * time.Hour, "in 3 d 12 h, about 2% short by then"},  // -1.1
		{60, 84 * time.Hour, "in 3 d 12 h, about 29% short by then"}, // -28.6
		{79, 84 * time.Hour, "in 3 d 12 h, about 62% short by then"}, // -61.1
		// At and above where Denden stops, there is no forecast.
		{80, 84 * time.Hour, "in 3 d 12 h, used up until then"},
		{95, 84 * time.Hour, "in 3 d 12 h, used up until then"},
	} {
		got := show.Plans(&planv1.ListReadingsResponse{ReadAt: timestamppb.New(now), Readings: []*planv1.Reading{{
			Plan: "codex-plan", ReadAt: timestamppb.New(now), StopPercent: 80,
			Windows: []*planv1.Window{{Name: "weekly", UsedPercent: test.used, ResetsAt: timestamppb.New(now.Add(test.resets))}},
		}}})

		i := slices.IndexFunc(got, func(row show.PlanRow) bool { return row.Plan == "codex-plan" })
		if i < 0 || got[i].Resets != test.want {
			t.Errorf("rows with %d%% used = %q, want codex-plan to reset %q", test.used, got, test.want)
		}
	}
}
