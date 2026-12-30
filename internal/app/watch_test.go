package app_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/davecarr1024/denden/internal/app"
)

func TestAWatchThatIsStoppedNamesNoServer(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	var out, notes bytes.Buffer
	code := app.Run(ctx, []string{"watch"}, func(string) string { return "" }, &out, &notes)
	if code != 0 || out.Len() != 0 || notes.Len() != 0 {
		t.Errorf("exit code %d, output %q, and notes %q; want success and silence", code, &out, &notes)
	}
}
