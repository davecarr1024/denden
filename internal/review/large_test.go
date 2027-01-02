package review_test

import (
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/review"
)

// The patch beside the same difference, and a section that nobody is shown, would each
// take this change over the limit. The lines are long, because reading very many of them
// can take longer than a test waits.
func TestBytesThatNobodyIsShownDoNotCount(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	// About 220 KB that nobody is shown, and a file of about 300 KB.
	design := "<a name=\"one\"></a>\n## One\n\n`big.txt` is read.\n\n" +
		"<a name=\"two\"></a>\n## Two\n\n" + strings.Repeat(strings.Repeat("unrelated ", 100)+"\n", 220)
	base := o.commit("start", map[string]string{"docs/design.md": design})
	big := strings.Repeat(strings.Repeat("a line of text ", 67)+"\n", 300) + "the last line\n"
	head := o.commit("add much", map[string]string{"big.txt": big})
	m := reviewer{defects: `{"findings":[]}`, simplifications: `{"findings":[]}`, questions: make(chan string, 2)}
	s := start(t, o, m)

	_, err := run(s, "r", review.ReviewChange, request(base, head))

	if err != nil {
		t.Fatal(err)
	}
	// The two searches may run in either order.
	defects := <-m.questions
	if other := <-m.questions; strings.Contains(defects, "needless parts") {
		defects = other
	}
	for _, shown := range []string{
		"`big.txt` is read.", "sections, which are not shown here: Two]", "+the last line",
		"is the patch of this commit", "# File big.txt, after the change",
	} {
		if !strings.Contains(defects, shown) {
			t.Errorf("the reviewer is not shown %q", shown)
		}
	}
}
