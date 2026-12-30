//go:build integration

package pages_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const draft = "denden.testing.v1.WritingService.Draft"

// watched is a tab on the world that remembers every pulse it was ever shown.
type watched struct {
	*browser.Tab
	t *testing.T
}

func watch(t *testing.T, url string) watched {
	t.Helper()
	tab := browser.Open(t, url)
	browser.Eval[any](tab, `(() => {
		window.pulses = [];
		new MutationObserver((changes) => {
			for (const node of changes.flatMap((change) => [...change.addedNodes])) {
				if (node.classList?.contains("pulse")) window.pulses.push(node.parentNode.getAttribute("aria-label"));
			}
		}).observe(document.querySelector("main"), { childList: true, subtree: true });
	})()`)
	return watched{tab, t}
}

// expectPulses checks the pulses since it was last called, and no others.
func (w watched) expectPulses(want ...string) {
	w.t.Helper()
	got := browser.Eval[[]string](w.Tab, "window.pulses.splice(0)")
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		w.t.Errorf("the pulses were %q, want %q", got, want)
	}
}

// shape is JavaScript for whether the map shows a task with this look and words.
func shape(id, look, words string) string {
	return fmt.Sprintf(`(() => { const n = document.querySelector('.point.placed[data-task="%s"].%s'); return !!n && n.querySelector(".select").innerText.includes("%s") })()`, id, look, words)
}

// places is JavaScript for where each task stands on the map.
const places = `Object.fromEntries([...document.querySelectorAll(".point")].map((n) =>
	[n.dataset.task, n.closest(".region").offsetTop + "," + n.offsetLeft + "," + n.offsetTop]))`

// stayed checks that no task has moved since the positions were read.
func (w watched) stayed(before map[string]string) {
	w.t.Helper()
	now := browser.Eval[map[string]string](w.Tab, places)
	for id, place := range before {
		if now[id] != place {
			w.t.Errorf("%s moved from %s to %s", id, place, now[id])
		}
	}
}

// click selects what a selector names. Lines are not elements that can be
// clicked from a script in another way.
func (w watched) click(selector string) {
	w.t.Helper()
	browser.Eval[any](w.Tab, fmt.Sprintf(`document.querySelector('%s').dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }))`, selector))
}

func (w watched) inspects(parts ...string) {
	w.t.Helper()
	for _, part := range parts {
		w.Wait(fmt.Sprintf(`document.getElementById("inspect").innerText.includes(%q)`, part))
	}
}

// take claims a task under the draft contract.
func (s *site) take(worker string) *taskv1.Lease { return s.takeUnder(worker, draft) }

func (s *site) takeUnder(worker, contract string) *taskv1.Lease {
	s.t.Helper()
	claimed, err := s.tasks.Claim(s.t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: worker, Offers: []*taskv1.Offer{{Contract: contract, ContractVersion: 1, Implementation: "pen", ImplementationVersion: "v2"}},
	}))
	s.must(err)
	if claimed.Msg.Lease == nil {
		s.t.Fatalf("%s found no task under %s", worker, contract)
	}
	return claimed.Msg.Lease
}

func (s *site) finish(request *taskv1.FinishRequest) {
	s.t.Helper()
	_, err := s.tasks.Finish(s.t.Context(), connect.NewRequest(request))
	s.must(err)
}

func (s *site) returns(lease *taskv1.Lease, text string) { s.gives(lease, tt.Note(text)) }

func (s *site) gives(lease *taskv1.Lease, message proto.Message) {
	s.t.Helper()
	value, err := anypb.New(message)
	s.must(err)
	s.finish(&taskv1.FinishRequest{Lease: lease, Result: &taskv1.FinishRequest_Value{Value: value}})
}

