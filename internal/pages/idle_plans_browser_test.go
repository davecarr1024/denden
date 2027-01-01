//go:build integration

package pages_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/pages"
)

func TestAPhoneAndADeskShowThatItsOwnWorkWaitsForThePlans(t *testing.T) {
	t.Parallel()
	world := &clocked{}
	world.set(noon)
	api := around(idleWorld{recorded: recorded{clocked: world}})
	// Six days before its reset, 70 of 80 percent is heading to run out.
	api.Plans = planReadings{readings: []*planv1.Reading{{
		Plan: "claude-plan", StopPercent: 80, ReadAt: timestamppb.New(noon),
		Windows: []*planv1.Window{{Name: "weekly", UsedPercent: 70, ResetsAt: timestamppb.New(noon.Add(6 * 24 * time.Hour))}},
	}}}
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)
	// The reader sees the wait, and no time for a next start beside it.
	const shown = `[...document.querySelectorAll(".nothing .fresh p")].some((line) => {
		const at = line.getBoundingClientRect();
		return line.checkVisibility() && at.height > 0 && at.left >= 0 && at.right <= innerWidth &&
			line.innerText.includes("Its own work waits because the model plans are heading to run out. A request still starts.") &&
			!line.innerText.includes("It may");
	})`

	phone := watch(t, server.URL+"/world")
	phone.Phone(390, 844)
	phone.Wait(shown)

	desktop := watch(t, server.URL+"/world")
	desktop.Wait(shown)
}
