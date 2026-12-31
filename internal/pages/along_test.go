//go:build integration

package pages_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestTheBoxShowsWhatGoesAlong(t *testing.T) {
	builtFrom(t)
	s := asked(t, "first")
	s.submit(nil, "job", tt.Look("rail"))
	along := func(address, shown string) []string {
		return []string{`name="page" value="` + address + `"`, "Goes along as context: the page " + shown}
	}
	for path, want := range map[string][]string{
		"/task?id=job&more=x": along("/task?id=job", "Task · job · “"),
		"/decision?id=first":  along("/decision?id=first", "Decision · first · “"),
		"/for-you?id=first":   along("/for-you?id=first", "Decision · first · “"),
		"/overview":           along("/overview", "Overview</p>"),
		"/world?id=job":       along("/world", "World</p>"),
	} {
		s.expect(path, http.StatusOK, want...)
	}
	// What is not there is named by its address alone.
	s.expect("/task?id=missing", http.StatusNotFound, along("/task?id=missing", "Task · missing</p>")...)
	s.expect("/item?name=notes%2Fbell", http.StatusNotFound, along("/item?name=notes%2Fbell", "Item · notes/bell</p>")...)
}

// shownAlong is true once the box shows that the page of the task goes along.
const shownAlong = `(() => { const line = document.querySelector("#request .along .why");
	return !!line && line.checkVisibility() && line.textContent.includes("the page Task · job") })()`

func TestTheBoxSendsThePageByTouchAndByMouse(t *testing.T) {
	builtFrom(t)
	for name, phone := range map[string]bool{"a phone": true, "a desktop": false} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			s.submit(nil, "job", tt.Look("rail"))
			tab := browser.Open(t, s.URL+"/task?id=job")
			use := tab.Click
			if phone {
				tab.Phone(390, 844)
				use = tab.Tap
				tab.Wait(slim)
				use(tab.Middle(requestButton))
				tab.Wait(boxOpen + ` && document.activeElement.name === "wish"`)
			} else {
				tab.Resize(1440, 900)
				tab.Wait(`document.querySelector("#request textarea").checkVisibility()`)
				use(tab.Middle("#request textarea"))
			}
			tab.Wait(shownAlong)
			writeRequest(tab, "Ring this less.")
			tab.Wait(shownAlong)
			use(tab.Middle("#request button"))
			tab.Arrives("/for-you")

			listed, err := s.tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
			s.must(err)
			var sent []*proposalv1.Page
			for _, made := range listed.Msg.Tasks {
				request := &proposalv1.ProposeRequest{}
				if made.Id != "job" && made.Input.UnmarshalTo(request) == nil {
					sent = append(sent, request.Page)
				}
			}
			if len(sent) != 1 || sent[0].GetAddress() != "/task?id=job" || sent[0].GetName() == "" {
				t.Errorf("sent the pages %s", fmt.Sprint(sent))
			}
		})
	}
}

// A decision that is answered in place leaves For you in its stead.
func TestTheBoxFollowsAPageThatChangesInPlace(t *testing.T) {
	builtFrom(t)
	s := asked(t, "first")
	tab := browser.Open(t, s.URL+"/for-you?id=first")
	tab.Resize(1440, 900)
	const page = `document.querySelector("#request [name=page]").value`
	tab.Wait(page + ` === "/for-you?id=first"`)
	browser.Eval[bool](tab, `(document.querySelector('button[name="choice"]').scrollIntoView({block: "center"}), true)`)
	tab.Click(tab.Middle(`button[name="choice"]`))
	tab.Wait(`location.search === "" && ` + page + ` === "/for-you"`)
}
