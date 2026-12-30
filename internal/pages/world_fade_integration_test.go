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
	world.set(noon, running("job"), done("job/part", 10*time.Second))
	w := served(t, world, &atomic.Bool{})
	w.Wait(`!!document.querySelector('.point.placed[data-task="job/part"][data-age="10"]')`)
	browser.Eval[any](w.Tab, `(() => { window.kept = document.querySelector('[data-task="job/part"]') })()`)

	world.set(noon.Add(20*time.Second), running("job"), done("job/part", 10*time.Second))
	w.Wait(`window.kept.isConnected && window.kept.dataset.age === "30" &&
		Math.abs(window.kept.style.getPropertyValue("--fade") - .65) < .001`)
}
