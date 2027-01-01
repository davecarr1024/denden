//go:build integration

package pages_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// A title without a space wraps in the line that names the last request, so
// that the page stays as wide as a phone.
func TestALongTitleOfTheLastRequestWrapsOnAPhone(t *testing.T) {
	t.Parallel()
	title := strings.Repeat("unbroken", 10)
	done := holding{
		tasks:   []*taskv1.Task{asking(t, "old", title, taskv1.State_STATE_SUCCEEDED)},
		history: []*taskv1.Transition{{Task: "old", To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon)}},
	}
	server := httptest.NewServer(pages.Handler(around(done), "denden", "", (&servertest.Logs{}).Logger()))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/bootstrap")
	tab.Phone(390, 844)
	tab.Wait(`(() => {
		const link = document.querySelector('#pace .first a[href="/world?id=old"]');
		return !!link && link.innerText.includes("` + title + `") && link.getClientRects().length > 1 &&
			[...link.getClientRects()].every((r) => r.left >= 0 && r.right <= 390) &&
			document.documentElement.scrollWidth <= 390;
	})()`)
}
