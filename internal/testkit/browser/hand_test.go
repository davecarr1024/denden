//go:build integration

package browser_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

const handled = `<!DOCTYPE html><meta name="viewport" content="width=device-width"><style>body { margin: 0; height: 5000px } p { margin: 100px; }</style>
	<p>One two three four five six seven eight nine ten</p>
	<script>
		window.seen = [];
		for (const type of ["click", "wheel", "touchstart", "touchmove", "touchend"]) {
			addEventListener(type, event => seen.push(type + (event.touches ? event.touches.length : "")), {passive: true});
		}
	</script>`

func handledPage(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, handled)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestAMouseDoesWhatAHandDoes(t *testing.T) {
	t.Parallel()
	tab := browser.Open(t, handledPage(t))
	tab.Resize(800, 600)
	at := tab.Middle("p")
	tab.Click(at.By(0, 200))
	tab.Wait(`seen.at(-1) === "click"`)
	tab.Wheel(at, 100)
	tab.Wait(`scrollY > 0 && seen.includes("wheel")`)
}

func TestFingersDoWhatAHandDoes(t *testing.T) {
	t.Parallel()
	tab := browser.Open(t, handledPage(t))
	tab.Phone(390, 800)
	tab.Wait(`innerWidth === 390 && navigator.maxTouchPoints > 0`)
	tab.Tap(browser.Point{X: 200, Y: 400})
	tab.Wait(`seen.join() === "touchstart1,touchend0,click"`)
	tab.Pinch(browser.Point{X: 200, Y: 400}, 60, 200)
	tab.Wait(`seen.includes("touchmove2") && visualViewport.scale > 1`)
}

func TestASwipeScrolls(t *testing.T) {
	t.Parallel()
	tab := browser.Open(t, handledPage(t))
	tab.Phone(390, 800)
	tab.Wait(`innerWidth === 390`)
	tab.Swipe(browser.Point{X: 200, Y: 600}, browser.Point{X: 200, Y: 200})
	tab.Wait(`scrollY > 100 && !seen.includes("click")`)
}

func TestANewWindowIsLaidOut(t *testing.T) {
	t.Parallel()
	tab := browser.Open(t, handledPage(t))
	for width := range int64(20) {
		browser.Eval[bool](tab, `(() => {
			new ResizeObserver(() => { window.laid = innerWidth; }).observe(document.body);
			return true;
		})()`)
		if width%2 == 0 {
			tab.Resize(600+width, 600)
		} else {
			tab.Phone(300+width, 600)
		}
		if !browser.Eval[bool](tab, `laid === innerWidth`) {
			t.Errorf("the page was still laid out for the window before that of round %d", width)
		}
	}
}

func TestNothingHasNoMiddle(t *testing.T) {
	t.Parallel()
	f := &failing{TB: t}
	tab := browser.Open(f, handledPage(t))
	if got := f.failure(func() { tab.Middle("table") }); got == "" {
		t.Error("a table was found")
	}
}

func TestATapLeadsToAPage(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<a href="/next">`+r.URL.Path+`</a>`)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL)
	tab.Click(tab.Middle("a"))
	tab.Arrives("/next")
	if got := tab.Text("a"); got != "/next" {
		t.Errorf("the page is %q", got)
	}
	f := &failing{TB: t}
	other := browser.OpenWithin(f, server.URL, 5*time.Second)
	other.EndsIn(100 * time.Millisecond)
	if got := f.failure(func() { other.Arrives("/never") }); !strings.Contains(got, "/never never came") {
		t.Errorf("the failure is %q", got)
	}
}

func TestAnInputWhosePageIsGoneNeedsNoAnswer(t *testing.T) {
	t.Parallel()
	tab := browser.Open(t, handledPage(t))
	// The browser answers so at times when the page that got the input has been left.
	never := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	if err := tab.ByHand(never); err != nil {
		t.Errorf("a page that works was not enough: %v", err)
	}
	refused := errors.New("refused")
	if err := tab.ByHand(func(context.Context) error { return refused }); !errors.Is(err, refused) {
		t.Errorf("the browser's answer was %v", err)
	}
	tab.EndsIn(100 * time.Millisecond)
	if err := tab.ByHand(never); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("after the time was up, the answer was %v", err)
	}
}
