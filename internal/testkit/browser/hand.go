package browser

import (
	"context"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

// The input of this file goes through the browser as that of a real hand does. So the
// browser also does what it does by itself, such as selecting text, scrolling, and
// making a click of a press. An event that a script sends in the page does none of that.

// Point is a place in the window, in pixels from its upper left corner.
type Point struct{ X, Y float64 }

// By returns the point that lies so far to the right and below.
func (p Point) By(right, down float64) Point { return Point{p.X + right, p.Y + down} }

// steps is how many moves a drag has. The browser and the pages tell a drag from a click
// by its first moves.
const steps = 8

// between returns the points on the way from one to another, without the first.
func between(from, to Point) []Point {
	way := make([]Point, steps)
	for i := range way {
		part := float64(i+1) / steps
		way[i] = from.By((to.X-from.X)*part, (to.Y-from.Y)*part)
	}
	return way
}

// answerLimit is how long the browser may take to say that the page got an input, before
// it is asked whether the page is there at all.
const answerLimit = 2 * time.Second

// byHand sends one input, and waits until the page has handled it. A movement can lead
// to another page before its last input, such as the lifting of a finger. Then the page
// that got it is gone, and the browser may never answer. A page that works has handled
// all that came before, so once it does, no answer is waited for.
func (b *Tab) byHand(send func(context.Context) error) error {
	answer, ctx := make(chan error, 1), b.ctx // An input left behind keeps its own.
	go func() { answer <- send(ctx) }()
	for {
		select {
		case err := <-answer:
			return err
		case <-time.After(answerLimit):
		}
		// An error says that the page is changing now. If the time is up, send ends too.
		if _, err := chromedp.Run(b.ctx, chromedp.Evaluate[bool]("true")); err == nil {
			return nil
		}
	}
}

// Middle returns the middle of the first element that matches a CSS selector, as it
// stands in the window now. It fails the test if there is none.
func (b *Tab) Middle(selector string) Point {
	b.t.Helper()
	at := Eval[*Point](b, fmt.Sprintf(`(() => {
		const box = document.querySelector(%q)?.getBoundingClientRect();
		return box ? {X: box.x + box.width / 2, Y: box.y + box.height / 2} : null;
	})()`, selector))
	if at == nil {
		b.t.Fatalf("nothing on the page matches %s\n%s", selector, b.describe("true"))
	}
	return *at
}

// Phone gives the tab the screen of a phone of this size, which is touched.
func (b *Tab) Phone(width, height int64) {
	b.t.Helper()
	run(b, chromedp.EmulateViewport(width, height, chromedp.EmulateMobile, chromedp.EmulateTouch))
	b.laidOut()
}

func (b *Tab) mouse(kind input.DispatchMouseEventType, at Point, set func(*input.DispatchMouseEventParams)) {
	b.t.Helper()
	if err := b.byHand(func(ctx context.Context) error {
		_, err := chromedp.Run(ctx, chromedp.MouseEvent(kind, at.X, at.Y, set))
		return err
	}); err != nil {
		b.t.Fatalf("use the mouse: %v", err)
	}
}

func held(p *input.DispatchMouseEventParams) {
	p.Button, p.Buttons, p.ClickCount = input.MouseButtonLeft, 1, 1
}

func released(p *input.DispatchMouseEventParams) { held(p); p.Buttons = 0 }

func free(*input.DispatchMouseEventParams) {}

// Point moves the mouse to a point, with no button held.
func (b *Tab) Point(at Point) {
	b.t.Helper()
	b.mouse(input.DispatchMouseEventTypeMouseMoved, at, free)
}

// Click presses the main button of the mouse, and lets go.
func (b *Tab) Click(at Point) {
	b.t.Helper()
	b.Point(at)
	b.mouse(input.DispatchMouseEventTypeMousePressed, at, held)
	b.mouse(input.DispatchMouseEventTypeMouseReleased, at, released)
}

// Wheel turns the wheel of the mouse. One notch is about 100. Down is as for a reader
// who goes down the page.
func (b *Tab) Wheel(at Point, down float64) {
	b.t.Helper()
	b.mouse(input.DispatchMouseEventTypeMouseWheel, at, func(p *input.DispatchMouseEventParams) {
		// The browser asks for both, and a zero would be left out of the message.
		p.DeltaX, p.DeltaY = 1e-9, down
	})
}

func (b *Tab) fingers(kind input.DispatchTouchEventType, at ...Point) {
	b.t.Helper()
	points := make([]*input.TouchPoint, len(at)) // None is an empty list, which the browser asks for.
	for i, p := range at {
		id := float64(i)
		points[i] = &input.TouchPoint{X: p.X, Y: p.Y, ID: &id}
	}
	if err := b.byHand(func(ctx context.Context) error {
		_, err := chromedp.Call(ctx, input.DispatchTouchEvent, input.DispatchTouchEventParams{Type: kind, TouchPoints: points})
		return err
	}); err != nil {
		b.t.Fatalf("touch the page: %v", err)
	}
}

// Tap touches a point with a finger, and lifts it. The tab needs Phone first.
func (b *Tab) Tap(at Point) {
	b.t.Helper()
	b.fingers(input.DispatchTouchEventTypeTouchStart, at)
	b.fingers(input.DispatchTouchEventTypeTouchEnd)
}

// Swipe moves one finger over the page. The tab needs Phone first.
func (b *Tab) Swipe(from, to Point) {
	b.t.Helper()
	b.fingers(input.DispatchTouchEventTypeTouchStart, from)
	for _, at := range between(from, to) {
		b.fingers(input.DispatchTouchEventTypeTouchMove, at)
	}
	b.fingers(input.DispatchTouchEventTypeTouchEnd)
}

// Pinch puts two fingers beside a point, and changes how far they are apart. The tab
// needs Phone first.
func (b *Tab) Pinch(at Point, from, to float64) {
	b.t.Helper()
	apart := func(d float64) []Point { return []Point{at.By(-d/2, 0), at.By(d/2, 0)} }
	b.fingers(input.DispatchTouchEventTypeTouchStart, apart(from)...)
	for i := range steps {
		b.fingers(input.DispatchTouchEventTypeTouchMove, apart(from+(to-from)*float64(i+1)/steps)...)
	}
	b.fingers(input.DispatchTouchEventTypeTouchEnd)
}

// Arrives waits until a click or a tap has led to a path, and its page has loaded. Wait
// cannot do that, because what it asks ends with the page that it asked.
func (b *Tab) Arrives(path string) {
	b.t.Helper()
	there := fmt.Sprintf(`location.pathname === %q && document.readyState === "complete"`, path)
	for {
		// An error says that the page is changing now, or that the time is up.
		if is, err := chromedp.Run(b.ctx, chromedp.Evaluate[bool](there)); err == nil && is {
			return
		}
		select {
		case <-b.ctx.Done():
			b.t.Fatalf("%s never came\n%s", path, b.describe(there))
		case <-time.After(20 * time.Millisecond):
		}
	}
}