func TestTheWorldShowsExactlyWhatIsRecorded(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	w := watch(t, s.URL+"/world")
	checkLightMode(t, w.Tab)
	w.Wait(`document.body.innerText.includes("Nothing running") && !document.querySelector(".point")`)
	totals := func(want string) string {
		return fmt.Sprintf(`document.querySelector(".totals").innerText.startsWith(%q)`, want)
	}

	// Submitted, and only waiting.
	s.submit(nil, "plan", tt.Look("rail"))
	w.Wait(totals("0 running · 1 waiting · 0 for you") + " && " + shape("plan", "dim", "ready"))
	w.expectPulses()

	// Claimed.
	plan := s.claim("ann")
	w.Wait(shape("plan", "lit", "running"))
	w.expectPulses()

	// It branches: work, a question, and what needs both.
	s.submit(plan, "facts", tt.Draft("facts"))
	w.Wait(totals("1 running · 1 waiting"))
	w.expectPulses("plan submitted plan/facts")
	s.person.Store(look)
	s.submit(plan, "ask", tt.Look("which"))
	w.Wait(shape("plan/ask", "asks", "waits for you"))
	w.expectPulses("plan submitted plan/ask")
	// A reading that shows the same shapes moves nothing.
	before := browser.Eval[map[string]string](w.Tab, places)
	s.submit(plan, "report", tt.Draft("report").Fill("sources", "facts").Fill("sources", "ask"))
	w.Wait(totals("1 running · 2 waiting · 1 for you"))
	w.expectPulses("plan submitted plan/report")
	w.stayed(before)
	w.Wait(`document.querySelectorAll(".wires a.child").length === 3 && document.querySelectorAll(".wires a.input").length === 2`)

	// It waits for a worker's value, and nothing moves along a line.
	facts := s.take("bob")
	w.Wait(shape("plan/facts", "lit", "running"))
	w.expectPulses()
	s.returns(facts, "twelve trains")
	w.Wait(shape("plan/facts", "succeeded", "succeeded"))
	w.expectPulses()

	// The same work again is a reused view, shown as its own shape.
	s.submit(plan, "copy", tt.Draft("facts"))
	w.Wait(shape("plan/copy", "succeeded", "succeeded") + ` && !!document.querySelector(".hex")`)
	view := browser.Eval[string](w.Tab, `document.querySelector('[data-task="plan/copy"]').dataset.reused`)
	w.expectPulses("plan submitted plan/copy", "view "+view+" was reused by plan/copy")
	w.click(".hex")
	w.inspects("Stored view "+view, "instead of doing the work", "plan/copy")
	w.Wait(`document.querySelector("#inspect h3 a")?.getAttribute("href") === "/view?id=` + view + `"`)

	// The parent hands off, and waits without a worker.
	s.finish(&taskv1.FinishRequest{Lease: plan, Result: &taskv1.FinishRequest_HandOffTo{HandOffTo: "report"}})
	w.Wait(totals("0 running · 1 waiting") + " && " + shape("plan", "passed", "handed off"))
	w.expectPulses("plan handed off to plan/report")

	// The question holds up what needs its answer, and what was handed to that.
	w.click(`[data-task="plan/ask"] .select`)
	w.inspects("Holds up", "plan/report", "Look · v1", "Read the question")
	w.Wait(`!!document.querySelector('#inspect a[href="#plan/report"]') && !!document.querySelector('#inspect a[href="#plan"]')`)

	// A second request that only waits leaves the first where it was.
	before = browser.Eval[map[string]string](w.Tab, places)
	s.submit(nil, "other", tt.Draft("other"))
	w.Wait(totals("0 running · 2 waiting"))
	w.expectPulses()
	w.stayed(before)

	answer, err := anypb.New(tt.Note("the night train"))
	s.must(err)
	_, err = s.tasks.Answer(t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: "plan/ask", By: "dave", ContractVersion: 1, Value: answer}))
	s.must(err)
	w.Wait(shape("plan/ask", "succeeded", "succeeded"))
	w.expectPulses("plan/ask supplies an input to plan/report", "plan/facts supplies an input to plan/report")
	w.inspects("plan/ask", "succeeded") // It stays selected.

	// What only comes to be shown is not news.
	s.take("cat")
	s.take("cat")
	w.Wait(shape("plan/report", "lit", "running") + " && " + shape("other", "lit", "running"))
	w.Wait(`document.querySelectorAll(".wires a.input").length === 2`)
	w.expectPulses()
}

