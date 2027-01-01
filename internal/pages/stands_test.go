package pages_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/trouble"
)

// standingWorld has requests that wait, are in trouble, both and neither.
func standingWorld() *clocked {
	question := func(id string) *taskv1.Task {
		return &taskv1.Task{
			Id: id, Contract: "denden.testing.v1.WritingService.Review",
			State: taskv1.State_STATE_READY, Human: true, CompleteInput: &anypb.Any{},
		}
	}
	world := &clocked{}
	world.set(noon,
		running("waits"), question("waits/ask"),
		running("troubled"), running("troubled/part"), running("troubled/part/deeper"),
		running("both"), question("both/ask"),
		running("calm"),
	)
	return world
}

// worldWith is what the world says to whoever has this login, if this is what
// was noticed.
func worldWith(t *testing.T, world *clocked, login string, noticed func(context.Context) (trouble.Report, error)) string {
	t.Helper()
	api := around(world)
	api.Trouble = authority.ReadTrouble(noticed)
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", (&servertest.Logs{}).Logger()))
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/world", http.NoBody), httptest.NewRecorder()
	request.Header.Set("Tailscale-User-Login", login)
	handler.ServeHTTP(answer, request)
	if answer.Code != http.StatusOK {
		t.Fatalf("/world = %d:\n%s", answer.Code, answer.Body.String())
	}
	return answer.Body.String()
}

// cellOf is the part of the map that shows one request.
func cellOf(t *testing.T, body, root string) string {
	t.Helper()
	_, rest, found := strings.Cut(body, `data-root="`+root+`"`)
	if !found {
		t.Fatalf("%s is not on the map:\n%s", root, body)
	}
	cell, _, _ := strings.Cut(rest, "</section>")
	return cell
}

// lookFound is a report of now with these cases.
func lookFound(cases ...trouble.Open) func(context.Context) (trouble.Report, error) {
	return func(context.Context) (trouble.Report, error) {
		// A copy, since a reader's titles are taken from it.
		return trouble.Report{Looked: time.Now(), Cases: slices.Clone(cases)}, nil
	}
}

var someCases = lookFound(
	trouble.Open{Title: "A deep step is stuck", Task: "troubled/part/deeper"},
	trouble.Open{Title: "Both went wrong", Task: "both"},
	trouble.Open{Title: "Somewhere else", Task: "gone/step"},
	trouble.Open{Title: "About no task"},
)

func TestARequestThatWaitsOrIsInTroubleStandsOut(t *testing.T) {
	t.Parallel()
	body := worldWith(t, standingWorld(), "ann", someCases)

	const (
		waitsWord   = `<a class="stands" href="/for-you">Waits for you</a>`
		troubleWord = `<a class="stands" href="/trouble">In trouble</a>`
		begins      = "<template>\n    <div class=\"in-trouble\">"
		alsoWaits   = "It also waits for you"
	)
	for root, test := range map[string]struct {
		has, lacks []string
	}{
		"waits": {
			[]string{`data-stands="waits"`, waitsWord},
			[]string{troubleWord, "in-trouble"},
		},
		"troubled": {
			[]string{`data-stands="wrong"`, troubleWord, begins + "<p>A deep step is stuck</p>", `<a href="/trouble">In trouble: see Trouble →</a>`},
			[]string{waitsWord, alsoWaits},
		},
		"both": {
			[]string{`data-stands="waits"`, waitsWord, begins + "<p>Both went wrong</p>", "In trouble: see Trouble", alsoWaits},
			[]string{troubleWord},
		},
		"calm": {nil, []string{"data-stands", `class="stands"`, "in-trouble"}},
	} {
		cell := cellOf(t, body, root)
		// A screen reader says the name and the counts as two words.
		if !strings.Contains(cell, ` <span class="counts">`) {
			t.Errorf("%s: no space before the counts:\n%s", root, cell)
		}
		for _, part := range test.has {
			if !strings.Contains(cell, part) {
				t.Errorf("%s: want %q:\n%s", root, part, cell)
			}
		}
		for _, part := range test.lacks {
			if strings.Contains(cell, part) {
				t.Errorf("%s: do not want %q:\n%s", root, part, cell)
			}
		}
	}
	// The inspector of each of its tasks says it.
	if got := strings.Count(cellOf(t, body, "troubled"), "<p>A deep step is stuck</p>"); got != 3 {
		t.Errorf("%d tasks say the case, want 3", got)
	}
	for _, not := range []string{"Somewhere else", "About no task", "All is well."} {
		if strings.Contains(body, not) {
			t.Errorf("do not want %q:\n%s", not, body)
		}
	}
}

func TestNothingIsInTroubleOrWellByAReportThatSaysNothingOfNow(t *testing.T) {
	t.Parallel()
	calm := func() *clocked {
		world := &clocked{}
		world.set(noon, running("job"))
		return world
	}
	const unknown = "Whether anything is in trouble is not known."
	if body := worldWith(t, calm(), "ann", lookFound()); !strings.Contains(body, "All is well.") || strings.Contains(body, unknown) {
		t.Errorf("a look that found nothing does not say that all is well:\n%s", body)
	}
	if body := worldWith(t, calm(), "ann", lookFound(trouble.Open{Title: "Stuck", Task: "job"})); strings.Contains(body, "All is well.") {
		t.Errorf("a request in trouble is called well:\n%s", body)
	}
	stuck := []trouble.Open{{Title: "Stuck", Task: "job"}}
	for name, noticed := range map[string]func(context.Context) (trouble.Report, error){
		"unreadable": func(context.Context) (trouble.Report, error) {
			return trouble.Report{Cases: stuck}, errors.New("no report")
		},
		"out of date": func(context.Context) (trouble.Report, error) {
			return trouble.Report{Stale: true, Cases: stuck}, nil
		},
	} {
		body := worldWith(t, calm(), "ann", noticed)
		if !strings.Contains(body, unknown) {
			t.Errorf("%s: want %q:\n%s", name, unknown, body)
		}
		for _, not := range []string{"data-stands", `class="stands"`, "in-trouble", "All is well."} {
			if strings.Contains(body, not) {
				t.Errorf("%s: do not want %q:\n%s", name, not, body)
			}
		}
	}
}

func TestAReaderSeesThatARequestIsInTroubleAndNotWhy(t *testing.T) {
	t.Parallel()
	body := worldWith(t, standingWorld(), "eve", someCases)

	cell := cellOf(t, body, "troubled")
	for _, part := range []string{`data-stands="wrong"`, ">In trouble</a>", `<div class="in-trouble"><p>` + authority.Hidden + "</p>"} {
		if !strings.Contains(cell, part) {
			t.Errorf("want %q:\n%s", part, cell)
		}
	}
	for _, not := range []string{"A deep step is stuck", "Both went wrong"} {
		if strings.Contains(body, not) {
			t.Errorf("a reader sees %q:\n%s", not, body)
		}
	}
}
