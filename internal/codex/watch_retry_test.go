package codex

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestTheWaitAfterAFailureGrowsUpToFiveMinutes(t *testing.T) {
	t.Parallel()
	var waits []time.Duration
	var wait time.Duration
	for range 7 {
		wait = sooner(wait, 15*time.Minute)
		waits = append(waits, wait)
	}
	s := time.Second
	if want := []time.Duration{15 * s, 30 * s, 60 * s, 120 * s, 240 * s, 300 * s, 300 * s}; !slices.Equal(waits, want) {
		t.Errorf("waited %v, want %v", waits, want)
	}
}

// The program is away for the first reading, and then there.
func TestAWatchSaysOnceThatReadingsWorkAgain(t *testing.T) {
	t.Parallel()
	program := filepath.Join(t.TempDir(), "codex")
	cli := CLI{Program: program, Unstored: func() bool { return false }}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var told []bool

	cli.Watch(ctx, time.Millisecond, func(err error) {
		told = append(told, err != nil)
		if err == nil {
			stop()
			return
		}
		script := "#!/bin/sh\nread -r a; read -r b; read -r c\n" +
			`echo '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":5}}}}'` + "\n"
		if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
			t.Error(err)
			stop()
		}
	})

	if !slices.Equal(told, []bool{true, false}) {
		t.Errorf("was told of failures %v, want one and then none", told)
	}
}

func TestAWatchReadsSoonWhileAReadingIsNotStored(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	asked := 0
	program := filepath.Join(t.TempDir(), "codex")
	script := "#!/bin/sh\nread -r a; read -r b; read -r c\n" +
		`echo '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":5}}}}'` + "\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	cli := CLI{Program: program, Unstored: func() bool {
		if asked++; asked == 2 {
			stop()
		}
		return true
	}}

	cli.Watch(ctx, time.Millisecond, func(err error) { t.Error(err) })

	if asked != 2 {
		t.Errorf("asked %d times whether a reading was stored", asked)
	}
}
