//go:build integration

package pages_test

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// forgetting is a scheduler that can stop giving histories.
type forgetting struct {
	principled
	forgot *atomic.Bool
}

func (f forgetting) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if f.forgot.Load() {
		return nil, connect.NewError(connect.CodeUnavailable, context.Canceled)
	}
	return f.principled.History(ctx, r)
}

func TestAPrincipleIsOpenedOnAPhone(t *testing.T) {
	t.Parallel()
	knowledge := shelved(t, map[string]any{"docs/design-reviews.md": judgmentsText})
	forgot := &atomic.Bool{}
	api := around(forgetting{principled{waitedFor(t), knowledge}, forgot})
	api.Knowledge = knowledge
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)

	tab := browser.Open(t, server.URL+"/bootstrap")
	tab.Phone(360, 640)
	reach(tab, tab.Tap, "#principles > details > summary")
	const (
		line   = `#principles details[data-principle="Scalability"]`
		shown  = `document.querySelector('` + line + ` .judgment').checkVisibility()`
		within = `document.documentElement.scrollWidth <= 360 &&
			[...document.querySelectorAll("#principles *")].every((n) => !n.checkVisibility() || n.getBoundingClientRect().right <= 360)`
	)
	tab.Wait(`!` + shown + ` && ` + within)
	browser.Eval[bool](tab, `(document.querySelector('`+line+` summary').scrollIntoView({block: "center"}), true)`)
	tab.Tap(tab.Middle(line + " summary"))
	tab.Wait(shown + ` && ` + within)

	// It stays open when the page is read again and its number has changed.
	forgot.Store(true)
	tab.Wait(`document.querySelector('` + line + ` summary').innerText.includes("counted from a part") && ` + shown)
}
