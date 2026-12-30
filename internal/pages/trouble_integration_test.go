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
	expect(http.StatusOK, "has not looked for trouble yet", `href="/tasks"`)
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
	failure = errors.New("broken")
	expect(http.StatusServiceUnavailable, "Not available")
}
