//go:build integration

package pages_test

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/publish"
	reviewing "github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func TestAPhoneShowsWhatCostTimeAndOpensWhatWouldHelp(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.since("ask", 3*time.Hour, true)
	h.since("too", time.Hour, true)
	server := httptest.NewServer(pages.Handler(around(h), "denden", "", (&servertest.Logs{}).Logger()))
	t.Cleanup(server.Close)

	tab := browser.Open(t, server.URL+"/bootstrap")
	tab.Phone(390, 844)
	tab.Wait(`(() => {
		const lost = document.querySelector("#pace .lost");
		return !!lost && lost.textContent.includes("Time lost in the last 24 hours, added up over all requests") &&
			lost.textContent.includes("you: 4 h 0 min in 2 requests, about 2 h 0 min each") &&
			lost.textContent.includes("Nothing was asked for 21 h 0 min of these 24 hours.") &&
			document.documentElement.scrollWidth <= innerWidth &&
			[...lost.querySelectorAll("*")].every((n) => n.scrollWidth <= n.clientWidth || n.clientWidth === 0);
	})()`)
	reach(tab, tab.Tap, `#pace .advice a[href="/for-you"]`)
	tab.Arrives("/for-you")
}

func TestAPhoneShowsWhatHoldsWorkBackWithoutScrolling(t *testing.T) {
	t.Parallel()
	h := holding{}
	text, err := anypb.New(&changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{
		Text: "Add a made-up page with a rather long name that no phone can show in one line",
	}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		h.ready(&taskv1.Task{Id: fmt.Sprintf("write-%d", i), Contract: develop.WriteChange.Name, Input: text}, 40)
	}
	for i := range 2 {
		h.ready(&taskv1.Task{Id: fmt.Sprintf("review-%d", i), Contract: reviewing.FindDefects.Name, Input: text}, 20)
	}
	h.ready(&taskv1.Task{Id: "ask", Human: true, Input: text}, 90)
	h.ready(&taskv1.Task{Id: "plan", MonthlyHeldMicrodollars: 1, NotBefore: timestamppb.New(noon.AddDate(0, 0, 1)), Input: text}, 30)
	h.ready(&taskv1.Task{Id: "publish", Contract: publish.PublishChange.Name, Input: text}, 3)
	api := around(h)
	server := httptest.NewServer(pages.Handler(api, "denden", "", (&servertest.Logs{}).Logger()))
	t.Cleanup(server.Close)

	tab := browser.Open(t, server.URL+"/overview")
	tab.Resize(390, 844)
	tab.Wait(`(() => {
		const section = document.getElementById("pace"), stats = document.querySelector(".stats");
		return !!section && scrollY === 0 && section.querySelectorAll(".cause").length === 5 &&
			section.getBoundingClientRect().bottom <= innerHeight &&
			section.getBoundingClientRect().bottom <= stats.getBoundingClientRect().top &&
			section.scrollWidth <= section.clientWidth;
	})()`)
}
