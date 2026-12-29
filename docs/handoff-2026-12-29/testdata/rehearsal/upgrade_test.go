// This file is overlaid onto internal/scheduler in two separate checkouts.
// See upgrade.sh. Each test binary links its own generated contract versions.
package scheduler_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"google.golang.org/protobuf/proto"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/scheduler"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestApprovalUpgradeRehearsal(t *testing.T) {
	mode, phase := os.Getenv("DENDEN_UPGRADE_MODE"), os.Getenv("DENDEN_UPGRADE_PHASE")
	if mode == "" {
		t.Skip("run through upgrade.sh")
	}
	restored := mode == "new"
	if mode != "old" && !restored || decision.Approve.Version != map[string]int32{"old": 1, "new": 2}[mode] {
		t.Fatalf("unexpected %q approval version %d", mode, decision.Approve.Version)
	}
	ctx := t.Context()
	pool, err := postgres.Open(ctx, os.Getenv("DENDEN_UPGRADE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if restored {
		if version, err := postgres.SchemaVersion(ctx, pool); err != nil || version != 8 {
			t.Fatalf("restored schema = %d, %v, want 8", version, err)
		}
	}
	applied, err := postgres.Migrate(ctx, pool, postgres.Migrations())
	if err != nil {
		t.Fatal(err)
	}
	if restored && (len(applied) != 1 || applied[0].Version != 9) {
		t.Fatalf("expected only migration 9, got %d migrations", len(applied))
	}
	s := serve(t, pool, lease)
	s.Service = scheduler.NewService(pool, s.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(name string) bool { return name == decision.Approve.Name },
	})
	if !restored {
		advanceOldWork(t, s, phase)
	}
	// A finished child still matters while its parent could replay submission.
	want := ""
	if restored && phase != "drained" {
		id := "job"
		if phase == "pending" {
			id = "job/approve"
		}
		want = fmt.Sprintf("finish or cancel these first: %s needs version 1 of %s", id, decision.Approve.Name)
	}
	err = scheduler.Preflight(ctx, pool)
	if (want == "" && err != nil) || (want != "" && (err == nil || err.Error() != want)) {
		t.Fatalf("%s %s preflight = %v, want %q", mode, phase, err, want)
	}
	parent, child := tt.Running, tt.Ready
	if phase != "pending" {
		child = tt.Succeeded
	}
	if phase == "drained" {
		parent = tt.Succeeded
	}
	s.expectState("job", parent)
	s.expectState("job/approve", child)
	s.expectState("cancelled", tt.Cancelled)
	q := s.get("job/approve")
	if !q.Human || q.ContractVersion != 1 || q.Stalled != (restored && phase == "pending") {
		t.Fatalf("unexpected human=%t version=%d stalled=%t", q.Human, q.ContractVersion, q.Stalled)
	}
	if phase != "pending" {
		var answer decisionv1.Approval
		if err := q.Outcome.GetValue().UnmarshalTo(&answer); err != nil || answer.GetResponse().GetChoice() != decision.No {
			t.Fatalf("cannot recover the original answer: %v", err)
		}
	}
	for _, root := range []string{"job", "cancelled"} {
		h := s.history(root)
		if len(h) == 0 {
			t.Fatalf("empty history of %s", root)
		}
		data, err := proto.MarshalOptions{Deterministic: true}.Marshal(&taskv1.HistoryResponse{Transitions: h})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(os.Getenv("DENDEN_UPGRADE_DIR"), root+".pb")
		if restored {
			before, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, data) {
				t.Fatalf("history changed for %s: %v", root, err)
			}
		} else if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%s %s preflight %v, histories readable", mode, phase, err)
}

func advanceOldWork(t *testing.T, s server, phase string) {
	t.Helper()
	switch phase {
	case "pending":
		ask := tt.Any(decision.Approve.Name, &decisionv1.ApproveRequest{
			Brief: &decisionv1.Brief{Title: "May this land?", Summary: "A local rehearsal.", Options: []*decisionv1.Option{
				{Key: decision.Yes, Label: "Yes"}, {Key: decision.No, Label: "No"},
			}},
		})
		s.submit("job", tt.Study("review"))
		owner := s.claim("job", offer(study))
		s.submitChild(owner, "approve", ask)
		// The original contract also accepted a standalone approval.
		s.submit("cancelled", ask)
		if err := s.tryCancel("cancelled"); err != nil {
			t.Fatal(err)
		}
	case "replay":
		if _, err := s.tryAnswer("job/approve", &decisionv1.Approval{Response: &decisionv1.Response{Choice: decision.No}}); err != nil {
			t.Fatal(err)
		}
	case "drained":
		s.finish(&taskv1.Lease{Task: "job", Attempt: 1}, note("declined"))
	default:
		t.Fatalf("unknown phase %q", phase)
	}
}
