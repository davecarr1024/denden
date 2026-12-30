//go:build integration

package pages_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
)

// served is a tab on the world of a scheduler that the test sets.
func served(t *testing.T, world *clocked, broken *atomic.Bool) watched {
	t.Helper()
	handler := pages.Handler(around(world), "denden", "", nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return watch(t, server.URL+"/world")
}

func TestTheWorldClearsASelectionThatExpires(t *testing.T) {
	t.Parallel()
	world, broken := &clocked{}, &atomic.Bool{}
	world.set(noon, running("job"), done("job/part", 30*time.Second))
	w := served(t, world, broken)
	w.Wait(`!!document.querySelector('.point.placed[data-task="job/part"][data-age="30"]')`)
	const part = `document.querySelector('[data-task="job/part"] .select')`
	w.click(`[data-task="job/part"] .select`)
	w.inspects("job/part")
	w.Wait(`(() => { ` + part + `.focus(); return document.activeElement === ` + part + ` })()`)

	world.set(noon.Add(30*time.Second), running("job"), done("job/part", 30*time.Second))
	w.Wait(`!document.querySelector('.point[data-task="job/part"]') && !document.querySelector(".wires a")`)
	w.inspects("Open a task")
	w.Wait(`!document.querySelector(".chosen") && document.activeElement === document.querySelector(".viewport")`)

	// The keyboard stays on the map through another reading, and when the last
	// shape leaves, it goes to the words in its place.
	world.set(noon.Add(31*time.Second), running("job"), done("job/part", 30*time.Second), done("job/more", 0))
	w.Wait(`!!document.querySelector('.point.placed[data-task="job/more"]') && document.activeElement === document.querySelector(".viewport")`)
	w.inspects("Open a task")
	world.set(noon.Add(time.Hour), done("job", 0), done("job/part", 30*time.Second))
	w.Wait(`document.activeElement.matches(".nothing") && document.activeElement.innerText === "Nothing running."`)
}

func TestAnIdleWorldSaysThatItsFactsAreOldAndReconnectsQuietly(t *testing.T) {
	t.Parallel()
	world, broken := &clocked{}, &atomic.Bool{}
	blocked := &taskv1.Task{Id: "job/b", State: taskv1.State_STATE_BLOCKED, Bindings: []*taskv1.Binding{{Field: "sources", From: "a"}}}
	idle := &taskv1.Task{Id: "job", State: taskv1.State_STATE_READY}
	world.set(noon, idle)
	w := served(t, world, broken)
	const words = `document.querySelector(".nothing")?.innerText`
	w.Wait(words + ` === "Nothing running."`)

	broken.Store(true)
	w.Wait(dark + ` && ` + words + `.startsWith("These facts are old")`)
	world.set(noon, running("job"), done("job/a", 0), blocked)
	broken.Store(false)
	w.Wait(shape("job/a", "succeeded", "succeeded") + ` && !document.body.classList.contains("old")`)
	w.expectPulses()

	// A task that was hidden, and whose input is now complete, gets its line.
	filled := running("job/b")
	filled.Bindings, filled.CompleteInput = blocked.Bindings, &anypb.Any{}
	world.set(noon.Add(time.Second), running("job"), done("job/a", 0), filled)
	w.Wait(shape("job/b", "lit", "running"))
	w.expectPulses("job/a supplies an input to job/b")
}
