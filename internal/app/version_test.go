package app_test

import (
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/build"
)

func TestVersionPrintsTheCommitWithoutSettingsOrAServer(t *testing.T) {
	t.Parallel()
	var out, notes strings.Builder

	code := app.Run(t.Context(), []string{"version"}, func(key string) string {
		t.Errorf("read the setting %s", key)
		return ""
	}, &out, &notes)

	if code != 0 || out.String() != build.Commit()+"\n" || notes.String() != "" {
		t.Errorf("exit code %d, output %q, notes %q; want 0 and only the commit", code, &out, &notes)
	}
}

func TestVersionTakesNoArguments(t *testing.T) {
	t.Parallel()

	code, output := run(t, nil, "version", "now")

	if code != 2 || !strings.HasPrefix(output.String(), "usage: denden <command>") {
		t.Errorf("exit code %d, output %q; want 2 and usage", code, output)
	}
}
