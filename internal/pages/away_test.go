package pages_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/pages"
)

// away is a Knowledge or a store of views that lists nothing. It fails at once,
// or, if it hangs, only when the caller gives up.
type away struct {
	stored
	hangs bool
}

func (a away) fail(ctx context.Context) error {
	if a.hangs {
		<-ctx.Done()
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
}

func (a away) ListItems(ctx context.Context, _ *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	return nil, a.fail(ctx)
}

func (a away) ListViews(ctx context.Context, _ *connect.Request[viewv1.ListViewsRequest]) (*connect.Response[viewv1.ListViewsResponse], error) {
	return nil, a.fail(ctx)
}

func TestTheOverviewOpensWhileItsCountsCannotBeTaken(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		knowledge, views, hangs bool // What is away, and how.
		items, stored           string
	}{
		"Knowledge fails": {knowledge: true, items: "not available", stored: "1"},
		"Knowledge hangs": {knowledge: true, hangs: true, items: "not available", stored: "1"},
		"the views fail":  {views: true, items: "1", stored: "not available"},
		"the views hang":  {views: true, hangs: true, items: "1", stored: "not available"},
		"both hang":       {knowledge: true, views: true, hangs: true, items: "not available", stored: "not available"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			waits := []*taskv1.Task{{Id: "job", State: taskv1.State_STATE_READY, Human: true}}
			api := around(changing{unfinished: waits, tree: waits})
			gone := away{stored: stored{call: func() error { return nil }}, hangs: test.hangs}
			if test.knowledge {
				api.Knowledge = gone
			}
			if test.views {
				api.Views = gone
			}
			// An open page gives up on its next reading after this long.
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			answer := httptest.NewRecorder()
			pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequestWithContext(ctx, http.MethodGet, "/overview", nil))

			body := answer.Body.String()
			if ctx.Err() != nil || answer.Code != http.StatusOK || strings.Contains(body, "secret") {
				t.Fatalf("status = %d, the reader gave up: %v, want 200 in time and no detail:\n%s", answer.Code, ctx.Err(), body)
			}
			for _, want := range []string{
				`<p class="node asks" data-task="job">`,
				`>Waiting for you</a></dt><dd>1</dd>`,
				`>Knowledge items</a></dt><dd>` + test.items + `</dd>`,
				`>Stored views</a></dt><dd>` + test.stored + `</dd>`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("the page does not show %s:\n%s", want, body)
				}
			}
		})
	}
}
