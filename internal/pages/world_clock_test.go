//go:build integration

package pages_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestTheWorldLetsGoOfWhatEndedByTheDatabaseClock(t *testing.T) {
	t.Parallel()
	tasks := &clocked{}
	handler := pages.Handler(around(tasks), "denden", "", nil)
	var broken atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	const (
		nothing = `document.querySelector(".nothing")?.innerText === "Nothing running"`
		drawn   = `!!document.querySelector('.point.placed.finished[data-task="job"]')`
	)

	// An end that is old at the first reading is never shown.
	tasks.set(noon, succeededTask("job", time.Hour))
	w := watch(t, server.URL+"/world")
	w.Wait(nothing + ` && !document.querySelector(".point")`)

	// Before the cutoff it is drawn, faded by its age.
	const age = `getComputedStyle(document.querySelector('[data-task="job"] .shape')).animationDelay`
	ended := succeededTask("job", time.Minute-2*time.Second)
	tasks.set(noon, ended)
	w.Wait(drawn + " && " + age + ` === "-58s"`)
	// The map selects the task and names it in the address, so the next reading
	// marks it as selected. Only the readings after that one are the same.
	w.Wait(`!!document.querySelector('.point[data-selected]') && ` + age + ` === "-58s"`)

	// Another reading of the same records neither draws it anew nor pulses.
	tasks.set(noon.Add(time.Second), ended)
	w.Wait(`document.querySelector("#read time").dateTime === "2026-12-27T12:00:01Z"`)
	w.Wait(drawn + " && " + age + ` === "-58s"`)
	w.expectPulses()

	// Just before the cutoff, a reload finds the same end.
	again := watch(t, server.URL+"/world?id=job")
	again.Wait(drawn + " && " + age + ` === "-59s"`)
	browser.Eval[any](again.Tab, `document.querySelector('#inspect a').focus()`)

	// At the cutoff it goes, and what was selected with it.
	tasks.set(noon.Add(2*time.Second), ended)
	again.Wait(nothing + ` && !document.querySelector(".point") && location.search === ""`)
	again.inspects("Open a task for its attempts")
	again.Wait(`document.activeElement === document.querySelector(".viewport")`)
	again.expectPulses()

	// An idle map that loses its connection says so, and not that nothing runs.
	// The first tab reads by its own timer, so it may not be idle yet.
	w.Wait(nothing + ` && !document.querySelector(".point")`)
	broken.Store(true)
	w.Wait(dark + ` && getComputedStyle(document.querySelector(".outdated")).display !== "none"`)
	w.Wait(`getComputedStyle(document.querySelector(".nothing")).display === "none"`)

	// What happened meanwhile does not pulse when the connection is back.
	running := attempted("job", taskv1.State_STATE_RUNNING, taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, 0)
	tasks.set(noon.Add(2*time.Second), running,
		attempted("job/part", taskv1.State_STATE_RUNNING, taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, 0))
	broken.Store(false)
	w.Wait(shape("job/part", "lit", "running") + ` && !document.body.classList.contains("old") && !document.querySelector(".nothing")`)
	w.expectPulses()
}
