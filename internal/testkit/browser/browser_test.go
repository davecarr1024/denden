//go:build integration

package browser_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestATabShowsAPageAndItsUsersWishes(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<p>hello</p><script>setTimeout(() => { window.later = true }, 100)</script>`)
	}))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL)
	if got := tab.Text("p"); got != "hello" {
		t.Errorf("the text is %q", got)
	}
	tab.Wait("window.later")
	tab.Resize(390, 800)
	tab.Wait("innerWidth === 390")
	browser.Eval[any](tab, `addEventListener("keydown", event => { window.pressed = event.key })`)
	tab.Press("x")
	tab.Wait(`window.pressed === "x"`)
	const reduced = `matchMedia("(prefers-reduced-motion: reduce)").matches`
	before := browser.Eval[bool](tab, reduced)
	tab.ReduceMotion()
	if after := browser.Eval[bool](tab, reduced); before || !after {
		t.Errorf("less motion was wanted %v before and %v after", before, after)
	}
}
