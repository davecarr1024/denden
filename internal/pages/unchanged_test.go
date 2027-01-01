package pages_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
)

const (
	oneDay      = 24 * time.Hour
	failedState = taskv1.State_STATE_FAILED
)

// unchangedOf is that part of Bootstrap, as somebody with a login reads it.
func unchangedOf(t *testing.T, handler http.Handler, login string) string {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bootstrap", http.NoBody)
	if login != "" {
		request.Header.Set("Tailscale-User-Login", login)
	}
	answer := httptest.NewRecorder()
	handler.ServeHTTP(answer, request)
	_, after, found := strings.Cut(answer.Body.String(), `<section id="unchanged">`)
	section, _, _ := strings.Cut(after, "</section>")
	if answer.Code != http.StatusOK || !found || strings.Contains(answer.Body.String(), "secret") {
		t.Fatalf("status = %d, want the page and no detail:\n%s", answer.Code, answer.Body)
	}
	return section
}

func TestBootstrapSaysWhichRequestsEndedWithoutAChangeAndWhy(t *testing.T) {
	t.Parallel()
	succeeded, book := taskv1.State_STATE_SUCCEEDED, changeBook{}
	book.add(t, pastChange{id: "ask-1", state: failedState, asked: 5 * time.Hour, ended: 4 * time.Hour})
	book.tasks[0].Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE}}}
	stoppedAt := len(book.tasks)
	book.add(t, pastChange{id: "ask-2", state: succeeded, asked: 3 * time.Hour, ended: 2 * time.Hour})
	book.tasks[stoppedAt].Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, &changev1.Developed{
		Rounds: 2, End: stopped(changev1.Developed_STOPPED_ROUND_LIMIT),
	})}}
	book.add(t, pastChange{id: "pulled", state: succeeded, pull: true, asked: 3 * time.Hour, ended: 2 * time.Hour})
	book.add(t, pastChange{id: "dropped", state: taskv1.State_STATE_CANCELLED, asked: 3 * time.Hour, ended: 2 * time.Hour})
	// Asked before the week, and ended in it.
	book.add(t, pastChange{id: "slow", state: succeeded, pull: true, asked: 10 * oneDay, ended: time.Hour})
	// It ended before the week, and something below it changed since.
	book.add(t, pastChange{id: "late", state: failedState, asked: 10 * oneDay, ended: 8 * oneDay})
	book.history = append(book.history, &taskv1.Transition{Task: "late/write", At: timestamppb.New(noon)})
	book.add(t, pastChange{id: "old", state: failedState, asked: 10 * oneDay, ended: 9 * oneDay})
	again := len(book.tasks)
	book.add(t, pastChange{id: "again", state: taskv1.State_STATE_RUNNING, asked: time.Hour})
	book.tasks[again].Input = packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: "Once more.\r\nAgain: ask-1\r\n"}})
	handler := lessonPages(lessonAPI(book, lessonShelf{}))

	section := unchangedOf(t, handler, "")
	const why = "It failed: what it was asked for cannot be done."
	shows(t, section, "<h2>2 of 5 requests of the last 7 days ended without a change, and 1 was cancelled</h2>",
		`<a href="/task?id=ask-1">Words of ask-1</a>, ended <time`, why,
		"It stopped after 2 rounds: the last round that was allowed still failed the check.",
		`<a href="/task?id=again">Asked for again</a>`)
	lacks(t, section, "pulled", "dropped", "id=late", "id=old")
	if strings.Index(section, "Words of ask-2") > strings.Index(section, "Words of ask-1") || strings.Count(section, "Asked for again") != 1 {
		t.Errorf("want the latest first, and one asked again:\n%s", section)
	}
	own, _ := open(book, "/task?id=ask-1")
	shows(t, own.Body.String(), why)

	api := lessonAPI(book, lessonShelf{})
	api.Tasks = authority.ReadTasks{TaskServiceClient: api.Tasks}
	section = unchangedOf(t, authority.Entrance(authority.Only([]string{"ann"}))(lessonPages(api)), "eve")
	shows(t, section, "2 of 5 requests", "Only who may act here sees which")
	lacks(t, section, "<li", "Words of", "ask-1")
}

