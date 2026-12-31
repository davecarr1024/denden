//go:build integration

package pages_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func ringing() *decisionv1.Brief {
	return &decisionv1.Brief{
		Title: "Hear about <decisions>", Summary: "Your phone rings when something waits.", Reply: "It costs nothing.",
		Facts:    []*decisionv1.Fact{{Label: "Risk", Value: "Low", Level: decisionv1.Level_LEVEL_LOW}, {Label: "For you to do", Value: "Tap Allow once"}},
		Stages:   []*decisionv1.Stage{{Label: "A question waits"}, {Label: "Your phone rings", New: true}, {Label: "You decide in Den"}},
		Sections: []*decisionv1.Section{{Heading: "The changes", Text: "One after another.", Details: []*decisionv1.Detail{{Title: "Ring", Text: "Make it ring."}}}},
		Links: []*decisionv1.Link{
			{Label: "The plan", Target: &decisionv1.Link_Url{Url: "https://a.example/plan"}},
			{Label: "The work", Target: &decisionv1.Link_Task{Task: "other"}},
			{Label: "What is known", Target: &decisionv1.Link_Item{Item: &knowledgev1.Ref{Item: "facts/rail", Version: 2}}},
		},
		Options: []*decisionv1.Option{{Key: "yes", Label: "Yes, build it"}, {Key: "no", Label: "No"}},
	}
}

// asked returns a site on which these questions wait.
func asked(t *testing.T, keys ...string) *site {
	t.Helper()
	s := newSite(t, time.Hour)
	s.person.Store(decision.Decide.Name)
	for _, key := range keys {
		s.submit(nil, key, tt.Any(decision.Decide.Name, &decisionv1.DecideRequest{Brief: ringing()}))
	}
	return s
}

