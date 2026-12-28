//go:build integration

package pages_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestATaskPageLeadsToWhereItsQuestionIsAnswered(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	s.submit(nil, "old", tt.Review("draft"))
	s.expect("/task?id=ask", http.StatusOK, `href="/decision?id=ask"`, "scripts/denden answer ask")

	// A question without a brief is answered only at a terminal.
	s.lacks("/task?id=old", "/decision?")

	if got := s.post("same-origin", "id=ask&choice=yes"); got != http.StatusSeeOther {
		t.Fatalf("the answer gave %d", got)
	}
	s.lacks("/task?id=ask", "/decision?")
}

// lacks checks that a page is there and does not show a part.
func (s *site) lacks(path, part string) {
	s.t.Helper()
	got, body := servertest.Get(s.t, s.URL+path)
	if got != http.StatusOK || strings.Contains(body, part) {
		s.t.Errorf("%s = %d, want a page without %q:\n%s", path, got, part, body)
	}
}
