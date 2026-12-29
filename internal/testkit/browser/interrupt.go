package browser

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Interrupted serves the site but refuses the nth request to path. The
// error page has the same landmarks as a real page.
func Interrupted(t testing.TB, site http.Handler, path string, n int32) (string, func() int32) {
	t.Helper()
	var matches, posts atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		if r.URL.Path == path && matches.Add(1) == n {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `<p id="read"></p><main>Too many requests</main>`)
			return
		}
		site.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	return proxy.URL, posts.Load
}

// NextRead waits for a fetch of the current page started after this call.
func (tab *Tab) NextRead() {
	Eval[any](tab, "window.afterRead = performance.now()")
	tab.Wait(`performance.getEntriesByType("resource").some(r =>
    r.initiatorType === "fetch" && r.name === location.href && r.startTime > window.afterRead)`)
}
