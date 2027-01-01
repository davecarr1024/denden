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

func TestLeftRanksPlansWithRoomAboveUsedUpOnes(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	service := plans.NewService(pool, slog.New(slog.DiscardHandler))
	at := time.Now().Truncate(time.Second).Add(-time.Minute)
	now := at.Add(time.Minute)
	window := func(used int32, resets time.Duration) *planv1.Window {
		return &planv1.Window{Name: "weekly", UsedPercent: used, ResetsAt: timestamppb.New(at.Add(resets))}
	}
	short := func(used int32, resets time.Duration) *planv1.Window {
		w := window(used, resets)
		w.Name = "5-hour"
		return w
	}
	// "soon" and "later" are both heading to have 57 left.
	soon := window(21, 12*time.Hour+time.Minute)
	later := window(10, 84*time.Hour+time.Minute)
	for plan, windows := range map[string][]*planv1.Window{
		"roomy":   {window(10, time.Hour)},
		"overrun": {window(10, time.Hour), window(30, 6*24*time.Hour)},
		"used-up": {window(10, time.Hour), window(80, time.Hour)},
		"reset":   {window(100, 0)},
		"soon":    {soon},
		"later":   {later},
		// The order of two weekly windows does not change the rank.
		"soon-first":  {soon, later},
		"later-first": {later, soon},
		// A five-hour window with room does not hold a plan back.
		"busy-hours":  {short(50, time.Hour+time.Minute), soon},
		"short-out":   {short(70, 4*time.Hour+time.Minute), soon},
		"far":         {window(0, 30*24*time.Hour)},
		"no-time":     {{Name: "weekly", UsedPercent: 10}},
		"only-5-hour": {short(0, 0)},
		"live-5-hour": {short(10, time.Hour+time.Minute)},
		// Only the window named "weekly" scales the rank.
		"other-weekly": {soon, {Name: "Fable weekly", UsedPercent: 0, ResetsAt: timestamppb.New(at.Add(7 * 24 * time.Hour))}},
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
	want := map[string]int32{
		"roomy": 12592, "overrun": 955, "used-up": 0, "reset": 1080,
		"soon": 1798, "later": 1114, "busy-hours": 1798, "short-out": 852,
		"far": 1040, "no-time": 1070, "only-5-hour": 1080,
		"soon-first": 1114, "later-first": 1114,
		"live-5-hour": 1066, "other-weekly": 1798,
	}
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
