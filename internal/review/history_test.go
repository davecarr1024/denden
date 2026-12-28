package review_test

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/review"
)

// A commit that changes no file can still say what must not be said.
func TestCommitsThatChangeNoFileAreReviewed(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"a": "1\n"})
	head := o.commit("the password is hunter2", nil)
	m := reviewer{
		defects: `{"findings":[]}`, simplifications: `{"findings":[]}`,
		questions: make(chan string, 2), schemas: make(chan string, 2),
	}
	s := start(t, o, m)

	_, err := run(s, "r", review.ReviewChange, request(base, head))

	if err != nil || len(m.questions) != 2 {
		t.Fatalf("%d questions, %v", len(m.questions), err)
	}
	if question := <-m.questions; !strings.Contains(question, "hunter2") {
		t.Errorf("question = %s", question)
	}
	// There is no file to list.
	if schema := <-m.schemas; !strings.Contains(schema, `"file": {"type": "string"},`) {
		t.Errorf("schema = %s", schema)
	}
}

func TestAFindingMayNameAFileThatTheChangeDoesNotKeep(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	base := o.commit("start", map[string]string{"a": "1\n"})
	o.commit("add", map[string]string{"a": "2\n", "secret": "hunter2\n"})
	head := o.commit("take it back", map[string]string{"a": "1\n", "secret": ""})
	m := reviewer{
		defects:         `{"findings":[{"rank":"blocking","file":"secret","problem":"private"}]}`,
		simplifications: `{"findings":[{"rank":"minor","file":"a","problem":"needless"}]}`,
		questions:       make(chan string, 2),
	}
	s := start(t, o, m)

	got, err := run(s, "r", review.ReviewChange, request(base, head))

	if err != nil {
		t.Fatal(err)
	}
	want := &reviewv1.Findings{Findings: []*reviewv1.Finding{
		{Rank: reviewv1.Rank_RANK_BLOCKING, File: "secret", Problem: "private", Source: "defects"},
		{Rank: reviewv1.Rank_RANK_MINOR, File: "a", Problem: "needless", Source: "simplifications"},
	}}
	if !proto.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
	question := <-m.questions
	for _, shown := range []string{"+hunter2", "# File secret is deleted", "# File a, after the change\n\n1\n"} {
		if !strings.Contains(question, shown) {
			t.Errorf("the reviewer is not shown %q", shown)
		}
	}
}

func TestAFileUnderGenIsNotRead(t *testing.T) {
	t.Parallel()
	o := newOrigin(t)
	// Larger than the material may be, while its patch is small.
	large := strings.Repeat("// a line\n", 90_000)
	base := o.commit("start", map[string]string{"gen/big.go": large})
	head := o.commit("one more line", map[string]string{"gen/big.go": large + "// more\n"})
	s := start(t, o, reviewer{})

	got, err := run(s, "r", review.Prepare, &reviewv1.PrepareReviewRequest{Change: request(base, head).Change})

	if err != nil || !slices.Equal(got.Unshown, []string{"gen/big.go"}) || len(got.Files) != 0 {
		t.Errorf("unshown = %q, files = %d, %v", got.GetUnshown(), len(got.GetFiles()), err)
	}
}
