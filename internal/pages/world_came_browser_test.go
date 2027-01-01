//go:build integration

package pages_test

import (
	"strings"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/develop"
	reviewing "github.com/davecarr1024/denden/internal/review"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestATapOnAReviewShowsItsFindings(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	root := s.change("job", "Ring a bell")
	found := &reviewv1.Findings{Findings: []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "bell.go", "The bell is mute.")}}
	s.records(root, "review", reviewing.Combine.Name,
		&reviewv1.CombineFindingsRequest{Defects: found, Simplifications: &reviewv1.Findings{}}, found)

	w := watch(t, s.URL+"/overview")
	w.Phone(390, 844)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 2 && ` + rested)
	w.Tap(w.Middle(`[data-task="job/review"] .shape`))
	w.inspects("1 finding:", "Blocking, bell.go: The bell is mute.")

	// A new reading that changes nothing in the inspector leaves it as it is.
	w.Wait(`(document.querySelector("#inspect p").dataset.seen = "yes") === "yes"`)
	s.submit(root, "more", tt.Look("rail"))
	w.Wait(`document.querySelectorAll(".point.placed").length === 3 && ` + rested)
	w.inspects("1 finding:", "Blocking, bell.go: The bell is mute.")
	w.Wait(`document.querySelector("#inspect p").dataset.seen === "yes"`)
}

func TestARepairShowsWhatItDidByTouchAndByMouse(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	root := s.change("job", "Ring a bell")
	request := &changev1.ChangeRequest{Repository: &changev1.Repository{Name: "example/bells", Commit: strings.Repeat("0123456789", 4)}, Text: "Ring a bell"}
	patch := func(line string) *changev1.Patch {
		// The contract of a repair takes only a file that a writer may change.
		return &changev1.Patch{Request: request, Title: "Ring the bell", Explanation: "It was mute.", Diff: changing1("internal/bell.go", line)}
	}
	s.records(root, "fix", develop.FixChange.Name, &changev1.FixChangeRequest{Patch: patch("mute"),
		Findings: []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "internal/bell.go", "The bell is mute.")}}, patch("ring"))

	w := watch(t, s.URL+"/overview")
	w.Phone(390, 844)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 2 && ` + rested)
	w.Tap(w.Middle(`[data-task="job/fix"] .shape`))
	w.inspects("For 1 finding: The bell is mute.", "It changed internal/bell.go.")

	desk := watch(t, s.URL+"/overview")
	desk.Resize(1440, 900)
	load(desk.Tab, `location.assign("/world")`)
	desk.Wait(`document.querySelectorAll(".point.placed").length === 2 && ` + rested)
	desk.Click(desk.Middle(`[data-task="job/fix"] .shape`))
	desk.inspects("For 1 finding: The bell is mute.", "It changed internal/bell.go.")
}
