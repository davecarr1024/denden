//go:build integration

package pages_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestWhatBreaksMostOftenLeadsToItsLessonByTouch(t *testing.T) {
	t.Parallel()
	// A long name without a space must not widen the page.
	lessons := []keptLesson{
		learnedTimes("internal/x/x.go", 3, time.Hour),
		learnedTimes("internal/x/"+strings.Repeat("long", 40)+".go", 2, time.Hour),
	}
	server := httptest.NewServer(lessonPages(lessonAPI(changeBook{}, lessonShelf{lessons: lessons})))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/knowledge")
	tab.Phone(390, 844)
	tab.Wait(`(() => { const part = document.querySelector("#recurring");
		return !!part && part.querySelector("li").checkVisibility() && part.innerText.includes("learned 3 times") &&
			document.documentElement.scrollWidth <= window.innerWidth })()`)
	const link = `#recurring li a`
	browser.Eval[bool](tab, `(document.querySelector('`+link+`').scrollIntoView({block: "center"}), true)`)
	tab.Tap(tab.Middle(link))
	tab.Arrives("/item")
	tab.Wait(`location.search.includes("version=3")`)
}

func TestWhatKeepsGoingWrongLeadsOnByTouch(t *testing.T) {
	t.Parallel()
	// A long name without a space must not widen the page.
	choice := choiceAt(t, 10, 2, picks("f-1"), recurs("f-1", "GitHub's check failed on Test"+strings.Repeat("Long", 40), 3))
	change := &taskv1.Task{Id: choice.Id + "-change", Contract: develop.DevelopChange.Name, State: taskv1.State_STATE_READY}
	server := httptest.NewServer(decidedHandler(decided{tasks: []*taskv1.Task{change, choice}}, taught{lessons: 2}))
	t.Cleanup(server.Close)
	for name, test := range map[string]struct{ link, path, there string }{
		"the choice":  {`#recurring a[href="/task?id=next-2026122710"]`, "/task", `location.search === "?id=next-2026122710"`},
		"the change":  {`#recurring a[href="/task?id=next-2026122710-change"]`, "/task", `location.search === "?id=next-2026122710-change"`},
		"the lessons": {`a[href="/bootstrap#lessons"]`, "/bootstrap", `!!document.querySelector("#lessons")`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tab := browser.Open(t, server.URL+"/knowledge")
			tab.Phone(390, 844)
			tab.Wait(`(() => { const part = document.querySelector("#recurring");
				return !!part && part.querySelector("li").checkVisibility() && part.innerText.includes("In 3 requests. Taken up") &&
					document.documentElement.scrollWidth <= window.innerWidth })()`)
			browser.Eval[bool](tab, `(document.querySelector('`+test.link+`').scrollIntoView({block: "center"}), true)`)
			tab.Tap(tab.Middle(test.link))
			tab.Arrives(test.path)
			tab.Wait(test.there)
		})
	}
}
