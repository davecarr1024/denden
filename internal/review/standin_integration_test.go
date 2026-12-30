//go:build integration

package review_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

// usedUp is a reviewer whose provider refuses for the quota.
type usedUp struct{ reviewer }

func (usedUp) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{}, &work.Postponement{WaitingFor: "the usage limit to reset", Delay: 30 * time.Minute, QuotaLimited: true}
}

// Claude judges the invariant in Codex's place only for an ordinary change, and only
// after Codex's plan refused that very task. Without routed writes Codex does it.
func TestClaudeStandsInForTheDefectSearchOfAnOrdinaryChange(t *testing.T) {
	answering := reviewer{
		defects: `{"findings":[],"invariant":{"verdict":"pass","file":"worker.go","quote":"package worker",
		  "evidence":"It does one thing."}}`,
		simplifications: `{"findings":[]}`,
	}
	for name, test := range map[string]struct {
		routed, ordinary bool
		codex            model.Model
		plans            []string
	}{
		"used up":      {true, true, usedUp{answering}, []string{"codex-plan", "claude-plan"}},
		"not ordinary": {true, false, usedUp{answering}, []string{"codex-plan"}},
		"not routed":   {false, true, answering, []string{"codex-plan"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newOrigin(t)
			base := o.commit("start", map[string]string{"AGENTS.md": "Keep workers small."})
			head := o.commit("work", map[string]string{"worker.go": "package worker\n"})
			if err := os.MkdirAll(filepath.Join(o.root, "davecarr1024"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(o.root, repository), filepath.Join(o.root, denden)); err != nil {
				t.Fatal(err)
			}
			settings := map[string]string{}
			if test.routed {
				settings[config.RouteWrites] = "1"
			}
			srv := servertest.Start(t, dbtest.URL(dbtest.New(t)), settings)
			s := &system{t, srv, work.Client{Tasks: srv.Tasks, CapMicrodollars: 1_000_000}}
			claude := []work.Implementation{
				review.Simplifications(answering, "claude-plan").Registered(),
				review.AvailableProject(answering, "claude-plan").Registered(),
			}
			startWorker(t, srv.Tasks, srv, claude...)
			h, err := work.Submit(t.Context(), s.client, "review", review.ReviewChange, &reviewv1.ReviewChangeRequest{
				Change: &reviewv1.Change{Repository: denden, Base: base, Head: head}, Ordinary: test.ordinary,
			})
			if err != nil {
				t.Fatal(err)
			}
			offers := review.Implementations(test.codex, "codex-plan", review.Repositories{Local: o.root})
			startWorker(t, srv.Tasks, srv, offers...)
			defects := func() *taskv1.Task {
				got, err := srv.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: h.ID + "/defects"}))
				if err != nil {
					return nil
				}
				return got.Msg.Task
			}
			eventually.Within(t, limit, "the search for defects", func() error {
				if len(defects().GetAttempts()) < len(test.plans) {
					return context.DeadlineExceeded
				}
				return nil
			})
			if test.ordinary {
				if _, err := work.Await(t.Context(), s.client, h); err != nil {
					t.Fatal(err)
				}
			} else {
				time.Sleep(time.Second) // Many polls of both.
			}
			task := defects()
			want := review.AvailableProjectDefects.Name
			if !test.ordinary {
				want = review.FindProjectDefects.Name
			}
			var plans []string
			for _, a := range task.Attempts {
				plans = append(plans, a.Quota)
			}
			if task.Contract != want || len(plans) != len(test.plans) || plans[len(plans)-1] != test.plans[len(test.plans)-1] {
				t.Fatalf("%s was tried by %v, want %s by %v", task.Contract, plans, want, test.plans)
			}
			if len(plans) == 2 && task.Attempts[1].StandsInFor != "codex-plan" {
				t.Errorf("attempts %v", task.Attempts)
			}
		})
	}
}
