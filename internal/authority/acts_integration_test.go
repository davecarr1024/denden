//go:build integration

package authority_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	_ "unsafe" // To stand in for the linker.

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

//go:linkname commit github.com/davecarr1024/denden/internal/build.commit
var commit string

// It does not run beside others, because the commit is the program's.
func TestTheActsHaveTheTabsAndTheBoxOfEveryPage(t *testing.T) {
	before := commit
	t.Cleanup(func() { commit = before })
	commit = "0123456789abcdef0123456789abcdef01234567"
	response := httptest.NewRecorder()
	authority.Acts{Pool: dbtest.New(t)}.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, authority.ActsPath, http.NoBody))
	for _, want := range []string{`<a href="/for-you">For you</a>`, `action="/wish"`, `name="key" value="wish-`} {
		if !strings.Contains(response.Body.String(), want) {
			t.Errorf("the page lacks %s:\n%s", want, response.Body)
		}
	}
}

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
