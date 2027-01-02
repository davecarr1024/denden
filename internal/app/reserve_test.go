//go:build integration

package app_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/project"
	reviews "github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

// scriptCodex stands in for Codex with a window of that many minutes, used that far.
// With 0 minutes it does not say how long the window is. It notes in the file asked
// each time its model is asked.
func scriptCodex(t *testing.T, used, minutes int, asked string) {
	t.Helper()
	length := "null"
	if minutes != 0 {
		length = fmt.Sprint(minutes)
	}
	// One answer serves both questions.
	standIn(t, "codex", fmt.Sprintf(`if [ "$1" = app-server ]; then
 read -r a; read -r b; read -r c
 echo '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":%d,"windowDurationMins":%s,"resetsAt":4000000000}}}}'
 exit 0
fi
cat >/dev/null
echo asked >>'%s'
printf '%%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":"{\"reason\":\"so\",\"loosens\":\"no\",\"costs\":\"no\",\"lasts\":\"no\",\"findings\":[],\"invariant\":{\"verdict\":\"pass\",\"file\":\"worker.go\",\"quote\":\"package worker\",\"evidence\":\"It does one thing.\"}}"}}'
echo '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}'
`, used, length, asked))
}

// defectSearch asks for a search for defects that another plan may take.
func defectSearch() *reviewv1.AvailableProjectDefectsRequest {
	return &reviewv1.AvailableProjectDefectsRequest{
		Material: &reviewv1.Material{
			Change:  &reviewv1.Change{Repository: project.Repository, Base: strings.Repeat("a", 40), Head: strings.Repeat("b", 40)},
			Commits: []*reviewv1.Commit{{Id: strings.Repeat("b", 40), Message: "work"}},
			Files:   []*reviewv1.File{{Path: "worker.go", Text: "package worker\n"}},
		},
		Ref: project.Composition(project.Repository), Invariant: project.Definition(),
	}
}

// The refusal below the ceiling is one that Claude stands in for, although the
// reading of Codex's plan still shows room.
func TestClaudeStandsInForTheSearchThatCodexKeepsOff(t *testing.T) {
	asked := filepath.Join(t.TempDir(), "asked")
	scriptCodex(t, 78, 10080, asked)
	standIn(t, "claude", `cat >/dev/null
echo '{"type":"result","structured_output":{"findings":[],"invariant":{"verdict":"pass","file":"worker.go","quote":"package worker","evidence":"It does one thing."}},"total_cost_usd":0}'
`)
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), map[string]string{config.RouteWrites: "1"})
	server.WaitReady()
	worker(t, map[string]string{
		config.ServerURL: server.URL, config.WorkerName: "codex", config.Review: "codex", config.CodexPlanCeiling: "80",
	})
	worker(t, map[string]string{
		config.ServerURL: server.URL, config.WorkerName: "claude", config.Write: "claude", config.ClaudeQuota: "claude-plan",
	})
	client := work.Client{Tasks: server.Tasks, CapMicrodollars: 10_000_000}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	search, err := work.Submit(ctx, client, "search", reviews.AvailableProjectDefects, defectSearch())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := work.Await(ctx, client, search); err != nil {
		t.Fatal(err)
	}

	got, err := server.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: search.ID}))
	if err != nil {
		t.Fatal(err)
	}
	a := got.Msg.Task.Attempts
	if len(a) != 2 || a[0].Quota != "codex-plan" || !a[0].QuotaLimited || a[1].Quota != "claude-plan" || a[1].StandsInFor != "codex-plan" {
		t.Errorf("attempts %v", a)
	}
	if _, err := os.Stat(asked); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Codex was asked, or that cannot be told: %v", err)
	}
	waitForReading(t, server, "codex-plan", "weekly", 80)
}

// The last two points of Codex's week under its ceiling are kept from the search
// for defects that Claude may take, which alone stops sooner.
func TestCodexKeepsTheEndOfItsPlanForOpinionsOnLanding(t *testing.T) {
	const succeeded, failed, postponed = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED,
		taskv1.AttemptState_ATTEMPT_STATE_FAILED, taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
	for name, test := range map[string]struct {
		ceiling, used   int
		opinion, search taskv1.AttemptState
		asked           int
		refusal         string
		minutes         int
		window          string
	}{
		"two points below":          {80, 78, succeeded, postponed, 1, "stops at 78%", 10080, "weekly"},
		"three points below":        {80, 77, succeeded, succeeded, 2, "", 10080, "weekly"},
		"at the ceiling":            {80, 80, failed, postponed, 0, "stops at 80%", 10080, "weekly"},
		"a low ceiling stays":       {2, 1, succeeded, succeeded, 2, "", 10080, "weekly"},
		"at a low ceiling, neither": {2, 2, failed, postponed, 0, "stops at 2%", 10080, "weekly"},
		"in five hours, no reserve": {80, 78, succeeded, succeeded, 2, "", 300, "5-hour"},
		"of a length not said":      {80, 78, succeeded, postponed, 1, "stops at 78%", 0, "window"},
	} {
		t.Run(name, func(t *testing.T) {
			asked := filepath.Join(t.TempDir(), "asked")
			scriptCodex(t, test.used, test.minutes, asked)
			server := servertest.Start(t, dbtest.URL(dbtest.New(t)), nil)
			server.WaitReady()
			worker(t, map[string]string{
				config.ServerURL: server.URL, config.Review: "codex", config.CodexPlanCeiling: fmt.Sprint(test.ceiling),
			})
			client := work.Client{Tasks: server.Tasks, CapMicrodollars: 10_000_000}
			// ended waits until the first attempt at a task is over.
			ended := func(id string) *taskv1.Attempt {
				t.Helper()
				var attempt *taskv1.Attempt
				eventually.Within(t, 30*time.Second, "an attempt at "+id, func() error {
					got, err := server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
					if err != nil {
						return err
					}
					attempts := got.Msg.Task.Attempts
					if len(attempts) == 0 || attempts[0].State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
						return errors.New("not over yet")
					}
					attempt = attempts[0]
					return nil
				})
				return attempt
			}

			opinion, err := work.Submit(t.Context(), client, "opinion", judge.JudgeChange, &changev1.JudgeChangeRequest{
				Patch: &changev1.Patch{Request: &changev1.ChangeRequest{Text: "add a line"}, Diff: "+a", Title: "Add it"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := ended(opinion.ID); got.State != test.opinion {
				t.Errorf("the opinion on landing: %v, want %v", got, test.opinion)
			}
			search, err := work.Submit(t.Context(), client, "search", reviews.AvailableProjectDefects, defectSearch())
			if err != nil {
				t.Fatal(err)
			}
			got := ended(search.ID)

			if got.State != test.search || got.QuotaLimited != (test.search == postponed) || !strings.Contains(got.Explanation, test.refusal) {
				t.Errorf("the search for defects: %v, want %v, %q", got, test.search, test.refusal)
			}
			// The file is not there if the model was never asked.
			said, err := os.ReadFile(asked)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if times := strings.Count(string(said), "asked"); times != test.asked {
				t.Errorf("Codex was asked %d times, want %d", times, test.asked)
			}
			// The reading still tells the ceiling of the worker.
			waitForReading(t, server, "codex-plan", test.window, int32(test.ceiling))
		})
	}
}
