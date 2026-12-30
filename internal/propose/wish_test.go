//go:build integration

package propose_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"connectrpc.com/connect"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

const wishedAt = "0123456789abcdef0123456789abcdef01234567"

// send sends a form of a wish to a handler of its own, as a browser would, and returns
// the status, where it leads, and what it says.
func send(t *testing.T, handler http.Handler, from, form string) (int, string, string) {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, propose.WishPath, strings.NewReader(form))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Sec-Fetch-Site", from)
	answer := httptest.NewRecorder()
	handler.ServeHTTP(answer, request)
	return answer.Code, answer.Header().Get("Location"), answer.Body.String()
}

func wishForm(key, wish string) string { return url.Values{"key": {key}, "wish": {wish}}.Encode() }

func TestAWishStartsOneProposal(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	handler := propose.WishHandler(server.Tasks, wishedAt, server.Logs.Logger())
	key := propose.NewWishKey()
	if other := propose.NewWishKey(); other == key {
		t.Fatalf("two forms have the key %s", key)
	}

	for range 2 {
		if status, to, said := send(t, handler, "same-origin", wishForm(key, " A quieter ring,\r\nby night. ")); status != http.StatusSeeOther || to != "/for-you?sent="+key {
			t.Fatalf("got %d to %q: %s", status, to, said)
		}
	}
	if status, _, said := send(t, handler, "same-origin", wishForm(key, "Another wish.")); status != http.StatusConflict || !strings.Contains(said, "sent before") {
		t.Errorf("another wish under the same key gave %d: %s", status, said)
	}
	// The same form, sent again to an upgraded server, finds its wish taken.
	upgraded := propose.WishHandler(server.Tasks, strings.Repeat("f", 40), server.Logs.Logger())
	if status, to, said := send(t, upgraded, "same-origin", wishForm(key, "A quieter ring,\nby night.")); status != http.StatusSeeOther || to != "/for-you?sent="+key {
		t.Errorf("after an upgrade, got %d to %q: %s", status, to, said)
	}

	listed, err := server.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Msg.Tasks) != 1 {
		t.Fatalf("there are %d requests, want 1", len(listed.Msg.Tasks))
	}
	got, asked := listed.Msg.Tasks[0], &proposalv1.ProposeRequest{}
	if err := got.Input.UnmarshalTo(asked); err != nil {
		t.Fatal(err)
	}
	if got.Id != key || got.Contract != propose.Propose.Name || got.CapMicrodollars != 2_000_000 ||
		asked.Wish != "A quieter ring,\nby night." || asked.Repository.GetName() != project.Repository || asked.Repository.GetCommit() != wishedAt {
		t.Errorf("got the request %v with %v", got, asked)
	}

	// The longest wish, with line breaks that a browser sends as two bytes each.
	longest := strings.Repeat("a\r\n", 1999) + "bc"
	if status, _, said := send(t, handler, "same-origin", wishForm(propose.NewWishKey(), longest)); status != http.StatusSeeOther {
		t.Errorf("a wish of 4000 bytes gave %d: %s", status, said)
	}
}

// unasked fails the test if anything is submitted, because it has no server.
type unasked struct {
	taskv1connect.TaskServiceClient
}

func TestAWishThatIsRefusedStartsNothing(t *testing.T) {
	t.Parallel()
	logs, key := &servertest.Logs{}, propose.NewWishKey()
	for _, test := range []struct {
		name, commit, from, form string
		status                   int
		says                     string
	}{
		{"from elsewhere", wishedAt, "cross-site", wishForm(key, "A wish."), http.StatusForbidden, "own page"},
		{"from nowhere", wishedAt, "", wishForm(key, "A wish."), http.StatusForbidden, "own page"},
		{"unreadable", wishedAt, "same-origin", "wish=%zz", http.StatusBadRequest, "could not read"},
		{"too large to read", wishedAt, "same-origin", wishForm(key, strings.Repeat("a", 70<<10)), http.StatusBadRequest, "could not read"},
		{"no commit", build.Unknown, "same-origin", wishForm(key, "A wish."), http.StatusBadRequest, "which commit"},
		{"a chosen name", wishedAt, "same-origin", wishForm("docs-1", "A wish."), http.StatusBadRequest, "not a form"},
		{"a step's name", wishedAt, "same-origin", wishForm(propose.StepKey(key, 1), "A wish."), http.StatusBadRequest, "not a form"},
		{"empty", wishedAt, "same-origin", wishForm(key, " \r\n "), http.StatusBadRequest, "empty"},
		{"too long", wishedAt, "same-origin", wishForm(key, strings.Repeat("a", 4001)), http.StatusBadRequest, "at most 4000 bytes"},
	} {
		status, _, said := send(t, propose.WishHandler(unasked{}, test.commit, logs.Logger()), test.from, test.form)
		if status != test.status || !strings.Contains(said, test.says) {
			t.Errorf("%s gave %d: %s", test.name, status, said)
		}
	}
}

// unanswering is a server whose answer is lost.
type unanswering struct {
	taskv1connect.TaskServiceClient
}

func (unanswering) Submit(context.Context, *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost"))
}

func TestAFailureIsLoggedWithoutTheWish(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	status, _, said := send(t, propose.WishHandler(unanswering{}, wishedAt, logs.Logger()), "same-origin", wishForm(propose.NewWishKey(), "my private wish"))
	if status != http.StatusServiceUnavailable || !strings.Contains(said, "Reload this page") {
		t.Errorf("got %d: %s", status, said)
	}
	logs.Wait(t, "a request was not taken", nil)
	if strings.Contains(logs.String(), "private") {
		t.Errorf("the log has the wish: %s", logs)
	}
}
