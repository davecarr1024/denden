package show_test

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/show"
)

func TestPlansSayThatAReadingOverAnHourOldIsTooOld(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

	for _, test := range []struct {
		age          time.Duration
		want, resets string
	}{
		{time.Hour, "1 h 0 min ago", "in 2 d 2 h, about 67% unused by then"},
		{time.Hour + time.Second, "1 h 0 min ago, too old to choose by", "in 2 d 2 h"},
		{3*time.Hour + 5*time.Minute, "3 h 5 min ago, too old to choose by", "in 2 d 2 h"},
	} {
		got := show.Plans(&planv1.ListReadingsResponse{ReadAt: timestamppb.New(now), Readings: []*planv1.Reading{{
			Plan: "codex-plan", ReadAt: timestamppb.New(now.Add(-test.age)), StopPercent: 80,
			Windows: []*planv1.Window{{Name: "weekly", UsedPercent: 7, ResetsAt: timestamppb.New(now.Add(50 * time.Hour))}},
		}}})

		i := slices.IndexFunc(got, func(row show.PlanRow) bool { return row.Plan == "codex-plan" })
		if i < 0 || got[i].Read != test.want || got[i].Resets != test.resets {
			t.Errorf("rows of a reading %v old = %q, want codex-plan read %q to reset %q", test.age, got, test.want, test.resets)
		}
	}
}
