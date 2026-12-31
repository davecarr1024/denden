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

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// steeredSite is heldSite with the handler of acts on a request, and "Who did what".
// Only ann may act. The server takes every visitor for whoever has the login.
func steeredSite(t *testing.T) (s *site, entrance http.Handler, as func(login string) string) {
	t.Helper()
	s, api := heldSite(t)
	api.Holding = s.tasks.Holding
	log := slog.New(slog.DiscardHandler)
	acts := authority.Acts{Pool: dbtest.New(t), Log: log}
	mux := http.NewServeMux()
	mux.Handle("POST "+stop.RequestPath, authority.People(stop.RequestHandler(s.tasks, acts.Record, log),
		"", func(context.Context, authority.Act) {}))
	mux.Handle("GET "+authority.ActsPath, acts)
	mux.Handle("/", pages.Handler(api, "denden", "", nil))
	entrance = authority.Entrance(authority.Only([]string{"ann"}))(mux)
	as = func(login string) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("Tailscale-User-Login", login)
			entrance.ServeHTTP(w, r)
		}))
		t.Cleanup(server.Close)
		return server.URL
	}
	return s, entrance, as
}

// send sends a form about a request, and returns the status. A login of "" is a worker's
// address, where nothing names a person.
func send(t *testing.T, entrance http.Handler, login, from, form string) int {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, stop.RequestPath, strings.NewReader(form))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Sec-Fetch-Site", from)
	answer := httptest.NewRecorder()
	if login == "" {
		stop.RequestHandler(nil, nil, slog.New(slog.DiscardHandler)).ServeHTTP(answer, request)
	} else {
		request.Header.Set("Tailscale-User-Login", login)
		entrance.ServeHTTP(answer, request)
	}
	return answer.Code
}

// atHand is JavaScript that brings what a selector names into view, and says whether
// it is what a click or a tap in its middle reaches.
func atHand(selector string) string {
	return `(() => {
		const found = document.querySelector('` + selector + `');
		if (!found) return false;
		found.scrollIntoView({block: "center", inline: "nearest"});
		const at = found.getBoundingClientRect();
		return at.width > 0 && found.contains(document.elementFromPoint(at.x + at.width / 2, at.y + at.height / 2));
	})()`
}

func TestAPersonHoldsStopsAndLetsARequestGoOnFromThePanel(t *testing.T) {
	for name, phone := range map[string]bool{"phone": true, "desktop": false} {
		t.Run(name, func(t *testing.T) {
			s, _, as := steeredSite(t)
			s.submit(nil, "other", tt.Look("tea"))
			url := as("ann")
			tab := browser.Open(t, url+"/world")
			tab.ReduceMotion()
			if phone {
				tab.Phone(390, 844)
			} else {
				tab.Resize(1280, 800)
			}
			// use taps or clicks what a selector names, once it is what is there.
			use := func(selector string) {
				t.Helper()
				tab.Wait(atHand(selector))
				if phone {
					tab.Tap(tab.Middle(selector))
				} else {
					tab.Click(tab.Middle(selector))
				}
			}
			const (
				job    = `.point.placed[data-task="job"] .shape`
				shut   = `body > aside [data-panel="close"]`
				toStop = `#inspect [data-stop]`
				end    = `#inspect .steer button[value="cancel"]`
			)
			hidden := `document.querySelector('` + end + `')?.hidden === true`
			shown := `document.querySelector('` + end + `')?.hidden === false`
			use(job)

			use(`#inspect button[value="hold"]`)
			tab.Wait(`document.querySelector('.region[data-root="job"] h2 .held')?.textContent === "Held"`)
			use(`#inspect button[value="go-on"]`)
			tab.Wait(`!document.querySelector('.region[data-root="job"] h2 .held') && !!document.querySelector('#inspect button[value="hold"]')`)

			// One tap changes nothing, also after new readings.
			use(toStop)
			tab.Wait(shown)
			tab.NextRead()
			tab.NextRead()
			tab.Wait(shown)
			if got := s.stored("job"); got == taskv1.State_STATE_CANCELLED {
				t.Fatal("one tap cancelled the request")
			}
			// Selecting something else drops it.
			use(shut)
			use(job)
			tab.Wait(hidden)

			use(toStop)
			use(end)
			tab.Wait(`!!document.querySelector('.point[data-task="job"][data-look="cancelled"]') && !document.querySelector('#inspect .steer')`)
			if got := s.stored("job"); got != taskv1.State_STATE_CANCELLED {
				t.Errorf("job = %v, want it cancelled", got)
			}
			if got := s.stored("other"); got == taskv1.State_STATE_CANCELLED {
				t.Error("the other request was cancelled too")
			}

			tab = browser.Open(t, url+authority.ActsPath)
			tab.Wait(`["Hold", "Go on", "Stop this request"].every(what =>
				[...document.querySelectorAll("tr")].some(row => row.cells[1].textContent === "ann" &&
					row.cells[2].textContent === what && row.cells[3].textContent === "job"))`)
		})
	}
}