func TestTheWorldFinishesAndKeepsItsPlaces(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "first", tt.Draft("first"))
	s.submit(nil, "second", tt.Draft("second"))
	lease, other := s.take("ann"), s.take("ann")
	if lease.Task != "first" {
		lease = other
	}
	w := watch(t, s.URL+"/world?id=first")
	w.Wait(shape("first", "lit", "running") + " && " + shape("second", "lit", "running"))
	before := browser.Eval[map[string]string](w.Tab, places)

	s.returns(lease, "done")
	w.Wait(shape("first", "succeeded", "succeeded"))
	w.expectPulses()
	w.stayed(before)
	w.inspects("#1 · ann · succeeded")
}

func TestTheWorldCanBeInspected(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Draft("plan"))
	plan := s.take("ann")
	s.submit(plan, "facts", tt.Draft("facts"))
	s.submit(plan, "report", tt.Draft("report").Fill("sources", "facts"))
	s.returns(s.take("bob"), "facts")
	s.take("cat")
	w := watch(t, s.URL+"/world")
	w.Wait(shape("plan/report", "lit", "running"))

	// Without a request in the address, the first task is chosen and stays so.
	w.Wait(`location.search === "?id=plan"`)
	w.click(".wires a.input .hit")
	w.inspects("takes sources from the value of plan/facts", "Its input is complete", "Task page of plan/report")
	w.Wait(`location.hash === "#input:plan/facts:plan/report"`)
	w.click(".wires a.child")
	w.inspects("plan submitted plan/facts at ")

	// From the keyboard, and across a refresh, which keeps the keyboard there.
	browser.Eval[any](w.Tab, `document.querySelector('[data-task="plan/report"] .select').focus()`)
	w.Press(" ")
	w.inspects("Input from · facts", "plan/report")
	browser.Eval[any](w.Tab, `document.querySelector('#inspect [role="button"]').focus()`)
	s.submit(nil, "other", tt.Draft("other"))
	w.Wait(`document.querySelector(".totals").innerText.startsWith("2 running · 1 waiting") && location.search === "?id=plan%2Freport"`)
	w.Wait(`document.activeElement.closest("#inspect") !== null`)
	w.Press("\r")
	w.Wait(`location.hash !== "" && document.activeElement.closest(".wires") !== null`)
	w.Press(" ")

	zoom := `Number(document.querySelector(".canvas").style.zoom)`
	w.click(`[data-zoom="in"]`)
	w.Wait(zoom + " > 1.2")
	w.click(`[data-zoom="out"]`)
	w.click(`[data-zoom="out"]`)
	w.Wait(zoom + " < 0.9")
	w.click(`[data-zoom="fit"]`)
	w.Wait(zoom + ` <= 1.25 && (() => { const v = document.querySelector(".viewport"); return v.scrollHeight <= v.clientHeight + 1 && v.scrollWidth <= v.clientWidth + 1 })()`)
}

func TestTheWorldFitsAWindowWithNoRoom(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Draft("plan"))
	plan := s.take("ann")
	for i := range 4 {
		s.submit(plan, fmt.Sprint("part-", i), tt.Draft(fmt.Sprint(i)))
		s.take("bob")
	}
	w := watch(t, s.URL+"/world")
	w.Wait(`document.querySelectorAll(".point.placed").length === 5`)
	// The controls take 96 pixels of the height and 24 of the width. First
	// nothing is left of the height, and then nothing of either.
	for _, size := range []string{`height: "96px"`, `height: "40px", width: "10px"`} {
		zoom := browser.Eval[float64](w.Tab, `(() => {
			Object.assign(document.querySelector(".viewport").style, { minHeight: "0", padding: "0", overflow: "hidden", `+size+` });
			document.querySelector('[data-zoom="fit"]').dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
			return Number(document.querySelector(".canvas").style.zoom);
		})()`)
		// A zoom below zero is refused by the browser, which leaves the one before.
		if zoom <= 0 || zoom >= 1 {
			t.Errorf("with %s the zoom at Fit is %v, want the map made small", size, zoom)
		}
	}
}

func TestTheWorldZoomedOutStillSaysEachState(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Draft("plan"))
	s.take("ann")
	w := watch(t, s.URL+"/world")
	w.Wait(shape("plan", "lit", "running"))
	w.click(`[data-zoom="out"]`)
	w.click(`[data-zoom="out"]`)
	// Out of sight, but not taken from a screen reader.
	w.Wait(`(() => {
		const sign = document.querySelector(".canvas.far .point .select .sign");
		if (!sign) return false;
		const style = getComputedStyle(sign);
		return style.display !== "none" && style.visibility === "visible" && sign.getBoundingClientRect().width <= 1;
	})()`)
}

