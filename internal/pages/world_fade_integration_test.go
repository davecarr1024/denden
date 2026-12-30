//go:build integration

package pages_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestTheWorldFadesWithoutLayingItselfOutAgain(t *testing.T) {
	t.Parallel()
	world := &clocked{}
	world.set(noon, done("job", 10*time.Second), done("job/part", time.Hour))
	w := served(t, world, &atomic.Bool{})
	w.Wait(`!!document.querySelector('.point.placed[data-task="job/part"][data-age="10"]')`)
	browser.Eval[any](w.Tab, `(() => { window.kept = document.querySelector('[data-task="job/part"]') })()`)

	world.set(noon.Add(20*time.Second), done("job", 10*time.Second), done("job/part", time.Hour))
	w.Wait(`window.kept.isConnected && window.kept.dataset.age === "30" &&
		Math.abs(window.kept.style.getPropertyValue("--fade") - .65) < .001`)
	// The outline and the lines of the request fade with its tasks.
	w.Wait(`[".region", ".outlines path", ".wires a"].every((of) =>
		Math.abs(document.querySelector(of).style.getPropertyValue("--fade") - .65) < .001)`)
}
