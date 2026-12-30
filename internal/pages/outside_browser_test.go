//go:build integration

package pages_test

import (
	"context"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// moreArrives is a scheduler on which a second decision can come to wait.
type moreArrives struct {
	checked
	more   *atomic.Bool
	second *taskv1.Task
}

func (m moreArrives) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	response, err := m.checked.List(ctx, r)
	if err == nil && r.Msg.WaitingForPerson && m.more.Load() {
		response.Msg.Tasks = append(response.Msg.Tasks[:len(response.Msg.Tasks):len(response.Msg.Tasks)], m.second)
	}
	return response, err
}

func TestAnEntryThatWaitsOpensByHandAndStaysOpen(t *testing.T) {
	t.Parallel()
	for name, phone := range map[string]bool{"a phone": true, "a desktop": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			knowledge := standingOf(t, standingText)
			tasks := moreArrives{
				checked: checked{changing{tree: []*taskv1.Task{waitingDecision(t, "ask")}}, knowledge},
				more:    &atomic.Bool{}, second: waitingDecision(t, "next"),
			}
			api := around(tasks)
			api.Knowledge = knowledge
			server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
			t.Cleanup(server.Close)
			tab := browser.Open(t, server.URL+"/for-you")
			if phone {
				tab.Phone(390, 844)
			} else {
				tab.Resize(1280, 800)
			}
			browser.Eval[bool](tab, `(document.querySelector("#outside summary").scrollIntoView({block: "center"}), true)`)
			if at := tab.Middle("#outside summary"); phone {
				tab.Tap(at)
			} else {
				tab.Click(at)
			}
			const opened = `document.querySelector("#outside details").open && document.querySelector("#outside details p").checkVisibility()`
			tab.Wait(opened)
			if browser.Eval[bool](tab, `document.documentElement.scrollWidth > innerWidth`) {
				t.Error("the page is wider than the window")
			}
			// The page takes a new reading, and what was opened stays so.
			tasks.more.Store(true)
			tab.Wait(`document.querySelectorAll("#open article").length === 2`)
			tab.Wait(opened + ` && document.querySelectorAll("#outside details[open]").length === 1`)
		})
	}
}