func TestTheWorldHoldsUpNothingThatHasEnded(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	// The plan is a look, because a draft may not ask for one.
	s.submit(nil, "plan", tt.Look("rail"))
	plan := s.claim("ann")
	s.person.Store(look)
	s.submit(plan, "ask", tt.Look("which"))
	s.submit(plan, "facts", tt.Draft("facts"))
	s.submit(plan, "report", tt.Draft("report").Fill("sources", "ask").Fill("sources", "facts"))
	w := watch(t, s.URL+"/world?id=plan%2Fask")
	w.inspects("Holds up", "plan/report")
	// The legend words an input in the direction of its arrow.
	w.Wait(`document.querySelector(".legend").textContent.includes("supplies an input to")`)

	// One input fails, so the report fails, although its other input never came.
	s.finish(&taskv1.FinishRequest{Lease: s.take("bob"), Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
		Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no facts",
	}}})
	w.Wait(shape("plan/report", "failed", "failed"))
	w.inspects("Holds up", "No other recorded task waits for this answer.")
	w.Wait(`!document.querySelector(".point.held")`)
	w.click(`.wires a.input[aria-label^="plan/facts"]`)
	w.inspects("takes sources from the value of plan/facts", "not complete yet")
}

func TestTheWorldShowsKnowledgeStoredAndGiven(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	const (
		check    = "denden.drift.v1.DriftService.CheckDrift"
		remember = "denden.drift.v1.DriftService.Remember"
		report   = "denden.drift.v1.DriftService.WriteReport"
	)
	facts, claims := &knowledgev1.Ref{Item: "facts/dave/denden", Version: 2}, &knowledgev1.Ref{Item: "claims/dave", Version: 1}
	fact, claim := `[data-task="known:plan:facts/dave/denden@2"]`, `[data-task="known:plan:claims/dave@1"]`

	// Old knowledge, given to a request at its start, stands before it.
	s.submit(nil, "older", tt.Any(report, &driftv1.WriteReportRequest{Evidence: &driftv1.Remembered{Refs: []*knowledgev1.Ref{
		{Item: facts.Item, Version: 1}, {Item: facts.Item, Version: 1}, {Item: "plain", Version: 3},
	}}}))
	s.takeUnder("dan", report)
	s.submit(nil, "plan", tt.Any(check, &driftv1.CheckDriftRequest{}))
	plan := s.takeUnder("ann", check)
	s.submit(plan, "remember", tt.Any(remember, &driftv1.RememberRequest{}))
	s.submit(plan, "report", tt.Any(report, &driftv1.WriteReportRequest{}).Fill("evidence", "remember"))
	remembering := s.takeUnder("bob", remember)
	w := watch(t, s.URL+"/world")
	w.Wait(`document.querySelectorAll(".point.known.placed").length === 2 && document.querySelectorAll(".wires a.given").length === 2`)
	w.Wait(`document.querySelector('[data-task="known:older:facts/dave/denden@1"]').offsetLeft < document.querySelector('[data-task="older"]').offsetLeft`)
	w.expectPulses()

	// What is stored appears.
	s.gives(remembering, &driftv1.Remembered{Refs: []*knowledgev1.Ref{facts, claims, claims}})
	w.Wait(`!!document.querySelector('` + fact + `.placed') && !!document.querySelector('` + claim + `.placed')`)
	w.expectPulses("plan/remember stored facts/dave/denden v2", "plan/remember stored claims/dave v1",
		"plan/remember supplies an input to plan/report",
		"facts/dave/denden v2 was given to plan/report", "claims/dave v1 was given to plan/report")

	// The task that was waiting for it comes to run, which is not news.
	s.takeUnder("cat", report)
	w.Wait(shape("plan/report", "lit", "running"))
	w.expectPulses()

	w.Wait(`document.querySelector('` + claim + ` .select').innerText.includes("claims · v1")`)
	w.click(fact + " .select")
	w.inspects("facts/dave/denden", "Version 2", "Stored by · remember", "Given to · report", "Also on this map", "v1 in older")
	w.Wait(`document.querySelector("#inspect .details").getAttribute("href") === "/item?name=facts%2Fdave%2Fdenden&version=2"`)
	w.Wait(`location.search === "?id=plan%2Fremember" && location.hash === "#known:plan:facts/dave/denden@2"`)

	// The address opens the map with the same thing chosen.
	again := watch(t, browser.Eval[string](w.Tab, "location.href"))
	again.inspects("facts/dave/denden", "Version 2")

	w.click(".wires a.stored")
	w.inspects("plan/remember returned facts/dave/denden v2, which it stored or found stored already", "Contents and versions")
	w.click(`.wires a.given[href*="plan/report"]`)
	w.inspects("The input of plan/report names facts/dave/denden v2", "Whether it read it is not recorded")
	w.click(`[data-task="plan/report"] .select`)
	w.inspects("Was given · facts/dave/denden v2", "Was given · claims/dave v1")

	// Arranged anew, knowledge stands between who stored it and who was given it.
	w.click(`[data-zoom="fit"]`)
	w.Wait(`(() => {
		const left = (id) => document.querySelector('[data-task="' + id + '"]').offsetLeft;
		return left("plan/remember") < left("known:plan:claims/dave@1") && left("known:plan:claims/dave@1") < left("plan/report");
	})()`)
	w.click(`[data-zoom="in"]`)
	w.click(`[data-zoom="in"]`)
	if got := browser.Eval[[]string](w.Tab, crossings); len(got) != 0 {
		t.Errorf("lines cross shapes or words: %v", got)
	}
}

