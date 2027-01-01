//go:build integration

package app_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/claude"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/upkeep"
	"github.com/davecarr1024/denden/internal/work"
)

// scriptQuotaHandoff makes Claude refuse for quota and Codex return the given JSON answer.
func scriptQuotaHandoff(t *testing.T, answer string) {
	t.Helper()
	message, _ := json.Marshal(answer) // A string always marshals.
	standIn(t, "claude", `cat >/dev/null
echo '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","rateLimitType":"five_hour"}}'
echo '{"type":"result","is_error":true,"api_error_status":429,"total_cost_usd":0}'
exit 1`)
	standIn(t, "codex", `if [ "$1" = app-server ]; then
 read -r a; read -r b; read -r c
 echo '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":4,"windowDurationMins":300,"resetsAt":4000000000}}}}'
 exit 0
fi
cat >/dev/null
echo '{"type":"turn.started"}'
printf '%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":`+string(message)+`}}'
echo '{"type":"turn.completed","usage":{"input_tokens":121,"output_tokens":23}}'`)
}

// The real workers use a local repository and scripted programs. Neither a
// login nor a live plan is needed to exercise the complete handoff.
func TestOneWriteSurvivesAClaudeQuotaRefusal(t *testing.T) {
	scriptQuotaHandoff(t, `{"title":"Greet","explanation":"Welcome the visitor","edits":[{"path":"docs/start.md","contents":"Hello\n"}]}`)
	hub := githubtest.New(t, map[string]string{"docs/start.md": "Hi\n"})
	o := worktest.Real(t, 30*time.Second, map[string]string{config.RouteWrites: "1"})
	primary := develop.Writer{Editor: claude.CLI{Program: "claude", Model: "sonnet", Budget: 4000000}, Quota: "claude-plan", LocalRepositories: hub.Repositories}
	other := develop.Writer{Answerer: codex.CLI{Program: "codex", Model: "scripted", Charge: 500000}, Quota: codex.PlanName, LocalRepositories: hub.Repositories}
	offers := other.Implementations()
	for i := range offers {
		offers[i] = offers[i].Registered()
	}
	o.Worker("claude", primary.Implementations()...).Start()
	client := work.Client{Tasks: o.Tasks, CapMicrodollars: 12000000}
	h, err := work.Submit(t.Context(), client, "one", develop.WriteChange, &changev1.WriteChangeRequest{Request: &changev1.ChangeRequest{Repository: &changev1.Repository{Name: githubtest.Name, Commit: hub.Base}, Text: "Greet the visitor in docs/start.md."}})
	if err != nil {
		t.Fatal(err)
	}
	o.Until("one", "a confirmed refusal", func(t *taskv1.Task) bool { return len(t.Attempts) == 1 && t.Attempts[0].PlanRetryAt != nil })
	o.Worker("codex", offers...).Start()
	result, err := worktest.Await(o, h)
	if err != nil || !strings.Contains(result.GetDiff(), "-Hi\n+Hello\n") {
		t.Fatalf("write returned %v, %v, attempts %v", result, err, o.Task("one").Attempts)
	}
	a := o.Task("one").Attempts
	if len(a) != 2 || a[0].Quota != "claude-plan" || a[0].PlanRetryAt == nil || a[1].Quota != codex.PlanName || a[1].Usage.GetMicrodollars() != 500000 {
		t.Fatalf("wrong handoff: %v", a)
	}
}

// Record the actual offers sent to the server, before selection.
type captureOffers struct {
	taskv1connect.UnimplementedTaskServiceHandler
	claims chan *taskv1.ClaimRequest
}

func (s captureOffers) Claim(_ context.Context, q *connect.Request[taskv1.ClaimRequest]) (*connect.Response[taskv1.ClaimResponse], error) {
	select {
	case s.claims <- q.Msg:
	default:
	}
	return connect.NewResponse(&taskv1.ClaimResponse{}), nil
}

func TestReviewerRegistersWritesIndependentlyOfServerPolicy(t *testing.T) {
	standIn(t, "codex", "exit 1")
	for _, enabled := range []string{"0", "1", "unknown"} {
		t.Run(enabled, func(t *testing.T) {
			capture := captureOffers{claims: make(chan *taskv1.ClaimRequest, 1)}
			_, handler := taskv1connect.NewTaskServiceHandler(capture)
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			worker(t, map[string]string{config.ServerURL: server.URL, config.Review: "codex", config.RouteWrites: enabled})
			claim := eventually.Receive(t, 30*time.Second, "Codex worker to offer work", capture.claims)
			for _, offer := range claim.Offers {
				if offer.Contract == develop.WriteChange.Name || offer.Contract == develop.FixChange.Name || offer.Contract == propose.DraftProposal.Name || offer.Contract == propose.ChooseParts.Name {
					t.Fatalf("ordinary write offer %v", offer)
				}
			}
			if len(claim.Registrations) != 9 {
				t.Fatalf("wrong number of registrations: %v", claim)
			}
			for i, contract := range []string{propose.ChooseParts.Name, propose.DraftProposal.Name, develop.WriteChange.Name, develop.FixChange.Name, judge.ExplainChange.Name, planning.PickNext.Name, planning.WordChange.Name, upkeep.JudgeAlignment.Name, upkeep.JudgePiece.Name} {
				offer := claim.Registrations[i]
				if offer.Contract != contract || offer.Quota != codex.PlanName || offer.MaxMicrodollars != 500000 {
					t.Fatalf("wrong registration: %v", offer)
				}
			}
		})
	}
}
