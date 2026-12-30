//go:build integration

package plans_test

import (
	"log/slog"
	"maps"
	"math"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func start(t *testing.T) *servertest.Server {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), nil)
	server.WaitReady()
	return server
}

func report(t *testing.T, server *servertest.Server, r *planv1.Reading) error {
	t.Helper()
	_, err := server.Plans.ReportReading(t.Context(), connect.NewRequest(&planv1.ReportReadingRequest{Reading: r}))
	return err
}

func readings(t *testing.T, server *servertest.Server) []*planv1.Reading {
	t.Helper()
	response, err := server.Plans.ListReadings(t.Context(), connect.NewRequest(&planv1.ListReadingsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	return response.Msg.Readings
}

func reading(plan string, at time.Time, used int32) *planv1.Reading {
	return &planv1.Reading{Plan: plan, ReadAt: timestamppb.New(at), StopPercent: 80, Windows: []*planv1.Window{
		{Name: "5-hour", UsedPercent: used, ResetsAt: timestamppb.New(at.Add(time.Hour).Truncate(time.Second))},
		{Name: "weekly", UsedPercent: 1},
	}}
}

func TestAtResetFollowsThePaceOfAWindow(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	in := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(at.Add(d)) }
	const day = 24 * time.Hour
	for name, test := range map[string]struct {
		window string
		used   int32
		resets *timestamppb.Timestamp
		now    time.Duration
		left   int32
		known  bool
	}{
		"has reset":           {"other window", 90, in(time.Hour), time.Hour, 80, true},
		"of unknown length":   {"other window", 30, in(time.Hour), 0, 50, false},
		"with no reset time":  {"weekly", 90, nil, 0, -10, false},
		"half of five hours":  {"5-hour", 30, in(150 * time.Minute), 0, 22, true},
		"early in a week":     {"other weekly", 30, in(6 * day), 0, -45, true},
		"longer than a week":  {"weekly", 30, in(30 * day), 0, -140, true},
		"read past the reset": {"weekly", 30, in(-time.Minute), -time.Hour, 50, true},
	} {
		window := &planv1.Window{Name: test.window, UsedPercent: test.used, ResetsAt: test.resets}
		left, known := plans.AtReset(window, 80, at, at.Add(test.now))
		if left != test.left || known != test.known {
			t.Errorf("%s: left %d, known %t, want %d, %t", name, left, known, test.left, test.known)
		}
	}
}

func TestLeftRanksPlansWithRoomAboveUsedUpOnes(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	service := plans.NewService(pool, slog.New(slog.DiscardHandler))
	now := time.Now()
	at := now.Truncate(time.Second).Add(-time.Minute)
	window := func(used int32, resets time.Duration) *planv1.Window {
		return &planv1.Window{Name: "weekly", UsedPercent: used, ResetsAt: timestamppb.New(at.Add(resets))}
	}
	for plan, windows := range map[string][]*planv1.Window{
		"roomy":   {window(10, time.Hour)},
		"overrun": {window(10, time.Hour), window(30, 6*24*time.Hour)},
		"used-up": {window(10, time.Hour), window(80, time.Hour)},
		"reset":   {window(100, 0)},
	} {
		_, err := service.ReportReading(t.Context(), connect.NewRequest(&planv1.ReportReadingRequest{Reading: &planv1.Reading{
			Plan: plan, ReadAt: timestamppb.New(at), StopPercent: 80, Windows: windows,
		}}))
		if err != nil {
			t.Fatal(err)
		}
	}
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()

	got, err := plans.Left(t.Context(), tx, now)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int32{"roomy": 1069, "overrun": 955, "used-up": 0, "reset": 1080}
	if !maps.Equal(got, want) {
		t.Errorf("left = %v, want %v", got, want)
	}
}

// Old and new workers run side by side during an upgrade.
func TestAnOlderReadingNeverReplacesANewerOne(t *testing.T) {
	t.Parallel()
	server := start(t)
	now := time.Now().Truncate(time.Second).Add(-time.Hour)
	newer, other := reading("codex-plan", now, 50), reading("claude-plan", now, 3)

	for _, r := range []*planv1.Reading{reading("codex-plan", now.Add(-time.Minute), 10), newer, reading("codex-plan", now.Add(-time.Second), 20), other} {
		if err := report(t, server, r); err != nil {
			t.Fatal(err)
		}
	}

	got := readings(t, server)
	if len(got) != 2 || !proto.Equal(got[0], other) || !proto.Equal(got[1], newer) {
		t.Errorf("readings = %v, want %v and %v", got, other, newer)
	}
}

func TestAReadingFromAheadDoesNotKeepLaterOnesOut(t *testing.T) {
	t.Parallel()
	server := start(t)
	if err := report(t, server, reading("p", time.Now().Add(24*time.Hour), 10)); err != nil {
		t.Fatal(err)
	}

	if err := report(t, server, reading("p", time.Now(), 30)); err != nil {
		t.Fatal(err)
	}

	if got := readings(t, server)[0].Windows[0].UsedPercent; got != 30 {
		t.Errorf("used = %d, want 30", got)
	}
}

func TestAReadingThatMakesNoSenseIsRefused(t *testing.T) {
	t.Parallel()
	server := start(t)
	for name, spoil := range map[string]func(*planv1.Reading){
		"no plan":       func(r *planv1.Reading) { r.Plan = "" },
		"a long name":   func(r *planv1.Reading) { r.Windows[0].Name = strings.Repeat("x", 101) },
		"a zero byte":   func(r *planv1.Reading) { r.Plan = "a\x00" },
		"over full":     func(r *planv1.Reading) { r.Windows[0].UsedPercent = 101 },
		"below empty":   func(r *planv1.Reading) { r.Windows[0].UsedPercent = -1 },
		"no such reset": func(r *planv1.Reading) { r.Windows[0].ResetsAt = &timestamppb.Timestamp{Seconds: math.MaxInt64} },
		"no windows":    func(r *planv1.Reading) { r.Windows = nil },
		"too many windows": func(r *planv1.Reading) {
			for range 20 {
				r.Windows = append(r.Windows, r.Windows[0])
			}
		},
		"no stop": func(r *planv1.Reading) { r.StopPercent = 0 },
		"no time": func(r *planv1.Reading) { r.ReadAt = nil },
	} {
		r := reading("p", time.Now(), 1)
		spoil(r)
		if err := report(t, server, r); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := readings(t, server); len(got) != 0 {
		t.Errorf("readings = %v", got)
	}
}

func TestWithoutADatabaseReadingsAreUnavailable(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, "postgres://denden:denden@127.0.0.1:1/denden")

	reportErr := report(t, server, reading("p", time.Now(), 1))
	_, listErr := server.Plans.ListReadings(t.Context(), connect.NewRequest(&planv1.ListReadingsRequest{}))

	if connect.CodeOf(reportErr) != connect.CodeUnavailable || connect.CodeOf(listErr) != connect.CodeUnavailable {
		t.Errorf("report: %v, list: %v", reportErr, listErr)
	}
}
