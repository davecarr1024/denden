// Package browser lets a test use Denden's pages in a real browser.
package browser

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/webauthn"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

// URLVariable names the address of the browser that scripts/test.sh starts.
const URLVariable = "DENDEN_TEST_BROWSER_URL"

// limit is how long one test may use the browser.
const limit = time.Minute

// describeLimit is how long reading a page may take after a failed wait.
const describeLimit = 5 * time.Second

// Tab is a browser tab of its own, which closes when its test ends.
type Tab struct {
	t   testing.TB
	ctx context.Context // Ends when the test has used the browser for too long.
	tab context.Context // The same tab, still usable to say what went wrong then.
}

// Open opens a tab at an address.
func Open(t testing.TB, url string) *Tab {
	t.Helper()
	return open(t, url, limit)
}

// open opens a tab that its test may use for only so long.
func open(t testing.TB, url string, limit time.Duration) *Tab {
	t.Helper()
	address := os.Getenv(URLVariable)
	if address == "" {
		t.Fatalf("%s is not set: run scripts/test.sh", URLVariable)
	}
	deadline := time.Now().Add(limit)
	allocator, cancel := remote.NewAllocator(context.Background(), address)
	t.Cleanup(cancel)
	// A browser context of its own keeps one test from affecting another's tab.
	page, cancel := chromedp.NewContext(allocator, chromedp.WithNewBrowserContext())
	t.Cleanup(cancel)
	// The tab lives as long as the context of its first use, so that one has no
	// deadline, only a timer until the tab is there.
	late := time.AfterFunc(limit, cancel)
	err := chromedp.Do(page)
	if !late.Stop() {
		// Without this, the failure would say only "context canceled".
		reason := ""
		if err != nil {
			reason = ": " + err.Error()
		}
		t.Fatalf("open a tab: the time limit of %v ran out%s", limit, reason)
	}
	if err != nil {
		t.Fatalf("open a tab: %v", err)
	}
	ctx, stop := context.WithDeadline(page, deadline)
	t.Cleanup(stop)
	tab := &Tab{t: t, ctx: ctx, tab: page}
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

// Wait waits until a JavaScript expression is true. If it cannot, it fails the
// test and says what the page showed then.
func (b *Tab) Wait(expression string) {
	b.t.Helper()
	if _, err := chromedp.Run(b.ctx, chromedp.Poll[bool](expression)); err != nil {
		b.t.Fatalf("use the browser: %v\nwaiting for: %s\n%s", err, expression, b.describe(expression))
	}
}

// describe says what the page shows, and whether an expression is true now. It
// reads both after the failure, so the page may have changed in between: they
// are a hint about what went wrong, not proof.
func (b *Tab) describe(expression string) string {
	ctx, cancel := context.WithTimeout(b.tab, describeLimit)
	defer cancel()
	page, err := chromedp.Run(ctx, chromedp.Evaluate[struct {
		Title, Class, Text string
		Hidden             bool
	}](`({title: document.title, class: document.body?.className ?? "", text: document.documentElement.checkVisibility() ? document.documentElement.innerText : "", hidden: !!document.hidden})`))
	if err != nil {
		return fmt.Sprintf("the page could not be read: %v", err)
	}
	holds := "no"
	if is, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		// A promise is always truthy, so wait for what it gives, as Poll does.
		"(async () => !!(await ("+expression+")))()", chromedp.EvalAwaitPromise)); err != nil {
		holds = fmt.Sprintf("unknown: %v", err)
	} else if is {
		holds = "yes"
	}
	return fmt.Sprintf("true now: %s\ntitle: %q\nbody class: %q\ndocument.hidden: %v\nvisible text:\n%s",
		holds, page.Title, page.Class, page.Hidden, page.Text)
}

// Resize gives the tab the window of a screen of this size, such as a phone's.
func (b *Tab) Resize(width, height int64) {
	b.t.Helper()
	run(b, chromedp.EmulateViewport(width, height))
	b.laidOut()
}