func TestALostAnswerIsSaidInThePanel(t *testing.T) {
	_, entrance, _ := steeredSite(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Tailscale-User-Login", "ann")
		if r.Method != http.MethodPost {
			entrance.ServeHTTP(w, r)
			return
		}
		// The act is taken, and its answer does not arrive.
		entrance.ServeHTTP(httptest.NewRecorder(), r)
		panic(http.ErrAbortHandler)
	}))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/world")
	tab.Resize(1280, 800)
	tab.ReduceMotion()
	// The inspector holds its buttons also while it is closed, so each is clicked only
	// once the map rests and the button is what is there.
	const (
		job  = `.point.placed[data-task="job"] .shape`
		hold = `#inspect button[value="hold"]`
	)
	tab.Wait(rested + ` && ` + atHand(job))
	tab.Click(tab.Middle(job))
	tab.Wait(inspectorShown + ` && ` + rested + ` && ` + atHand(hold))
	tab.Click(tab.Middle(hold))
	tab.Wait(`document.querySelector("#inspect .said")?.textContent.includes("may not have been taken") &&
		!!document.querySelector('#inspect button[value="go-on"]')`)
}

func TestOnlyAPersonWhoMayActDoesAnythingWithARequest(t *testing.T) {
	s, entrance, as := steeredSite(t)

	tab := browser.Open(t, as("eve")+"/world")
	tab.Wait(`!!document.querySelector(".point.placed")`)
	tab.Wait(`[...document.querySelectorAll(".point template")].every(t => !t.content.querySelector("button, form"))`)

	for name, one := range map[string]struct {
		login, from, form string
		want              int
	}{
		"a worker":       {"", "same-origin", "id=job&act=cancel", http.StatusForbidden},
		"a reader":       {"eve", "same-origin", "id=job&act=cancel", http.StatusForbidden},
		"another origin": {"ann", "cross-site", "id=job&act=cancel", http.StatusForbidden},
		"no request":     {"ann", "same-origin", "act=cancel", http.StatusBadRequest},
		"a step":         {"ann", "same-origin", "id=job/step&act=cancel", http.StatusBadRequest},
		"no act":         {"ann", "same-origin", "id=job", http.StatusBadRequest},
		"unknown":        {"ann", "same-origin", "id=none&act=cancel", http.StatusNotFound},
		"nothing held":   {"ann", "same-origin", "id=job&act=go-on&seen=1", http.StatusConflict},
		"nothing open":   {"ann", "same-origin", "id=none&act=hold", http.StatusConflict},
	} {
		if got := send(t, entrance, one.login, one.from, one.form); got != one.want {
			t.Errorf("%s = %d, want %d", name, got, one.want)
		}
	}
	if got := s.stored("job"); got == taskv1.State_STATE_CANCELLED {
		t.Error("a refused send cancelled the request")
	}
}

func TestASendThatComesTwiceDoesNothingMore(t *testing.T) {
	s, entrance, as := steeredSite(t)
	for _, one := range []struct {
		form string
		want int
	}{
		{"id=job&act=hold&seen=0", http.StatusNoContent},
		{"id=job&act=hold&seen=0", http.StatusNoContent},
		{"id=job&act=go-on&seen=1", http.StatusNoContent},
		{"id=job&act=go-on&seen=1", http.StatusConflict},
		{"id=job&act=hold&seen=0", http.StatusConflict},
		{"id=job&act=cancel", http.StatusNoContent},
		{"id=job&act=cancel", http.StatusNoContent},
	} {
		if got := send(t, entrance, "ann", "same-origin", one.form); got != one.want {
			t.Errorf("%s = %d, want %d", one.form, got, one.want)
		}
	}
	held, err := s.tasks.Held(t.Context(), "job")
	s.must(err)
	if held {
		t.Error("a late send held the request anew")
	}
	tab := browser.Open(t, as("ann")+authority.ActsPath)
	tab.Wait(`document.querySelectorAll("td time").length === 3`)
}

// noHold cannot place a hold.
type noHold struct{ *scheduler.Service }

func (noHold) HoldAnew(context.Context, string, int64, string) (bool, error) {
	return false, errors.New("broken")
}

func TestWhatCannotBeDoneOrReadIsSaid(t *testing.T) {
	s, api := heldSite(t)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, stop.RequestPath, strings.NewReader("id=job&act=hold"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Sec-Fetch-Site", "same-origin")
	answer := httptest.NewRecorder()
	log := slog.New(slog.DiscardHandler)
	authority.Entrance(authority.Anyone)(stop.RequestHandler(noHold{s.tasks}, nil, log)).ServeHTTP(answer, request)
	if answer.Code != http.StatusServiceUnavailable {
		t.Errorf("a failed hold = %d", answer.Code)
	}

	api.Holding = func(context.Context, string) (scheduler.Holding, error) {
		return scheduler.Holding{}, errors.New("broken")
	}
	if status, _ := pageFor(t, api, "ann", "/world"); status != http.StatusServiceUnavailable {
		t.Errorf("/world = %d, want it to say that it cannot be read", status)
	}
}
