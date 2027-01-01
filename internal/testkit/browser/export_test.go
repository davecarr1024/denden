//go:build integration

package browser

import (
	"context"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// EndsIn leaves a tab's test only this long to use the browser.
func (b *Tab) EndsIn(d time.Duration) {
	ctx, cancel := context.WithTimeout(b.ctx, d)
	b.t.Cleanup(cancel)
	b.ctx = ctx
}

// EndsOn ends a tab's test's use of the browser when a channel is closed. Call it
// before the action that it should end.
func (b *Tab) EndsOn(done <-chan struct{}) {
	ctx, cancel := context.WithCancel(b.ctx)
	b.t.Cleanup(cancel)
	b.ctx = ctx
	go func() {
		select {
		case <-done:
			cancel()
		case <-ctx.Done():
		}
	}()
}

// OpenWithin opens a tab whose test may use it for only so long.
func OpenWithin(t testing.TB, url string, d time.Duration) *Tab {
	t.Helper()
	return open(t, url, d)
}

// Close closes the tab before its test ends.
func (b *Tab) Close() {
	if err := chromedp.Cancel(b.tab); err != nil {
		b.t.Fatal(err)
	}
}

// ByHand sends one input as the methods of a hand do.
func (b *Tab) ByHand(send func(context.Context) error) error { return b.byHand(send) }