// A browser encodes a space and text that is not ASCII in an address. A percent
// sign it leaves as it is, so one in a name must not be taken for an encoding.
func TestTheWorldReadsBackWhatTheAddressNames(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Any("denden.drift.v1.DriftService.WriteReport", &driftv1.WriteReportRequest{
		Evidence: &driftv1.Remembered{Refs: []*knowledgev1.Ref{{Item: "notes/café au lait 100%25", Version: 1}}},
	}))
	s.takeUnder("ann", "denden.drift.v1.DriftService.WriteReport")
	w := watch(t, s.URL+"/world")
	w.Wait(`!!document.querySelector(".point.known.placed") && !!document.querySelector(".wires a.given")`)

	w.click(".point.known .select")
	w.Wait(`location.hash.startsWith("#known:")`)
	again := watch(t, browser.Eval[string](w.Tab, "location.href"))
	again.Wait(`!!document.querySelector(".point.known.chosen")`)
	again.inspects("notes/café au lait 100%25", "Version 1")

	// The address of a line, as it is opened in another tab.
	line := watch(t, browser.Eval[string](w.Tab, `new URL(document.querySelector(".wires a.given").getAttribute("href"), location).href`))
	line.inspects("The input of plan names notes/café au lait 100%25 v1")

	// One that cannot be decoded names nothing, and the map is drawn all the same.
	broken := watch(t, s.URL+"/world#%")
	broken.Wait(`!!document.querySelector(".point.placed.chosen") && location.hash === "#%"`)
}

func TestTheWorldStopsWhenItsFactsAreOld(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	// The plan is a look, so that its children may be questions, which are shown
	// as soon as they are submitted.
	s.submit(nil, "plan", tt.Look("rail"))
	plan := s.claim("ann")
	s.person.Store(look)
	w := watch(t, s.URL+"/world")
	w.Wait(shape("plan", "lit", "running") + ` && document.querySelector(".feed").innerText.includes("Live")`)
	s.submit(plan, "one", tt.Look("one"))
	// The pulse is seen at full strength, although its line is dim, and it moves.
	w.Wait(`(() => {
		const pulse = document.querySelector(".pulse");
		if (!pulse) return false;
		const { x, y } = pulse.getBoundingClientRect();
		window.from ??= x + "," + y;
		return pulse.parentNode.classList.contains("waiting") && getComputedStyle(pulse.parentNode).opacity === "1" && window.from !== x + "," + y;
	})()`)
	w.expectPulses("plan submitted plan/one")

	s.broken.Store(true)
	w.Wait(dark + ` && document.querySelector(".feed").innerText.includes("Stale") && !document.querySelector(".pulse")`)
	const quiet = `getComputedStyle(document.querySelector('[data-task="plan"] .select .sign')).color`
	if got := browser.Eval[string](w.Tab, quiet); got != "rgb(101, 94, 90)" {
		t.Errorf("the word for a running task is %s although the facts are old", got)
	}
	// What happens meanwhile is shown later, but was not seen to happen.
	s.submit(plan, "two", tt.Look("two"))
	s.broken.Store(false)
	w.Wait(shape("plan/two", "asks", "waits for you") + ` && !document.body.classList.contains("old") && !document.querySelector(".pulse")`)
	w.expectPulses()

	// The same facts after another outage show nothing again.
	s.broken.Store(true)
	w.Wait(dark)
	s.broken.Store(false)
	w.Wait(`!document.body.classList.contains("old")`)
	w.expectPulses()
}

