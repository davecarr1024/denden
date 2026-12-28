package program_test

import (
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/program"
)

func TestOnlyTheBeginningOfTheOutputIsKept(t *testing.T) {
	t.Parallel()
	var output program.Output
	for _, part := range []string{strings.Repeat("a", 4<<20-1), "bc", "d"} {
		if n, err := output.Write([]byte(part)); n != len(part) || err != nil {
			t.Fatalf("wrote %d of %d, %v", n, len(part), err)
		}
	}
	if kept := output.Bytes(); len(kept) != 4<<20 || kept[len(kept)-1] != 'b' {
		t.Errorf("kept %d bytes", len(kept))
	}
}

func TestAnExplanationIsCutShort(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"short":                        "short",
		strings.Repeat("a", 499) + "é": strings.Repeat("a", 499) + " [...]",
		strings.Repeat("a", 500):       strings.Repeat("a", 500),
	} {
		if got := program.Short(text); got != want {
			t.Errorf("%d bytes became %q", len(text), got)
		}
	}
}

func TestTheLastLineIsNotBlank(t *testing.T) {
	t.Parallel()
	if got := program.LastLine("first\nlast\n\n"); got != "last" {
		t.Errorf("last line = %q", got)
	}
}
