package stop_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// Whoever would start something beside a held request must not take every request for
// held where the server cannot say.
func TestAServerThatKnowsNoHoldsIsAnErrorToWhoeverWouldNotWait(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		control    stop.Control
		held, fail bool
	}{
		"holds":    {control: &holdingDen{}, held: true},
		"no holds": {control: &den{}, fail: true},
	} {
		logs := &servertest.Logs{}
		server := httptest.NewServer(stop.Handler(test.control, stop.Owner{}, "den start", nil, logs.Logger()))
		t.Cleanup(server.Close)
		held, err := stop.AskHeldOrFail(http.DefaultClient, server.URL)(t.Context(), "a&b")
		if held != test.held || (err != nil) != test.fail {
			t.Errorf("%s: held is %v, %v", name, held, err)
		}
	}
}
