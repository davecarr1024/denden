package review_test

import (
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/review"
)

// The patch beside the same difference, and a section that nobody is shown, would each
// take this change over the limit.
func TestBytesThatNobodyIsShownDoNotCount(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	// The lines are long, because cutting many short ones takes long with the race detector.
	line := strings.Repeat("word ", 200) + "\n"
	design := "<a name=\"one\"></a>\n## One\n\n`big.txt` is read.\n\n" +
		"<a name=\"two\"></a>\n## Two\n\n" + strings.Repeat(line, 300)
	base := o.commit("start", map[string]string{"docs/design.md": design})
	head := o.commit("add much", map[string]string{"big.txt": strings.Repeat(line, 270) + "the last line\n"})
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