func TestTheWorldShowsWhatWaitsAmongMuchThatEnded(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	for i := range 11 {
		s.submit(nil, fmt.Sprintf("old-%d", i), tt.Draft(fmt.Sprint(i)))
		s.returns(s.take("ann"), "done")
	}
	s.submit(nil, "ask", tt.Review("draft"))
	const inside = `(() => {
		const node = document.querySelector('[data-task="ask"] .shape');
		if (!node) return false;
		const n = node.getBoundingClientRect(), v = document.querySelector(".viewport").getBoundingClientRect();
		return n.top >= v.top && n.bottom <= v.bottom;
	})()`
	w := watch(t, s.URL+"/world")
	w.Wait(inside)
	// Only ten ended requests are read, and more ended within the minute.
	w.Wait(`document.querySelector(".incomplete").innerText.includes("may be incomplete")`)
	w.click(`[data-zoom="fit"]`)
	w.Wait(`(() => { const v = document.querySelector(".viewport"); return v.scrollHeight <= v.clientHeight + 1 })()`)
	w.click(`[data-zoom="in"]`)
	w.click(`[data-zoom="out"]`)

	// A question is chosen even when other work comes before it, and is in view.
	s.submit(nil, "job", tt.Draft("job"))
	s.take("bob")
	again := watch(t, s.URL+"/world?id=old-3")
	again.Wait(`(() => {
		const n = document.querySelector('[data-task="old-3"] .shape').getBoundingClientRect();
		const v = document.querySelector(".viewport").getBoundingClientRect();
		return n.top >= v.top && n.bottom <= v.bottom;
	})()`)
}

func TestTheWorldPutsOutAnExpiredLease(t *testing.T) {
	t.Parallel()
	s := newSite(t, 3*time.Second)
	s.submit(nil, "job", tt.Look("rail"))
	release := s.hold(s.claim("ann"))
	w := watch(t, s.URL+"/world")
	w.Wait(shape("job", "lit", "running"))
	release()
	// An expired lease is no finish: the shape stays, dim, and does not fade.
	w.Wait(`!!document.querySelector('.point.placed.dim[data-task="job"]') && !document.querySelector("[data-age]")`)
	w.Wait(`document.querySelector(".totals").innerText.startsWith("0 running · 1 waiting")`)
	w.expectPulses()
}

func TestTheWorldWithLessMotion(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Look("rail"))
	plan := s.claim("ann")
	s.person.Store(look)
	w := watch(t, s.URL+"/world")
	w.ReduceMotion()
	w.Wait(shape("plan", "lit", "running"))
	s.submit(plan, "facts", tt.Look("facts"))
	w.Wait(shape("plan/facts", "asks", "waits for you") + ` && !!document.querySelector(".wires a.child")`)
	w.expectPulses()
	// What changed is marked without motion, and a running task does not breathe.
	w.Wait(`!!document.querySelector('.wires a.child.changed') && !!document.querySelector('[data-task="plan/facts"].changed')`)
	w.Wait(`document.getAnimations().every((a) => !["breathe", "transmit", "received"].includes(a.animationName))`)
}

