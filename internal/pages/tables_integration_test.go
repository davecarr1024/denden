//go:build integration

package pages_test

import (
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestEveryPartOfDendenHasATable(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	for path, words := range map[string]string{
		"/overview": "Nothing.", "/tasks": "None yet.", "/execution": "No attempts yet.", "/knowledge": "Nothing is known yet.", "/views": "No views yet.",
	} {
		s.expect(path, http.StatusOK, words)
	}

	s.submit(nil, "plan", tt.Look("rail"))
	plan := s.claim("ann")
	s.submit(plan, "facts", tt.Look("<b>sea</b>"))
	s.submit(plan, "ask", tt.Review("draft"))
	facts := s.claim("bob")
	value, err := anypb.New(tt.Note("twelve <i>trains</i>"))
	s.must(err)
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{Lease: facts, Result: &taskv1.FinishRequest_Value{Value: value}}))
	s.must(err)
	for replaces, text := range []string{"first <text>", "second"} {
		_, err = s.items.PutVersion(t.Context(), connect.NewRequest(knowledgetest.Request("facts/rail", int32(replaces), text, knowledgetest.Link("about", "rail"))))
		s.must(err)
	}

	s.expect("/overview", http.StatusOK,
		`Waiting for you</a></dt><dd>1<`, `Running</a></dt><dd>1<`, `Waiting</a></dt><dd>0<`, `Open requests</a></dt><dd>1<`,
		`Knowledge items</a></dt><dd>1<`, `Stored views</a></dt><dd>1<`)
	s.expect("/tasks", http.StatusOK, "plan/facts", "succeeded", "plan/ask", "waits for you", "by pen on ann; unfinished below it: ask")
	s.expect("/execution", http.StatusOK, "ann", "bob", "pen v2", "running")
	s.expect("/knowledge", http.StatusOK, "/item?name=facts%2Frail&amp;version=2", "https://example.com/source at abc123")
	s.expect("/item?name=facts%2Frail&version=1", http.StatusOK, "Version 1,", "first &lt;text&gt;", "about rail")
	s.expect("/item?name=facts%2Frail", http.StatusOK, "Version 2,", "second")
	s.expect("/item?name=missing", http.StatusNotFound, "There is no such item.")
	s.expect("/views", http.StatusOK, `data-view="1"`, "Look v1", "pen v2", "not retired")
	s.expect("/view?id=1", http.StatusOK, "twelve &lt;i&gt;trains", "&lt;b&gt;sea")
	s.expect("/view?id=2", http.StatusNotFound, "There is no such view.")
	_, err = s.views.RetireView(t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: 1, Reason: "it was wrong"}))
	s.must(err)
	s.expect("/views", http.StatusOK, "it was wrong")
}

func TestAnOpenTableFollowsTheWork(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL+"/execution")
	tab.Wait(`document.body.innerText.includes("No attempts yet") && document.querySelector("nav [aria-current]").innerText === "Execution"`)
	s.submit(nil, "plan", tt.Look("rail"))
	s.claim("ann")
	tab.Wait(`document.querySelector('#workers [data-worker="ann"]')?.textContent.includes("plan") && !!document.querySelector("#runs .lit")`)
	s.broken.Store(true)
	tab.Wait(`document.body.classList.contains("old")`)
}
