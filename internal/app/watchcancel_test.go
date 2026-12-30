package app_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/app"
)

func TestACancellationFromAWatchWritesOnlyLinesToItsLog(t *testing.T) {
	t.Parallel()
	// Nothing listens there, so the task cannot be read.
	getenv := func(key string) string {
		if key == "DENDEN_SERVER_URL" {
			return "http://127.0.0.1:1"
		}
		return ""
	}
	var out, notes bytes.Buffer
	code := app.Run(t.Context(), []string{"watch-cancel", "ask-1", "running", "wrong-scope"}, getenv, &out, &notes)
	if code != 1 || strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), `"why":"unread"`) ||
		notes.String() != "denden: nothing was cancelled: unread\n" || strings.Contains(out.String(), "127.0.0.1") {
		t.Errorf("exit code %d, output %q, and notes %q", code, &out, &notes)
	}

	out.Reset()
	notes.Reset()
	code = app.Run(t.Context(), []string{"watch-cancel", "ask-1", "running", "a whim"}, getenv, &out, &notes)
	if code != 2 || out.Len() != 0 || !strings.HasPrefix(notes.String(), "usage:") {
		t.Errorf("exit code %d, output %q, and notes %q; want the usage beside the log", code, &out, &notes)
	}
}
