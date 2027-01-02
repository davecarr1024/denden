//go:build integration

package pages_test

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	denden "github.com/davecarr1024/denden"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/pages"
)

func TestAPhoneAndADeskShowNoDailyLimitOfItsOwnWork(t *testing.T) {
	t.Parallel()
	world := &clocked{}
	world.set(noon)
	// As many changes as the setting names, all within the last day.
	var started []*taskv1.Task
	for i := range approval.Daily(denden.Project) {
		started = append(started, madeChange(t, fmt.Sprintf("next-%d-change", i), time.Hour, 0))
	}
	api := around(idleWorld{recorded: recorded{clocked: world}, chosen: started})
	api.Plans = planReadings{}
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)
	// The reader sees that it may choose again, and no later time for a next start.
	const shown = `[...document.querySelectorAll(".nothing .fresh p")].some((line) => {
		const at = line.getBoundingClientRect();
		return line.checkVisibility() && at.height > 0 && at.left >= 0 && at.right <= innerWidth &&
			line.innerText.includes("It may choose again within the hour when something new is on main.") &&
			!line.innerText.includes("It may start the next one");
	})`

	phone := watch(t, server.URL+"/world")
	phone.Phone(390, 844)
	phone.Wait(shown)

	desktop := watch(t, server.URL+"/world")
	desktop.Wait(shown)
}