// laidOut waits until the page has laid itself out for a new window. The browser tells
// it only with its next frame, so until then a shape is still where it was before, and
// a click there hits nothing.
//
// When the window becomes a phone's, the browser sometimes forgets a part of the page that
// keeps space for a scroll bar (scrollbar-gutter), which no phone has. That part then
// stays too narrow until something else changes in it, and a test meets that at any later
// moment. So the page is made narrower and wide again, which lays all of it out anew. No
// frame comes between, so the page isn't told.
func (b *Tab) laidOut() {
	b.t.Helper()
	Eval[bool](b, `(() => {
		const {style, offsetWidth} = document.documentElement, width = style.width;
		style.width = offsetWidth - 20 + "px";
		document.documentElement.getBoundingClientRect();
		style.width = width;
		window.browserFrames = 0;
		const frame = () => { if (++browserFrames < 3) requestAnimationFrame(frame); };
		requestAnimationFrame(frame);
		return true;
	})()`)
	b.Wait(`window.browserFrames === 3`)
}

// Picture returns what the window shows now, as a WebP file, which is small.
func (b *Tab) Picture() []byte {
	b.t.Helper()
	quality := int64(90)
	shown, err := chromedp.Call(b.ctx, page.CaptureScreenshot, page.CaptureScreenshotParams{
		Format: page.CaptureScreenshotFormatWebp, Quality: &quality,
	})
	if err != nil {
		b.t.Fatalf("take a picture: %v", err)
	}
	return shown.Data
}

// Follow clicks what leads to another page, and waits until that has loaded.
func (b *Tab) Follow(selector string) {
	b.t.Helper()
	if _, err := chromedp.RunResponse(b.ctx, chromedp.Click(selector)); err != nil {
		b.t.Fatalf("follow %s: %v\n%s", selector, err, b.describe("true"))
	}
}

// Press types a key on whatever has the keyboard.
func (b *Tab) Press(key string) {
	b.t.Helper()
	run(b, chromedp.KeyEvent(key))
}

// Drag presses the mouse at one point of the window, moves it to another and lets go
// there. Unlike events that a script sends, it does what the browser itself does with a
// mouse, such as selecting text.
func (b *Tab) Drag(fromX, fromY, toX, toY float64) {
	b.t.Helper()
	for _, step := range []input.DispatchMouseEventParams{
		{Type: input.DispatchMouseEventTypeMouseMoved, X: fromX, Y: fromY},
		{Type: input.DispatchMouseEventTypeMousePressed, X: fromX, Y: fromY, Button: input.MouseButtonLeft, Buttons: 1, ClickCount: 1},
		{Type: input.DispatchMouseEventTypeMouseMoved, X: (fromX + toX) / 2, Y: (fromY + toY) / 2, Button: input.MouseButtonLeft, Buttons: 1},
		{Type: input.DispatchMouseEventTypeMouseMoved, X: toX, Y: toY, Button: input.MouseButtonLeft, Buttons: 1},
		{Type: input.DispatchMouseEventTypeMouseReleased, X: toX, Y: toY, Button: input.MouseButtonLeft, ClickCount: 1},
	} {
		if _, err := chromedp.Call(b.ctx, input.DispatchMouseEvent, step); err != nil {
			b.t.Fatalf("drag the mouse: %v", err)
		}
	}
}

// AddPasskeys gives the browser a place that makes passkeys, and uses them without asking.
func (b *Tab) AddPasskeys() {
	b.t.Helper()
	if _, err := chromedp.Call(b.ctx, webauthn.Enable, webauthn.EnableParams{}); err != nil {
		b.t.Fatalf("permit passkeys: %v", err)
	}
	if _, err := chromedp.Call(b.ctx, webauthn.AddVirtualAuthenticator, webauthn.AddVirtualAuthenticatorParams{
		Options: &webauthn.VirtualAuthenticatorOptions{
			Protocol: webauthn.AuthenticatorProtocolCtap2, Transport: webauthn.AuthenticatorTransportInternal,
			HasResidentKey: true, HasUserVerification: true, IsUserVerified: true, AutomaticPresenceSimulation: true,
		},
	}); err != nil {
		b.t.Fatalf("add passkeys: %v", err)
	}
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
