//go:build integration

package pages_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const (
	boxed = "wish-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	run   = "https://github.com/example/bells/actions/runs/1"
)

// records runs a task of a request under a contract, to the value that it returns.
func (s *site) records(owner *taskv1.Lease, key, name string, input, value proto.Message) {
	s.t.Helper()
	s.submit(owner, key, tt.Any(name, input))
	s.gives(s.at(name), value)
}

// bringsThings is a request from the box with two rounds of checks, a pull request
// and a landing. The second check's address is not an https one.
func (s *site) bringsThings() {
	s.t.Helper()
	root := s.change(boxed, "<b>Ring</b> a bell")
	// The contracts take a verdict only about the head that was checked, a pull
	// request only for that head, and a landing only of its commit.
	commit := strings.Repeat("0123456789", 4)
	head := &changev1.Head{Repository: &changev1.Repository{Commit: commit}}
	first := &changev1.Checked{Result: changev1.Checked_RESULT_FAILED, RunUrl: run, Log: "The bell is mute."}
	second := &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED, RunUrl: "http://ci.example/runs/2"}
	pull := &changev1.PullRequest{Number: 267, Url: "https://github.com/example/bells/pull/267", Head: head}
	s.records(root, "check-1", publish.CheckChange.Name, &changev1.CheckChangeRequest{}, first)
	s.records(root, "check-2", publish.CheckChange.Name, &changev1.CheckChangeRequest{Head: head}, second)
	s.records(root, "open", publish.OpenChange.Name,
		&changev1.OpenChangeRequest{Patch: &changev1.Patch{Title: "Ring a bell"}, Checked: second}, pull)
	s.records(root, "land", publish.LandChange.Name,
		&changev1.LandChangeRequest{PullRequest: pull}, &changev1.Landing{Commit: commit})
}

// thingBy is a selector of the thing that stands by a task of the request.
func thingBy(key string) string {
	if key != "" {
		key = "/" + key
	}
	return fmt.Sprintf(`.thing[data-beside="%s%s"]`, boxed, key)
}

func TestThingsOutsideComeInWhenARequestIsLookedAtClosely(t *testing.T) {
	t.Parallel()
	for name, screen := range map[string]func(*browser.Tab){"desk": onADesk, "phone": onAPhone} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, time.Hour)
			s.bringsThings()
			w := watch(t, s.URL+"/overview")
			screen(w.Tab)
			load(w.Tab, `location.assign("/world")`)
			press := w.Click
			if name == "phone" {
				press = w.Tap
			}
			w.Wait(`document.querySelectorAll(".point.placed").length === 5 && ` + rested)
			// At the whole map there is a mark, and no name or place for a thing.
			w.Wait(`document.querySelectorAll(".thing").length === 5 &&
				[...document.querySelectorAll(".thing, .thing strong, .tie")].every((n) => !n.checkVisibility())`)
			w.Wait(fmt.Sprintf(`document.querySelector('[data-task="%s/open"] .mark').textContent === "1" &&
				document.querySelector('[data-task="%s/open"] .select').textContent.includes("1 thing outside Denden")`, boxed, boxed))

			press(w.Middle(`.region h2 a`))
			w.Wait(`[...document.querySelectorAll(".region.near .thing")].filter((n) => n.checkVisibility()).length === 5 && ` + rested)
			w.Wait(`[...document.querySelectorAll(".thing")].every((thing) => {
				const a = thing.getBoundingClientRect();
				return [...document.querySelectorAll(".point .shape")].every((shape) => {
					const b = shape.getBoundingClientRect();
					return a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top;
				});
			})`)
			for key, called := range map[string]string{
				"check-1": "GitHub's check: failed", "check-2": "GitHub's check: passed",
				"open": "Pull request 267", "land": "Commit 0123456 on main", "": "Request from the box",
			} {
				w.Wait(fmt.Sprintf(`document.querySelector('%s strong').textContent === %q`, thingBy(key), called))
			}

			// A link is followed by what the page asks for, without leaving for it.
			browser.Eval[any](w.Tab, `addEventListener("click", (event) => {
				const link = event.target.closest("a.details");
				if (link) { event.preventDefault(); window.led = link.target + " " + link.href; }
			}, true)`)
			press(w.Middle(thingBy("check-1") + " .shape"))
			w.inspects("A run of GitHub's check. It failed.", "The bell is mute.", "Made by the task")
			w.Wait(`document.querySelector("body > aside").getAnimations().length === 0 && ` + rested)
			press(w.Middle("#inspect a.details"))
			w.Wait(fmt.Sprintf(`window.led === %q`, "_blank "+run))

			w.click(thingBy("check-2") + " a")
			w.inspects("It passed.", "Made by the task", "Given to the task")
			w.Wait(`!document.querySelector("#inspect a.details")`)
			w.click(thingBy("open") + " a")
			w.inspects("A pull request", "Ring a bell", "Given to the task")
			w.click(thingBy("") + " a")
			w.inspects("It came from the box.", "<b>Ring</b> a bell")
			w.Wait(`!document.querySelector("#inspect b")`)
		})
	}
}

func TestTheWorldSaysWhereATextCameFromAndCountsWhatItLeavesOut(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	comment := s.change("ask-7", "Ring twice")
	// A verdict, a pull request and a landing that name nothing make no thing.
	s.records(comment, "open", publish.OpenChange.Name,
		&changev1.OpenChangeRequest{Checked: &changev1.Checked{}}, &changev1.PullRequest{})
	s.records(comment, "land", publish.LandChange.Name, &changev1.LandChangeRequest{},
		&changev1.Landing{Reasons: []string{"not yet"}})
	// A thing shows only the beginning of a long text.
	start := strings.Repeat("ding ", 16)
	s.records(comment, "check", publish.CheckChange.Name, &changev1.CheckChangeRequest{},
		&changev1.Checked{Result: changev1.Checked_RESULT_FAILED, Log: start + "dong"})
	many := s.change("many", "Ring often")
	for i := range 21 {
		s.records(many, fmt.Sprintf("check-%d", i), publish.CheckChange.Name, &changev1.CheckChangeRequest{},
			&changev1.Checked{Result: changev1.Checked_RESULT_PASSED, RunUrl: fmt.Sprintf("%s%d", run, i)})
	}
	s.expect("/world", http.StatusOK, "Comment on GitHub", "It came from a comment on GitHub.",
		"Request, source unknown", "2 things outside Denden not drawn", start+"…")
}
