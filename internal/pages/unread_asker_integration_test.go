//go:build integration

package pages_test

import (
	"log/slog"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestAQuestionWhoseAskerIsNotReadCanBeWrittenTo(t *testing.T) {
	t.Parallel()
	input, err := anypb.New(&decisionv1.DecideRequest{Brief: &decisionv1.Brief{
		Title: "Hear about decisions", Options: []*decisionv1.Option{{Key: "yes", Label: "Yes, build it"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// The task that asks is not held, so reading it fails.
	held := map[string]*taskv1.Task{"lost/decide": {Id: "lost/decide", Contract: decision.Decide.Name, Human: true, CompleteInput: input}}
	server := httptest.NewServer(pages.Handler(pages.API{Tasks: heldTasks{held: held}}, "denden", "test", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)

	for name, hand := range map[string]struct {
		screen func(*browser.Tab)
		choose func(*browser.Tab, browser.Point)
	}{"desk": {onADesk, (*browser.Tab).Click}, "phone": {onAPhone, (*browser.Tab).Tap}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			const text = `textarea[name="text"]`
			tab := browser.Open(t, server.URL+"/decision?id=lost%2Fdecide")
			hand.screen(tab)
			tab.Wait(`[...document.querySelectorAll("form .why")].some((c) => c.checkVisibility() &&
				c.textContent.includes("Anyone can read it on the pull request."))`)
			browser.Eval[bool](tab, `(document.querySelector('`+text+`').scrollIntoView({block: "center"}), true)`)
			hand.choose(tab, tab.Middle(text))
			tab.Wait(`document.activeElement.matches('` + text + `')`)
		})
	}
}
