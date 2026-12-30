//go:build integration

package authority_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func TestThePageShowsWhoDidWhat(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	acts := authority.Acts{Pool: dbtest.New(t), Log: logs.Logger()}
	show := func() (int, string) {
		response := httptest.NewRecorder()
		acts.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, authority.ActsPath, http.NoBody))
		return response.Code, response.Body.String()
	}
	if status, body := show(); status != http.StatusOK || !strings.Contains(body, "Nothing yet.") {
		t.Errorf("before anything was done: %d\n%s", status, body)
	}

	gone, cancel := context.WithCancel(t.Context())
	cancel() // Whoever closes the page has still done it.
	acts.Record(gone, authority.Act{Who: "ann<b>\u202e", What: "/decide", Subject: "a\x00b"})
	acts.Record(t.Context(), authority.Act{Who: "bob", What: "Cancel", Subject: "c"})

	status, body := show()
	first, second := strings.Index(body, "<td>bob</td><td>Cancel</td><td>c</td>"), strings.Index(body, "<td>ann&lt;b&gt;[U&#43;202E]</td><td>/decide</td><td>ab</td>")
	if status != http.StatusOK || first < 0 || second < first {
		t.Errorf("status %d, and the page does not show both, latest first:\n%s", status, body)
	}

	if _, err := acts.Pool.Exec(t.Context(), "DROP TABLE acts"); err != nil {
		t.Fatal(err)
	}
	acts.Record(t.Context(), authority.Act{Who: "bob"})
	if len(logs.Find("what a person did was not recorded", nil)) != 1 {
		t.Error("a lost record is not in the log")
	}
	if status, _ := show(); status != http.StatusServiceUnavailable {
		t.Errorf("without its table the page answers %d", status)
	}
}
