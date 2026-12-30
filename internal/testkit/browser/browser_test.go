//go:build integration

package browser_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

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
	// A WebP file says what it is after the length of the rest.
	if got := tab.Picture(); len(got) < 12 || string(got[:4]) != "RIFF" || string(got[8:12]) != "WEBP" {
		t.Errorf("the picture begins with %q", got[:min(len(got), 12)])
	}
	browser.Eval[any](tab, `addEventListener("keydown", event => { window.pressed = event.key })`)
	tab.Press("x")
	tab.Wait(`window.pressed === "x"`)
	tab.Resize(390, 800)
	tab.Drag(1, 1, 200, 60)
	tab.Wait(`getSelection().toString().trim() === "hello"`)
	const reduced = `matchMedia("(prefers-reduced-motion: reduce)").matches`
	before := browser.Eval[bool](tab, reduced)
	tab.ReduceMotion()
	if after := browser.Eval[bool](tab, reduced); before || !after {
		t.Errorf("less motion was wanted %v before and %v after", before, after)
	}
}

// failing records how a wait failed instead of failing its test.
type failing struct {
	testing.TB
	waiting bool // Otherwise a failure is the test's own.
	message string
}

func (f *failing) Fatalf(format string, args ...any) {
	if !f.waiting {
		f.Helper()
		f.TB.Fatalf(format, args...)
	}
	f.message = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// failure returns what an action says when it fails.
func (f *failing) failure(action func()) string {
	f.waiting = true
	defer func() { f.waiting = false }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		action()
	}()
	<-done
	return f.message
}

func TestATabThatIsTooLateSaysSo(t *testing.T) {
	t.Parallel()
	f := &failing{TB: t}
	got := f.failure(func() { browser.OpenWithin(f, "about:blank", time.Nanosecond) })
	if want := "open a tab: the time limit of 1ns ran out"; !strings.Contains(got, want) {
		t.Errorf("the failure lacks %q:\n%s", want, got)
	}
}

func TestAFailedWaitSaysWhatThePageShowed(t *testing.T) {
	t.Parallel()
	looked := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/looked" {
			once.Do(func() { close(looked) })
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<title>A lamp</title><body class="old"><p>facts</p><p hidden>unseen</p>`)
	}))
	t.Cleanup(server.Close)
	const shown = "title: \"A lamp\"\nbody class: \"old\"\ndocument.hidden: false\nvisible text:\nfacts"
	for name, c := range map[string]struct {
		prepare    func(*browser.Tab)
		expression string
		want       []string
	}{
		"the expression throws": {
			expression: "nothing.here",
			want:       []string{"nothing is not defined", "waiting for: nothing.here", "true now: unknown: ", shown},
		},
		// Without frames a wait never looks again, so it lasts until the browser's
		// time ends or Poll's own limit of 30 seconds does.
		"the time for the browser ran out": {
			prepare: func(tab *browser.Tab) {
				browser.Eval[any](tab, `(() => {
					// The first check has seen false. Make the answer true, but
					// never give the wait another frame in which to look.
					window.requestAnimationFrame = () => { window.later = true; fetch("/looked") };
				})()`)
				// The browser's time ends only once the answer is true.
				tab.EndsOn(looked)
			},
			expression: "window.later",
			want:       []string{"context canceled", "true now: yes", shown},
		},
		"a promise gives false": {
			prepare:    func(tab *browser.Tab) { tab.EndsIn(2 * time.Second) },
			expression: "Promise.resolve(false)",
			want:       []string{"context deadline exceeded", "true now: no\n", shown},
		},
		// Such a body has no box of its own, but what is in it is seen.
		"the body has no box": {
			prepare:    func(tab *browser.Tab) { browser.Eval[any](tab, `document.body.style.display = "contents"`) },
			expression: "nothing.here",
			want:       []string{shown},
		},
		// Chrome's innerText gives all of a body's text when it shows none of it.
		"the body is not rendered": {
			prepare:    func(tab *browser.Tab) { browser.Eval[any](tab, `document.body.hidden = true`) },
			expression: "nothing.here",
			want:       []string{"title: \"A lamp\"", "visible text:\n"},
		},
		"the page cannot be read": {
			prepare:    (*browser.Tab).Close,
			expression: "false",
			want:       []string{"use the browser: ", "waiting for: false", "the page could not be read: "},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &failing{TB: t}
			tab := browser.Open(f, server.URL)
			if c.prepare != nil {
				c.prepare(tab)
			}
			got := f.failure(func() { tab.Wait(c.expression) })
			if name == "the body is not rendered" && !strings.HasSuffix(got, "visible text:\n") {
				t.Errorf("the failure shows text of a body that is not rendered:\n%s", got)
			}
			if strings.Contains(got, "unseen") {
				t.Errorf("the failure includes hidden text:\n%s", got)
			}
			for _, want := range c.want {
				if !strings.Contains(got, want) {
					t.Errorf("the failure lacks %q:\n%s", want, got)
				}
			}
		})
	}
}
