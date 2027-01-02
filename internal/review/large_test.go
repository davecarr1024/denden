package review_test

import (
	"strings"
	"testing"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/review"
)

// The patch beside the same difference, and a section that nobody is shown, would each
// take this change over the limit. Only the material is asked for, because every further
// step would carry it once more, and the test would take longer than it waits.
func TestBytesThatNobodyIsShownDoNotCount(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	// About 220 KB that nobody is shown, and a file of about 300 KB.
	design := "<a name=\"one\"></a>\n## One\n\n`big.txt` is read.\n\n" +
		"<a name=\"two\"></a>\n## Two\n\n" + strings.Repeat(strings.Repeat("unrelated ", 100)+"\n", 220)
	base := o.commit("start", map[string]string{"docs/design.md": design})
	big := strings.Repeat(strings.Repeat("a line of text ", 67)+"\n", 300) + "the last line\n"
	head := o.commit("add much", map[string]string{"big.txt": big})
	s := start(t, o, reviewer{})

	got, err := run(s, "r", review.Prepare, &reviewv1.PrepareReviewRequest{Change: request(base, head).Change})

	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.Files[0].Text != big || !strings.Contains(got.Difference, "+the last line") {
		t.Error("the changed file or the difference is not whole")
	}
	if len(got.Rules) != 1 || !strings.Contains(got.Rules[0].Text, "`big.txt` is read.") ||
		!strings.Contains(got.Rules[0].Text, "sections, which are not shown here: Two]") || strings.Contains(got.Rules[0].Text, "unrelated") {
		t.Error("the design is not cut to what a reviewer is shown")
	}
	if len(got.Commits) != 1 || !strings.Contains(got.Commits[0].Patch, "is the patch of this commit") {
		t.Error("the patch is kept beside the same difference")
	}
}
