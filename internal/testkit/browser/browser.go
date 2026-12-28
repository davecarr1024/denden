// Package browser lets a test use Denden's pages in a real browser.
package browser

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

// URLVariable names the address of the browser that scripts/test.sh starts.
const URLVariable = "DENDEN_TEST_BROWSER_URL"

// limit is how long one test may use the browser.
const limit = time.Minute

// Tab is a browser tab of its own, which closes when its test ends.
type Tab struct {
	t   testing.TB
	ctx context.Context
}

// Open opens a tab at an address.
func Open(t testing.TB, url string) *Tab {
	t.Helper()
	address := os.Getenv(URLVariable)
	if address == "" {
		t.Fatalf("%s is not set: run scripts/test.sh", URLVariable)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	t.Cleanup(cancel)
	ctx, cancel = remote.NewAllocator(ctx, address)
	t.Cleanup(cancel)
	// A browser context of its own keeps one test from affecting another's tab.
	ctx, cancel = chromedp.NewContext(ctx, chromedp.WithNewBrowserContext())
	t.Cleanup(cancel)
	tab := &Tab{t: t, ctx: ctx}
	run(tab, chromedp.Navigate(url))
	return tab
}

func run[V any](b *Tab, action chromedp.Action[V]) V {
	b.t.Helper()
	value, err := chromedp.Run(b.ctx, action)
	if err != nil {
		b.t.Fatalf("use the browser: %v", err)
	}
	return value
}

// Text returns what a reader sees of the first element that matches a CSS
// selector.
func (b *Tab) Text(selector string) string {
	b.t.Helper()
	return run(b, chromedp.Text(selector))
}

// Eval returns the value of a JavaScript expression.
func Eval[V any](b *Tab, expression string) V {
	b.t.Helper()
	return run(b, chromedp.Evaluate[V](expression))
}

// Wait waits until a JavaScript expression is true.
func (b *Tab) Wait(expression string) {
	b.t.Helper()
	run(b, chromedp.Poll[bool](expression))
}

// Resize gives the tab the window of a screen of this size, such as a phone's.
func (b *Tab) Resize(width, height int64) {
	b.t.Helper()
	run(b, chromedp.EmulateViewport(width, height))
}

// Press types a key on whatever has the keyboard.
func (b *Tab) Press(key string) {
	b.t.Helper()
	run(b, chromedp.KeyEvent(key))
}

// ReduceMotion makes the browser say that its user wants less motion.
func (b *Tab) ReduceMotion() {
	b.t.Helper()
	if _, err := chromedp.Call(b.ctx, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
		Features: []*emulation.MediaFeature{{Name: "prefers-reduced-motion", Value: "reduce"}},
	}); err != nil {
		b.t.Fatalf("reduce motion: %v", err)
	}
}