func TestBootstrapListsTenRequestsWithoutAChangeAndReadsOnAtTheNextView(t *testing.T) {
	t.Parallel()
	book := changeBook{}
	for i := range 41 {
		book.add(t, pastChange{id: fmt.Sprintf("r-%02d", i), state: failedState, asked: 50 * time.Hour, ended: time.Duration(i+1) * time.Hour})
	}
	for i := range 2 {
		book.add(t, pastChange{id: fmt.Sprintf("dropped-%d", i), state: taskv1.State_STATE_CANCELLED, asked: time.Hour})
	}
	handler := lessonPages(lessonAPI(book, lessonShelf{}))
	shows(t, unchangedOf(t, handler, ""), "Partial: at least 40 requests of the last 7 days ended without a change, and at least 2 were cancelled")
	section := unchangedOf(t, handler, "")
	shows(t, section, "41 of 43 requests of the last 7 days ended without a change, and 2 were cancelled", "id=r-09")
	if n := strings.Count(section, "<li"); n != 10 {
		t.Errorf("%d listed, want 10:\n%s", n, section)
	}
}

func TestBootstrapNeverSaysPartOfTheWeekAsTheWhole(t *testing.T) {
	t.Parallel()
	const partialNone = "<h2>Partial: no request without a change is among those of the last 7 days that were read</h2>"
	const partialOne = "<h2>Partial: at least 1 request of the last 7 days ended without a change</h2>"
	// Too many for the list of changes, so that the longer one is read.
	many := func(b *changeBook) {
		for i := range 201 {
			b.tasks = append(b.tasks, &taskv1.Task{Id: fmt.Sprintf("x-%d", i), Contract: "another", State: failedState})
		}
	}
	for name, test := range map[string]struct {
		state  taskv1.State
		change func(*changeBook)
		want   string
	}{
		"none":                 {state: taskv1.State_STATE_SUCCEEDED, want: "<h2>No request of the last 7 days ended without a change</h2>"},
		"a long list is away":  {state: failedState, change: func(b *changeBook) { many(b); b.failsEnded = true }, want: "cannot be read now"},
		"a full list is short": {state: failedState, change: func(b *changeBook) { many(b); b.full = true }, want: partialOne},
		"a full list reaches": {state: failedState, change: func(b *changeBook) {
			many(b)
			b.full = true
			b.history = append(b.history, &taskv1.Transition{Task: "other-999", To: failedState, At: timestamppb.New(noon.Add(-8 * oneDay))})
		}, want: "<h2>1 of 1 request of the last 7 days ended without a change</h2>"},
		"a history is not read": {state: failedState, change: func(b *changeBook) { b.failsHistory = true }, want: partialNone},
		"a tree is not read":    {state: failedState, change: func(b *changeBook) { b.failTree = true }, want: partialNone},
		// A short list of changes has the open ones, so they are not asked for.
		"open ones are not needed": {state: failedState, change: func(b *changeBook) { b.failsOpen = true }, want: "<h2>1 of 1 request of the last 7 days ended without a change</h2>"},
		"open ones are not read": {
			state: failedState, change: func(b *changeBook) { many(b); b.failsOpen = true },
			want: "<h2>1 of 1 request of the last 7 days ended without a change. Partial: not every request that asked for one again could be read</h2>",
		},
		"a result is not read": {state: taskv1.State_STATE_SUCCEEDED, change: func(b *changeBook) { b.tasks[0].Outcome = nil }, want: partialNone},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			book := changeBook{}
			book.add(t, pastChange{id: "done", state: test.state, pull: true, asked: 2 * time.Hour, ended: time.Hour})
			if test.change != nil {
				test.change(&book)
			}
			shows(t, unchangedOf(t, lessonPages(lessonAPI(book, lessonShelf{})), ""), test.want)
		})
	}
}
