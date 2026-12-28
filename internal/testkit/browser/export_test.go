//go:build integration

package browser

import (
	"context"
	"time"

	"github.com/chromedp/chromedp"
)

// EndsIn leaves a tab's test only this long to use the browser.
func (b *Tab) EndsIn(d time.Duration) {
	ctx, cancel := context.WithTimeout(b.ctx, d)
	b.t.Cleanup(cancel)
	b.ctx = ctx
}

// Close closes the tab before its test ends.
func (b *Tab) Close() {
	if err := chromedp.Cancel(b.tab); err != nil {
		b.t.Fatal(err)
	}
}
