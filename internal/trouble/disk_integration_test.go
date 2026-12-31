//go:build integration

package trouble

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/davecarr1024/denden/internal/testkit/dbtest"
)

// These tests keep what looks would find on a disk of made-up sizes.

func TestALowDiskIsACaseOnceItLastsAndIsToldOnce(t *testing.T) {
	pool := dbtest.New(t)
	s := New(pool, nil, nil, slog.New(slog.DiscardHandler))
	start := time.Now()    // The looks are ahead of the clock, so that none is stale.
	const unreadable = 101 // More than there can be: the size cannot be read.
	// look finds so many percent left, and returns the title of the case and the
	// names that are to be told.
	look := func(minute int, left uint64) (string, []string) {
		t.Helper()
		var found []Case
		if left != unreadable {
			found = Disk(100, left)
		}
		err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			return keep(t.Context(), tx, found, nil, left != unreadable, start.Add(time.Duration(minute)*time.Minute))
		})
		if err != nil {
			t.Fatal(err)
		}
		report, err := s.Report(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		told, err := s.ToTell(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var title string
		for _, c := range report.Cases {
			title = c.Title
		}
		return title, told
	}
	none := func(minute int, left uint64) {
		t.Helper()
		if title, told := look(minute, left); title != "" || len(told) != 0 {
			t.Fatal(minute, title, told)
		}
	}
	is := func(minute int, left uint64, percent string) string {
		t.Helper()
		title, told := look(minute, left)
		if !strings.HasPrefix(title, "Only "+percent+" of ") || len(told) != 1 || !strings.HasPrefix(told[0], "trouble:disk|low@") {
			t.Fatal(minute, title, told)
		}
		return told[0]
	}
	none(0, 50)
	// A low room that ends before the 30 minutes, and then comes again.
	for minute := 2; minute <= 30; minute += 2 {
		none(minute, 19)
	}
	none(31, 20)
	for minute := 32; minute <= 60; minute += 2 {
		none(minute, 19)
	}
	// One that lasts is told under one name, whatever is left.
	first := is(62, 19, "19%")
	for _, step := range []struct {
		minute  int
		left    uint64
		percent string
	}{{64, 15, "15%"}, {66, 5, "5%"}, {68, 19, "19%"}, {70, unreadable, "19%"}} {
		if name := is(step.minute, step.left, step.percent); name != first {
			t.Fatal(name, first)
		}
	}
	none(72, 20)
	// Nearly full is a case at once, and it stays until there is room.
	is(74, 9, "9%")
	is(76, 15, "15%")
	none(78, 20)
	none(110, 50)
	if again := is(112, 9, "9%"); again == first {
		t.Fatal("a case that came up anew kept its name", again)
	}
}

func TestADiskThatCannotBeKeptFailsTheLook(t *testing.T) {
	pool := dbtest.New(t)
	for text, c := range map[string]struct {
		found []Case
		sized bool
	}{
		"DELETE FROM trouble_waits":                   {Disk(100, 50), true},
		"UPDATE troubles":                             {nil, false},
		"SELECT EXISTS (SELECT FROM troubles WHERE k": {Disk(100, 15), true},
	} {
		broken := dbtest.Breaking(t, pool, text)
		err := pgx.BeginFunc(t.Context(), broken, func(tx pgx.Tx) error {
			return keep(t.Context(), tx, c.found, nil, c.sized, time.Now())
		})
		if err == nil {
			t.Errorf("%s: no error", text)
		}
	}
}
