//go:build integration

package pages_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/trouble"
)

func TestTheTroublePageSaysWhatIsWrongAndHowFreshThatIs(t *testing.T) {
	var report trouble.Report
	var failure error
	handler := pages.Handler(pages.API{Trouble: func(context.Context) (trouble.Report, error) { return report, failure }},
		"denden", "", slog.New(slog.DiscardHandler))
	expect := func(status int, parts ...string) {
		t.Helper()
		got := httptest.NewRecorder()
		handler.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/trouble", nil))
		for _, part := range parts {
			if got.Code != status || !strings.Contains(got.Body.String(), part) {
				t.Errorf("status %d, without %q: %s", got.Code, part, got.Body)
			}
		}
	}
	report = trouble.Report{Stale: true}
	expect(http.StatusOK, "has not looked for trouble yet", `href="/execution"`)
	report = trouble.Report{Looked: time.Now()}
	expect(http.StatusOK, "Nothing that Denden notices", `as of <time`)
	report = trouble.Report{Looked: time.Now(), Stale: true, Cases: []trouble.Open{{Title: "Work \u202e<hidden>", Task: "ask-1"}}}
	expect(http.StatusOK, "since", "Work [U&#43;202E]&lt;hidden&gt;", `href="/task?id=ask-1"`)
	expect(http.StatusOK, `action="/trouble/card"`, `name="found" value="`, "Give me a card")
	report.Cases[0].Card = "trouble-1"
	expect(http.StatusOK, "Answer its card", "trouble-1")
	report.Cases = []trouble.Open{{Title: "A plan runs out"}}
	got := httptest.NewRecorder()
	handler.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/trouble", nil))
	if body := got.Body.String(); !strings.Contains(body, "A plan runs out</p>") || strings.Contains(body, "/task?id=") {
		t.Error("a case without a task links to one:", body)
	}
	// What needs the owner comes first, then what is Denden's, then what is over. A
	// heading with nothing under it is left out.
	body := func() string {
		got := httptest.NewRecorder()
		handler.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/trouble", nil))
		return got.Body.String()
	}
	const needs = "<h2>Needs you</h2>"
	mine := trouble.Open{Title: "The disk is full", NeedsOwner: true, Do: "Make <room>."}
	theirs := trouble.Open{Title: "A cause"}
	report = trouble.Report{Looked: time.Now(), Cases: []trouble.Open{theirs, mine},
		Over: []trouble.Open{{Title: "It was broken"}}}
	all, at := body(), 0
	for _, part := range []string{needs, "The disk is full", "Make &lt;room&gt;.", "<h2>Denden's to handle</h2>", "A cause", `<details id="over">`} {
		next := strings.Index(all[at:], part)
		if next < 0 {
			t.Fatalf("%q is missing or out of order: %s", part, all)
		}
		at += next + len(part)
	}
	report = trouble.Report{Looked: time.Now(), Cases: []trouble.Open{mine}}
	if got := body(); !strings.Contains(got, needs) || strings.Contains(got, "to handle</h2>") {
		t.Error("only what needs the owner:", got)
	}
	report = trouble.Report{Looked: time.Now(), Stale: true, Cases: []trouble.Open{theirs}}
	if got := body(); strings.Contains(got, needs) || !strings.Contains(got, "to handle</h2>") ||
		strings.Contains(got, "Nothing that Denden notices") || !strings.Contains(got, "may be out of date") {
		t.Error("only what is Denden's:", got)
	}
	report = trouble.Report{Looked: time.Now(), Stale: true}
	if got := body(); strings.Contains(got, needs) || strings.Contains(got, "to handle</h2>") || strings.Contains(got, "Nothing that Denden notices") {
		t.Error("nobody has looked lately:", got)
	}
	// What is over is listed below, with no button.
	report = trouble.Report{Looked: time.Now(), Over: []trouble.Open{{Title: "It was broken", Task: "ask-2"}}}
	expect(http.StatusOK, "Nothing that Denden notices", `<details id="over"><summary>Over since, from the last day</summary>`,
		"It was broken", `href="/task?id=ask-2"`)
	got = httptest.NewRecorder()
	handler.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/trouble", nil))
	if strings.Contains(got.Body.String(), "/trouble/card") {
		t.Error("what is over has a button:", got.Body)
	}
	failure = errors.New("broken")
	expect(http.StatusServiceUnavailable, "Not available")
}
