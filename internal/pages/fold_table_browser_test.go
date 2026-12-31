//go:build integration

package pages_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
)

// wordsAreWhole is JavaScript for whether each word of what a selector matches
// stands on one line.
const wordsAreWhole = `((selector) => [...document.querySelectorAll(selector)].every((n) => {
	const walk = document.createTreeWalker(n, NodeFilter.SHOW_TEXT);
	for (let text; (text = walk.nextNode());) {
		for (const word of text.data.matchAll(/\S+/g)) {
			const range = document.createRange();
			range.setStart(text, word.index);
			range.setEnd(text, word.index + word[0].length);
			if (range.getClientRects().length > 1) return false;
		}
	}
	return true;
}))`

// scrolls is JavaScript for whether what a selector matches is a table that fits
// into the page, and holds more than it shows.
const scrolls = `((table) => getComputedStyle(table).overflowX === "auto" && table.scrollWidth > table.clientWidth &&
	table.getBoundingClientRect().right <= document.querySelector("main").getBoundingClientRect().right + 1)`

func TestTheTablesOfExecutionKeepTheirWordsWhole(t *testing.T) {
	t.Parallel()
	const done = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
	var tasks []*taskv1.Task
	for _, id := range []string{"ring", "bell"} {
		a := ran(1, id+strings.Repeat("longworker", 20), done, 2*time.Minute, time.Minute)
		a.Build, a.Implementation = "0123456789abcdef0123", "pen"
		tasks = append(tasks, attempted(t, id, id, taskv1.State_STATE_SUCCEEDED, a))
	}
	server := httptest.NewServer(pages.Handler(around(long{tasks: tasks}), "denden", "", nil))
	t.Cleanup(server.Close)

	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tab := browser.Open(t, server.URL+"/execution")
			hand.screen(tab)
			for _, summary := range []string{"#input summary", "#timeline summary"} {
				reach(tab, func(at browser.Point) { hand.choose(tab, at) }, summary)
			}
			tab.Wait(`document.querySelector("#input details").open && document.querySelector("#timeline details").open &&
				document.querySelectorAll("#runs td[data-label=Commit]").length === 2`)

			if name == "phone" {
				// Each row stays a block, so there is nothing to scroll sideways.
				tab.Wait(`["#workers", "#workers td", "#runs", "#runs td"].every((s) => getComputedStyle(document.querySelector(s)).display === "block")`)
				tab.Wait(wordsAreWhole + `("#input summary h2, #timeline summary h2, #runs td[data-label=Commit]")`)
				tab.Wait(`document.documentElement.scrollWidth <= 390`)
				return
			}
			tab.Wait(wordsAreWhole + `("#workers th, #runs th, #workers td[data-label=Worker], #runs td[data-label=Worker], #runs td[data-label=Commit]")`)
			tab.Wait(`document.documentElement.scrollWidth <= 1440`)
			for _, table := range []string{"#workers", "#runs"} {
				tab.Wait(scrolls + `(document.querySelector("` + table + `"))`)
				// The last column can be brought into the table's own view.
				browser.Eval[bool](tab, `(document.querySelector("`+table+`").scrollLeft = 1e6, true)`)
				tab.Wait(`((table) => table.scrollLeft > 0 && table.querySelector("th:last-child").getBoundingClientRect().right <=
					table.getBoundingClientRect().right + 1)(document.querySelector("` + table + `"))`)
			}
		})
	}
}

func TestTheStoredRecordKeepsItsWordsWhole(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	_, err := s.items.PutVersion(t.Context(), connect.NewRequest(knowledgetest.Request("facts/"+strings.Repeat("longname", 20), 0, "text")))
	s.must(err)
	tab := browser.Open(t, s.URL+"/knowledge")
	onADesk(tab)
	const (
		fold  = `details[data-fold="stored record"]`
		table = fold + ` table`
	)
	reach(tab, tab.Click, fold+" summary")
	tab.Wait(`document.querySelector('` + fold + `').open`)
	tab.Wait(wordsAreWhole + `('` + table + ` th, ` + table + ` td:first-child')`)
	tab.Wait(scrolls + `(document.querySelector('` + table + `'))`)
	tab.Wait(`document.documentElement.scrollWidth <= 1440`)
}
