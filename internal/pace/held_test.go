package pace_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pace"
	"github.com/davecarr1024/denden/internal/story"
)

func TestAHeldRequestWaitsForNothingAndLosesNoHeldTime(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	// A request that has waited for a person for three hours.
	asked := func(holds ...pace.Span) pace.Request {
		r := pace.Request{ID: "job", Tasks: []*taskv1.Task{{Id: "job", State: taskv1.State_STATE_READY}}, Holds: holds}
		r.Story = []story.Part{{Kind: story.Wait, Wait: story.ForPerson, Task: "job"}}
		r.Story[0].Began = timestamppb.New(ago(3 * time.Hour))
		return r
	}
	lostToYou := func(r pace.Request) time.Duration {
		for _, loss := range pace.Lost([]pace.Request{r}, now) {
			if loss.Cause == pace.You {
				return loss.For
			}
		}
		return 0
	}

	held := asked(pace.Span{From: ago(2 * time.Hour)})
	if got := pace.Of([]pace.Request{held}, now); got.OnHold != 1 || len(got.Waits) != 0 {
		t.Errorf("a held request: %+v, want it held and waiting for nothing", got)
	}
	if got := lostToYou(held); got != time.Hour {
		t.Errorf("lost by a held request = %v, want the hour before the hold", got)
	}

	// One that goes on again waits, and only its held hour is not lost.
	wentOn := asked(pace.Span{From: ago(2 * time.Hour), To: ago(time.Hour)}, pace.Span{From: ago(50 * time.Hour), To: ago(40 * time.Hour)})
	if got := pace.Of([]pace.Request{wentOn}, now); got.OnHold != 0 || len(got.Waits) != 1 {
		t.Errorf("a request that went on: %+v, want it to wait", got)
	}
	if got := lostToYou(wentOn); got != 2*time.Hour {
		t.Errorf("lost by a request that went on = %v, want two hours", got)
	}
}
