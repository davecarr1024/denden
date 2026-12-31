package pages_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// unlisted is a scheduler that cannot list the open requests, or, with a root,
// not that request.
type unlisted struct {
	holding
	root string
}

func (u unlisted) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if u.root != "" && r.Msg.Root == u.root || u.root == "" && r.Msg.Progress == taskv1.Progress_PROGRESS_UNFINISHED {
		return nil, errHolding
	}
	return u.holding.List(ctx, r)
}

func TestBootstrapSaysWhatHoldsWorkBackBelowThePlans(t *testing.T) {
	t.Parallel()
	waiting := holding{}
	waiting.ready(&taskv1.Task{Id: "write", Contract: develop.WriteChange.Name}, 40)
	tried := &taskv1.Task{Id: "tried", Contract: develop.WriteChange.Name, Attempts: []*taskv1.Attempt{{Number: 1}}}
	partly := holding{}
	partly.ready(tried, 40)
	for name, test := range map[string]struct {
		api  pages.API
		want string
	}{
		"a request waits":          {around(waiting), "1 request waits for a free writer, for 40 min"},
		"nothing can be listed":    {around(unlisted{holding: waiting}), "What holds work back is not known now."},
		"a request cannot be read": {around(unlisted{holding: partly, root: "tried"}), "What holds work back is not known now."},
	} {
		answer := httptest.NewRecorder()
		pages.Handler(test.api, "denden", "", (&servertest.Logs{}).Logger()).ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bootstrap", nil))
		_, below, _ := strings.Cut(answer.Body.String(), `<section id="plans">`)
		_, section, _ := strings.Cut(below, `<section id="pace"`)
		if answer.Code != http.StatusOK || strings.Contains(section, "secret") {
			t.Errorf("%s: status = %d, want the page and no detail:\n%s", name, answer.Code, section)
		}
		expectSection(t, section, test.want)
	}
}