func TestTheWorldFitsAPhone(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Draft("plan"))
	plan := s.take("ann")
	for i := range 7 {
		s.submit(plan, fmt.Sprintf("part-with-a-long-name-%d", i), tt.Draft(fmt.Sprint(i)))
		s.take("bob")
	}
	w := watch(t, s.URL+"/world")
	w.Resize(390, 800)
	w.Wait(`document.querySelector(".canvas.compact") !== null`)
	// The page does not scroll sideways, the map does, and the inspector is below.
	w.Wait(`document.documentElement.scrollWidth <= innerWidth`)
	w.Wait(`document.querySelector("aside").getBoundingClientRect().top >= document.querySelector(".map").getBoundingClientRect().bottom`)
	// Full lanes: no two tasks share a place.
	w.Wait(`(() => { const all = Object.values(` + places + `); return new Set(all).size === 8 })()`)
	w.click(`[data-task="plan/part-with-a-long-name-6"] .select`)
	w.inspects("plan/part-with-a-long-name-6", "running")
	w.Resize(1200, 800)
	w.Wait(`document.querySelector(".canvas.compact") === null`)
}

// crossings is JavaScript for the lines that run over a shape or its words.
const crossings = `(() => {
	const boxes = [...document.querySelectorAll(".point .shape, .point strong, .point .select .sign")]
		.map((n) => {
			const { task, item, version } = n.closest(".point").dataset;
			return { name: item ? item + " v" + version : task, box: n.getBoundingClientRect() };
		})
		.filter(({ box }) => box.width);
	const found = [];
	for (const line of document.querySelectorAll(".wires a:not(.reuse)")) {
		const path = line.querySelector("path"), length = path.getTotalLength(), matrix = path.getScreenCTM();
		const label = line.getAttribute("aria-label");
		for (let at = 0; at <= length; at += 4) {
			const { x, y } = path.getPointAtLength(at).matrixTransform(matrix);
			const hit = boxes.find(({ name, box }) => !label.startsWith(name + " ") && !label.endsWith(" " + name) &&
				x > box.left + 2 && x < box.right - 2 && y > box.top + 2 && y < box.bottom - 2);
			if (hit) { found.push(label + " over " + hit.name); break; }
		}
	}
	return found;
})()`

// overlapping is JavaScript for how many shapes stand on one another.
const overlapping = `(() => {
	const boxes = [...document.querySelectorAll(".point .shape")].map((n) => n.getBoundingClientRect());
	return boxes.filter((a, i) => boxes.slice(i + 1).some((b) =>
		a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom)).length;
})()`

// counting counts the calls that pages make.
type counting struct {
	taskv1connect.TaskServiceClient
	calls atomic.Int64
}

func (c *counting) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	c.calls.Add(1)
	return c.TaskServiceClient.List(ctx, r)
}

