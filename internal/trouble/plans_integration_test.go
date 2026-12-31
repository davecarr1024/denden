//go:build integration

package trouble_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/trouble"
)

// read stores a reading of a plan that stops at 90 percent, with one window.
func (d *den) read(plan, window string, used int, age, resetsIn time.Duration) {
	d.t.Helper()
	d.exec(`INSERT INTO plan_readings (plan, read_at, stop_percent, windows)
		VALUES ($1, now() - make_interval(secs => $2), 90,
			jsonb_build_array(jsonb_build_object('name', $3::text, 'usedPercent', $4::int, 'resetsAt', $5::text)))
		ON CONFLICT (plan) DO UPDATE SET read_at = excluded.read_at, windows = excluded.windows`,
		plan, age.Seconds(), window, used, time.Now().Add(resetsIn).UTC().Format(time.RFC3339))
}

func TestOnlyAPlanThatWillNotLastIsACase(t *testing.T) {
	const week = 7 * 24 * time.Hour
	for name, c := range map[string]struct {
		plan, window  string
		used          int
		age, resetsIn time.Duration
		title         string
	}{
		"a week":              {"codex-plan", "weekly", 80, 0, week / 2, "Codex's week runs out before it resets"},
		"five hours":          {"claude-plan", "5-hour", 80, 0, 3 * time.Hour, "Claude's 5 hours run out before they reset"},
		"a part of another":   {"other", "big weekly", 80, 0, week / 2, "other's big week runs out before it resets"},
		"lasts":               {"codex-plan", "weekly", 20, 0, week / 2, ""},
		"used up as it ends":  {"codex-plan", "weekly", 90, 0, time.Minute, ""},
		"a stale reading":     {"codex-plan", "weekly", 80, 61 * time.Minute, week / 2, ""},
		"a window that reset": {"codex-plan", "weekly", 80, time.Minute, -time.Second, ""},
		"an unknown length":   {"codex-plan", "monthly", 80, 0, week / 2, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDen(t)
			d.read(c.plan, c.window, c.used, c.age, c.resetsIn)
			d.look()
			got := report(t, d.s).Cases
			// Only a week is worth a phone.
			if c.title == "" && len(got) != 0 || c.title != "" && (len(got) != 1 || got[0].Title != c.title || got[0].Task != "" || got[0].Quiet != (c.window == "5-hour")) {
				t.Fatal(got)
			}
		})
	}
}

func TestAPlanThatWillNotLastIsToldOnceInItsWindow(t *testing.T) {
	d := newDen(t)
	d.s = without(trouble.New(d.pool, d.tasks, func(context.Context) (bool, error) { return true, nil }, slog.New(slog.DiscardHandler)))
	d.s.Ask, d.s.Settle, d.s.NoRequests = d.service(d.pool).Ask, 0, true
	d.s.StopPage = "https://den.example/stop"
	d.read("codex-plan", "weekly", 80, 0, 72*time.Hour)
	d.look() // Also while Den is stopped.
	id, brief := d.card()
	if optionKeys(brief) != "no" || brief.Options[0].Label != "Keep going" || len(brief.Links) != 1 || brief.Links[0].GetUrl() != "https://den.example/stop" || len(brief.Sections) != 0 ||
		!strings.HasPrefix(brief.Summary, "80% is used of the 90% where Den stops, and it resets on ") ||
		!strings.Contains(brief.Summary, "The Stop page stops everything, not only this plan.") {
		t.Fatal(brief)
	}
	d.answer(id, &decisionv1.Response{TellMore: true})
	d.look()
	second, brief := d.card()
	if second == id || brief.Reply != "That is all there is. I act only on the button." {
		t.Fatal(second, brief.Reply)
	}
	d.answer(second, &decisionv1.Response{Choice: "no"})
	d.look()
	// Gone for long, and back in the same window.
	d.exec("UPDATE troubles SET seen_at = seen_at - interval '1 hour'")
	d.look()
	if got := report(t, d.s).Cases; len(got) != 0 || len(d.told()) != 0 || len(d.asked) != 0 {
		t.Fatal(got, d.told(), d.asked)
	}
	// Once the longest window is over, the case is forgotten.
	d.exec("UPDATE troubles SET seen_at = seen_at - interval '1 hour', found_at = found_at - interval '8 days'")
	d.exec("DELETE FROM plan_readings")
	d.look()
	var kept int
	if err := d.pool.QueryRow(t.Context(), "SELECT count(*) FROM troubles").Scan(&kept); err != nil || kept != 0 {
		t.Fatal(kept, err)
	}
}

func TestACardOfAPlanWhoseReadingIsGoneSaysWhatIsKnown(t *testing.T) {
	d := newDen(t)
	d.tasks.submit = context.Canceled
	d.read("codex-plan", "weekly", 80, 0, 72*time.Hour)
	d.look()
	d.tasks.submit = nil
	d.exec("DELETE FROM plan_readings")
	tap(t, d.s, "same-origin", report(t, d.s).Cases[0].Key)
	if _, brief := d.card(); !strings.HasPrefix(brief.Summary, "Codex's week runs out before it resets. Work moves") {
		t.Fatal(brief.Summary)
	}
}

func TestReadingsThatCannotBeReadFailTheLook(t *testing.T) {
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), "DROP TABLE plan_readings"); err != nil {
		t.Fatal(err)
	}
	s := without(trouble.New(pool, &lister{}, running, slog.New(slog.DiscardHandler)))
	if err := s.Look(t.Context()); err == nil || !strings.Contains(err.Error(), "readings") {
		t.Fatal(err)
	}
}