func (s *site) response(id string) *decisionv1.Response {
	s.t.Helper()
	got, err := s.tasks.Get(s.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	s.must(err)
	said := &decisionv1.Response{}
	_ = got.Msg.Task.Outcome.GetValue().UnmarshalTo(said)
	return said
}

func TestAPersonDecidesOnAPhone(t *testing.T) {
	t.Parallel()
	s := asked(t, "first", "second")
	tab := browser.Open(t, s.URL+"/for-you")
	tab.Resize(390, 844)
	if got := browser.Eval[string](tab, "document.title"); got != "(2) For you" {
		t.Errorf("the title is %q, want it to count the questions", got)
	}
	tab.Follow("#open .button")
	tab.Wait(`location.pathname === "/decision" && !document.body.classList.contains("old")`)
	if wide := browser.Eval[bool](tab, `document.documentElement.scrollWidth > innerWidth`); wide {
		t.Error("the page is wider than the phone")
	}
	browser.Eval[bool](tab, `(window.typed = performance.now(), document.querySelector("textarea").value = "Only by day.", true)`)
	// The page asks for itself again, and must not lose what was typed.
	tab.Wait(`performance.getEntriesByType("resource").filter((r) => r.initiatorType === "fetch" && r.startTime > typed).length > 0`)
	tab.Follow(`[value="yes"]`)
	tab.Wait(`location.pathname === "/for-you" && document.querySelectorAll("#open article").length === 1`)

	if got := s.response("first"); got.Choice != "yes" || got.Text != "Only by day." {
		t.Errorf("the response is %v", got)
	}
	s.expect("/decision?id=first", http.StatusOK, "Yes, build it. Only by day.", "Back to what waits for you")
}

func TestADecisionShowsItsBrief(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	s.expect("/decision?id=ask", http.StatusOK, "Hear about &lt;decisions&gt;", "It costs nothing.", `<div class="low"><dt>Risk</dt>`, `<li class="new">Your phone rings`,
		"Make it ring.", `href="https://a.example/plan"`, `href="/task?id=other"`, `href="/item?name=facts%2Frail&amp;version=2"`, "Tell me more", "Not now")
	s.submit(nil, "look", tt.Look("rail"))
	s.expect("/decision?id=look", http.StatusNotFound, "There is no such decision.")
	s.submit(nil, "nothing-asked", tt.Any(decision.Decide.Name, &decisionv1.DecideRequest{}))
	s.expect("/decision?id=nothing-asked", http.StatusNotFound, "There is no such decision.")
	s.expect("/decision?id=missing", http.StatusNotFound, "There is no such decision.")
}

// post sends the form of a decision as a browser would.
func (s *site) post(from string, form string) int {
	s.t.Helper()
	request, err := http.NewRequestWithContext(s.t.Context(), http.MethodPost, s.URL+"/decide", strings.NewReader(form))
	s.must(err)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Sec-Fetch-Site", from)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	s.must(err)
	s.must(response.Body.Close())
	return response.StatusCode
}

func TestAResponseIsTakenOnceAndOnlyFromThePage(t *testing.T) {
	t.Parallel()
	s := asked(t, "a", "b", "c", "d")
	for _, test := range []struct {
		from, id, say, text string
		want                int
	}{
		{"cross-site", "a", "defer", "", http.StatusForbidden},
		{"same-site", "a", "defer", "", http.StatusForbidden},
		{"", "a", "defer", "", http.StatusForbidden},
		{"same-origin", "a", "text", " ", http.StatusConflict},
		{"same-origin", "a", "defer", "", http.StatusSeeOther},
		{"same-origin", "a", "more", "", http.StatusConflict},
		{"same-origin", "b", "more", "", http.StatusSeeOther},
		{"same-origin", "c", "text", "Later in the year.", http.StatusSeeOther},
	} {
		if got := s.post(test.from, url.Values{"id": {test.id}, "say": {test.say}, "text": {test.text}}.Encode()); got != test.want {
			t.Errorf("%v gave %d", test, got)
		}
	}
	if got := s.post("same-origin", "id=d&choice=yes&text=%zz"); got != http.StatusBadRequest {
		t.Errorf("a text that cannot be read gave %d", got)
	}
	s.expect("/decision?id=d", http.StatusOK, "<form")
	s.expect("/decision?id=a", http.StatusOK, `<p class="said">Not now</p>`)
	s.expect("/decision?id=b", http.StatusOK, `<p class="said">Tell me more</p>`)
	s.expect("/decision?id=c", http.StatusOK, `<p class="said">Later in the year.</p>`)
}

func TestWhatWasDecidedShowsHowItGoes(t *testing.T) {
	t.Parallel()
	s := asked(t)
	s.expect("/for-you", http.StatusOK, "Nothing.", "Nothing yet.")
	for _, key := range []string{"rings", "waits"} {
		s.submit(nil, key, tt.Any(propose.Propose.Name, &proposalv1.ProposeRequest{}))
	}
	claimed, err := s.tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "ann", Offers: []*taskv1.Offer{{Contract: propose.Propose.Name, ContractVersion: propose.Propose.Version, Implementation: "plan", ImplementationVersion: "v1"}},
	}))
	s.must(err)
	value, err := anypb.New(&proposalv1.Decided{Approved: true, Note: "Softly.", Proposal: &proposalv1.Proposal{
		Title: "Hear about decisions", Steps: []*proposalv1.Step{{Title: "Ring"}, {Title: "Stop"}},
	}})
	s.must(err)
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{Lease: claimed.Msg.Lease, Result: &taskv1.FinishRequest_Value{Value: value}}))
	s.must(err)
	s.submit(nil, propose.StepKey("rings", 1), tt.Any(develop.DevelopChange.Name, &changev1.DevelopChangeRequest{}))
	// Somebody else's request, although its key is that of a step.
	s.submit(nil, propose.StepKey("rings", 2), tt.Look("rail"))
	s.submit(nil, "old", tt.Review("draft"))

	s.expect("/for-you", http.StatusOK, "Hear about decisions", "Approved.", "Softly.", "rings-step-1", "ready", "<li>Stop</li>",
		"Being prepared for you", "/task?id=waits", "asks for Review. It is answered at a terminal.")
}

func TestADroppedQuestionIsNotAnEmptyProposal(t *testing.T) {
	t.Parallel()
	s := asked(t)
	s.submit(nil, "unclear", tt.Any(propose.Propose.Name, &proposalv1.ProposeRequest{Wish: "Blue."}))
	claimed, err := s.tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "ann", Offers: []*taskv1.Offer{{Contract: propose.Propose.Name, ContractVersion: propose.Propose.Version, Implementation: "plan", ImplementationVersion: "v1"}},
	}))
	s.must(err)
	value, err := anypb.New(&proposalv1.Decided{Proposal: &proposalv1.Proposal{Question: "What should be blue?"}})
	s.must(err)
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{Lease: claimed.Msg.Lease, Result: &taskv1.FinishRequest_Value{Value: value}}))
	s.must(err)

	s.expect("/for-you", http.StatusOK, ">A request that Denden did not understand</a>", "Denden asked: What should be blue?", "Not approved.")
}