func TestTheWorldHoldsMuchWork(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	var leases []*taskv1.Lease
	// Six requests at work, with 24 tasks each, and six that have just ended.
	// Every root is claimed before any has children that could be claimed instead.
	for i := range 6 {
		s.submit(nil, fmt.Sprintf("work-%d", i), tt.Draft(fmt.Sprint("work", i)))
		leases = append(leases, s.take("ann"))
	}
	for i, lease := range leases {
		for j := range 23 {
			work := tt.Draft(fmt.Sprint(i, "-", j))
			if j >= 8 {
				work = work.Fill("sources", fmt.Sprint("part-", j-8)).Fill("sources", fmt.Sprint("part-", j%8))
			}
			s.submit(lease, fmt.Sprint("part-", j), work)
		}
	}
	// Every part is at work or has just ended. Each round makes the next ready.
	for _, round := range []int{48, 48} {
		var parts []*taskv1.Lease
		for range round {
			parts = append(parts, s.take("ann"))
		}
		for _, part := range parts {
			s.returns(part, "done")
		}
	}
	for range 42 {
		s.take("ann")
	}
	for i := range 6 {
		s.submit(nil, fmt.Sprintf("ended-%d", i), tt.Draft(fmt.Sprint("ended", i)))
		s.returns(s.take("ann"), "done")
	}
	counter := &counting{TaskServiceClient: s.tasks}
	handler := pages.Handler(pages.API{Tasks: counter}, "denden", "", nil)
	const readings = 5
	started := time.Now()
	for range readings {
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/world", nil))
		if answer.Code != http.StatusOK {
			t.Fatalf("the world gave %d", answer.Code)
		}
	}
	served := time.Since(started) / readings

	w := watch(t, s.URL+"/world")
	w.Resize(1440, 900)
	w.Wait(`document.querySelectorAll(".point.placed").length === 150`)
	w.click(`[data-zoom="fit"]`)
	fits := `(() => { const v = document.querySelector(".viewport"); return v.scrollHeight <= v.clientHeight + 1 && v.scrollWidth <= v.clientWidth + 1 })()`
	w.Wait(fits)
	zoom := browser.Eval[float64](w.Tab, `Number(document.querySelector(".canvas").style.zoom)`)
	used := browser.Eval[[]float64](w.Tab, `(() => {
		const c = document.querySelector(".canvas").getBoundingClientRect(), v = document.querySelector(".viewport"), a = document.querySelector("aside");
		return [c.width / (v.clientWidth - a.offsetWidth), c.height / v.clientHeight];
	})()`)
	if zoom < .45 || used[0] < .6 || used[1] < .6 {
		t.Errorf("at zoom %.2f the map uses %.2f of the width and %.2f of the height", zoom, used[0], used[1])
	}
	if got := browser.Eval[int](w.Tab, overlapping); got != 0 {
		t.Errorf("%d shapes stand on others", got)
	}
	drawn := browser.Eval[float64](w.Tab, `(() => { const from = performance.now(); document.dispatchEvent(new Event("pagechange")); document.body.offsetHeight; return performance.now() - from })()`)
	t.Logf("12 requests, 150 tasks: the server writes the page in %v with %d calls; the browser draws it in %.0f ms; zoom at Fit %.2f",
		served, counter.calls.Load()/readings, drawn, zoom)

	// New work takes free room.
	for i, lease := range leases[:3] {
		for j := range 6 {
			s.submit(lease, fmt.Sprint("late-", j), tt.Draft(fmt.Sprint("late", i, j)))
			s.take("ann")
		}
	}
	s.submit(nil, "new", tt.Draft("new"))
	s.take("ann")
	w.Wait(`document.querySelectorAll(".point.placed").length === 169`)
	if got := browser.Eval[int](w.Tab, overlapping); got != 0 {
		t.Errorf("after more work, %d shapes stand on others", got)
	}
	w.click(`[data-zoom="fit"]`)
	w.click(`[data-zoom="in"]`)
	w.click(`[data-zoom="in"]`)
	if got := browser.Eval[[]string](w.Tab, crossings); len(got) != 0 {
		t.Errorf("%d lines cross shapes or words, such as %v", len(got), got[:min(len(got), 5)])
	}

	// The inspector can be put away, and comes back with a selection.
	w.click(`[data-panel="close"]`)
	w.Wait(`getComputedStyle(document.querySelector("aside")).display === "none"`)
	w.click(`[data-panel="open"]`)
	w.Wait(`getComputedStyle(document.querySelector("aside")).display !== "none"`)
	w.click(`[data-panel="close"]`)
	w.click(`[data-task="new"] .select`)
	w.Wait(`getComputedStyle(document.querySelector("aside")).display !== "none"`)
	browser.Eval[any](w.Tab, `document.querySelector(".key summary").click()`)
	s.submit(nil, "newer", tt.Draft("newer"))
	s.take("ann")
	w.Wait(`!!document.querySelector('.point.placed.lit[data-task="newer"]') && document.querySelector(".key").open`)

	// A reading that shows the same shapes moves nothing.
	before := browser.Eval[map[string]string](w.Tab, places)
	s.submit(nil, "idle", tt.Draft("idle"))
	w.Wait(`document.querySelector(".totals").innerText.includes(" 1 waiting")`)
	w.stayed(before)
}

func TestTheWorldShowsStrangersTextAsText(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	attack := "<img src=x onerror=\"document.title='owned'\">\u202egnirts"
	s.submit(nil, "job", tt.Look("rail"))
	lease := s.claim(attack)
	w := watch(t, s.URL+"/world")
	check := func() {
		t.Helper()
		w.inspects("<img src=x", "[U+202E]gnirts")
		if got := browser.Eval[int](w.Tab, `document.querySelectorAll("main script, main img").length`); got != 0 {
			t.Errorf("the text became %d elements", got)
		}
		if title := browser.Eval[string](w.Tab, "document.title"); strings.Contains(title, "owned") {
			t.Errorf("the title is %q", title)
		}
	}
	check()
	s.finish(&taskv1.FinishRequest{Lease: lease, Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
		Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: attack,
	}}})
	w.Wait(shape("job", "failed", "failed"))
	check()
}
