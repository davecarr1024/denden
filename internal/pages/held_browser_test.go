//go:build integration

package pages_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// heldSite is a site with one request, "job", whose pages know of holds.
func heldSite(t *testing.T) (*site, pages.API) {
	t.Helper()
	s := newSite(t, time.Minute)
	s.submit(nil, "job", tt.Look("rail"))
	return s, pages.API{Tasks: s.tasks, Knowledge: s.items, Views: s.views,
		Plans: plans.NewService(dbtest.New(t), slog.New(slog.DiscardHandler)), Holdings: s.tasks.Holdings}
}

// pageFor is what a page says to whoever has this login.
func pageFor(t *testing.T, api pages.API, login, path string) (int, string) {
	t.Helper()
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody), httptest.NewRecorder()
	request.Header.Set("Tailscale-User-Login", login)
	handler.ServeHTTP(answer, request)
	body, err := io.ReadAll(answer.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer.Code, string(body)
}

func TestTheMapSaysThatARequestIsHeld(t *testing.T) {
	s, api := heldSite(t)
	s.claim("worker")
	s.must(s.tasks.Hold(t.Context(), "job", 0, "ann"))

	_, own := pageFor(t, api, "ann", "/world")
	shows(t, own, "Held by ann since <time")
	_, read := pageFor(t, api, "eve", "/world")
	shows(t, read, "Held by … since <time", "Held, one step still finishing")

	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)
	for name, phone := range map[string]bool{"phone": true, "desktop": false} {
		t.Run(name, func(t *testing.T) {
			tab := browser.Open(t, server.URL+"/world")
			if phone {
				tab.Phone(390, 844)
			} else {
				tab.Resize(1280, 800)
			}
			// The word is there, large enough to read, and on the screen.
			tab.Wait(`(() => {
				const word = document.querySelector(".region.placed h2 .held");
				if (!word || word.textContent !== "Held, one step still finishing") return false;
				word.scrollIntoView({block: "nearest", inline: "nearest"});
				const at = word.getBoundingClientRect();
				const seen = document.elementFromPoint(at.left + at.width / 2, at.top + at.height / 2);
				return at.height >= 8 && at.left >= 0 && at.right <= innerWidth && !!seen && word.closest("h2").contains(seen);
			})()`)
		})
	}
}

func TestForYouListsARequestThatHasBeenHeldForADay(t *testing.T) {
	s, api := heldSite(t)
	s.must(s.tasks.Hold(t.Context(), "job", 0, "ann"))
	var age time.Duration // How much older the hold is said to be than it is.
	api.Holdings = func(ctx context.Context) (map[string][]scheduler.Holding, error) {
		holds, err := s.tasks.Holdings(ctx)
		for _, of := range holds {
			for i := range of {
				of[i].At = of[i].At.Add(-age)
			}
		}
		return holds, err
	}
	needs := func() int { return pages.Needs(s.tasks, nil, api.Holdings)(t.Context()).Questions }
	const listed = `<a href="/world?id=job">`

	age = 23 * time.Hour
	if _, body := pageFor(t, api, "ann", "/for-you"); strings.Contains(body, listed) || needs() != 0 {
		t.Errorf("listed before a day:\n%s", body)
	}
	_, overview := pageFor(t, api, "ann", "/overview")
	shows(t, overview, "Only held requests are open: 1 request is held.")
	_, world := pageFor(t, api, "ann", "/world")
	shows(t, world, "1 request is held.")
	if status, body := pageFor(t, api, "ann", "/bootstrap"); status != http.StatusOK || strings.Contains(body, "Nothing is asked of Denden") {
		t.Errorf("/bootstrap = %d:\n%s", status, body)
	}

	age = 25 * time.Hour
	_, body := pageFor(t, api, "ann", "/for-you")
	shows(t, body, listed, "Held for 25 h 0 min.", "<title>(1) For you</title>")
	if got := needs(); got != 1 {
		t.Errorf("what needs the owner = %d, want the held request", got)
	}

	hold, err := s.tasks.Holding(t.Context(), "job")
	s.must(err)
	s.must(s.tasks.GoOn(t.Context(), "job", hold.Number, "ann"))
	if _, body := pageFor(t, api, "ann", "/for-you"); strings.Contains(body, listed) || needs() != 0 {
		t.Errorf("still listed after it went on:\n%s", body)
	}
	// The time for which it was held is still known to what holds work back.
	_, overview = pageFor(t, api, "ann", "/overview")
	if strings.Contains(overview, "Only held requests are open") {
		t.Errorf("still said to be held:\n%s", overview)
	}
}

// noRoots cannot list the unfinished requests.
type noRoots struct{ *scheduler.Service }

func (n noRoots) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.Progress == taskv1.Progress_PROGRESS_UNFINISHED {
		return nil, errors.New("broken")
	}
	return n.Service.List(ctx, r)
}

func TestHoldsThatCannotBeReadAreNotTakenForNone(t *testing.T) {
	s, api := heldSite(t)
	api.Holdings = func(context.Context) (map[string][]scheduler.Holding, error) { return nil, errors.New("broken") }
	for _, path := range []string{"/world", "/for-you"} {
		if status, _ := pageFor(t, api, "ann", path); status != http.StatusServiceUnavailable {
			t.Errorf("%s = %d, want it to say that it cannot be read", path, status)
		}
	}
	for _, path := range []string{"/overview", "/bootstrap"} {
		_, body := pageFor(t, api, "ann", path)
		shows(t, body, "What holds work back is not known now.")
	}
	_, story := pageFor(t, api, "ann", "/task?id=job")
	shows(t, story, "Whether a wait was a hold is not known now.")
	if !pages.Needs(s.tasks, nil, api.Holdings)(t.Context()).QuestionsUnknown {
		t.Error("counted without knowing what is held")
	}
	one := func(context.Context) (map[string][]scheduler.Holding, error) {
		return map[string][]scheduler.Holding{"job": {{Number: 1}}}, nil
	}
	if !pages.Needs(noRoots{s.tasks}, nil, one)(t.Context()).QuestionsUnknown {
		t.Error("counted without knowing which requests are unfinished")
	}
}
