//go:build integration

package pages_test

import (
	"testing"
	"time"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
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
