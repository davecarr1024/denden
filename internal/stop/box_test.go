package stop_test

import (
	"net/http"
	"strings"
	"testing"
	_ "unsafe" // To stand in for the linker.

	"github.com/davecarr1024/denden/internal/stop"
)

//go:linkname commit github.com/davecarr1024/denden/internal/build.commit
var commit string

// It does not run beside others, because the commit is the program's.
func TestThePageThatStopsHasTheBoxOfARequest(t *testing.T) {
	before := commit
	t.Cleanup(func() { commit = before })
	url := serve(t, &den{})

	commit = "0123456789abcdef0123456789abcdef01234567"
	status, body := send(t, http.MethodGet, url+stop.Path, "", "")
	expect(t, status, body, http.StatusOK, `action="/wish"`, `name="key" value="wish-`, "count up to 5 dollars", `value="stop"`)

	commit = before
	status, body = send(t, http.MethodGet, url+stop.Path, "", "")
	expect(t, status, body, http.StatusOK, `value="stop"`)
	if before == "" && strings.Contains(body, `action="/wish"`) {
		t.Errorf("a server without a commit shows the box:\n%s", body)
	}
}
