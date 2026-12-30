//go:build integration

package develop_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// Reviewers insist on seeing the exact commit that passed and the new text.
type phoneReviewer struct{ provider, head string }

func (r phoneReviewer) Name() string         { return r.provider + "/review" }
func (phoneReviewer) MaxMicrodollars() int64 { return 5 }
func (r phoneReviewer) Ask(_ context.Context, question, _ string) (model.Answer, error) {
	if !strings.Contains(question, "# Commit "+r.head) || !strings.Contains(question, "+Enable phone alerts") {
		return model.Answer{}, fmt.Errorf("missing reviewed commit %s or enrollment text", r.head)
	}
	return model.Answer{Output: []byte(`{"findings":[]}`), Usage: &taskv1.Usage{Microdollars: 5}}, nil
}

// usedUp is a reviewer whose provider refuses for the quota.
type usedUp struct{ phoneReviewer }

func (usedUp) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{}, &work.Postponement{WaitingFor: "the Claude usage limit to reset", Delay: 30 * time.Minute, QuotaLimited: true}
}

type phoneEditor struct{ *editor }

func (phoneEditor) Name() string { return "claude-code/scripted" }

type phoneAnswer struct{ *answerer }

func (phoneAnswer) Name() string { return "codex/scripted" }

// GitHub and model responses are scripted. Planning, leases, accounting,
// workspace edits, Git refs, checks, reviews and landing use the real code.
//
// The second opinion comes from Claude if it can give one. After a refusal for its quota
// Codex stands in, because a rule may approve this change.
func TestPhoneEnrollmentWaitsForBothReviewsAfterFallback(t *testing.T) {
	for _, stage := range []string{"write", "fix"} {
		t.Run(stage, func(t *testing.T) {
			hub := githubtest.New(t, map[string]string{
				".denden/project.json":      `{"landing":{"by":"denden"},"approval":[{"effect":"none","step":"rule","files":["internal/pages/"]}]}`,
				"internal/pages/phone.html": "Notifications\n",
			})
			hub.LetIn()
			o := worktest.Real(t, time.Minute, map[string]string{config.RouteWrites: "1"})
			o.Worker("planner", develop.Implementations()...).Start()
			o.Worker("publisher", publish.Publisher{
				Hub: hub.Client(), Tasks: o.Tasks, Wait: 100 * time.Millisecond, LocalRepositories: hub.Repositories, Now: time.Now,
				Stopped: func(context.Context) (bool, error) { return false, nil },
			}.Implementations()...).Start()
			// A quota response can arrive after the editor has begun work.
			// Its unfinished edit must never be published.
			interrupted := phoneEditor{&editor{
				script: "echo incomplete >internal/pages/phone.html",
				err:    &work.Postponement{WaitingFor: "the Claude usage limit to reset", Delay: 30 * time.Minute, QuotaLimited: true},
			}}
			primary := develop.Writer{Editor: interrupted, Quota: "claude-plan", LocalRepositories: hub.Repositories}
			offers := primary.Implementations()
			if stage == "fix" {
				initial := primary
				initial.Editor = phoneEditor{&editor{script: "echo Enroll >internal/pages/phone.html", title: "Enroll", explanation: "Offer phone enrollment."}}
				offers[0] = initial.Implementations()[0]
			}
			claude := o.Worker("claude", offers...).Start()
			h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 12_000_000}, "phone", develop.DevelopChange, &changev1.DevelopChangeRequest{
				Request: &changev1.ChangeRequest{
					Repository: &changev1.Repository{Name: githubtest.Name, Commit: hub.Base},
					Text:       "Make the phone enrollment option clear in internal/pages/phone.html.",
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			round := h.ID
			rounds := 1
			if stage == "fix" {
				o.Until(round+"/publish", tt.Succeeded.String(), func(t *taskv1.Task) bool { return t.State == tt.Succeeded })
				first := hub.Runs()
				if len(first) != 1 {
					t.Fatalf("first check branches: %v", first)
				}
				hub.Finish(first[0], "failure", githubtest.Job{Name: "test", Conclusion: "failure", FailedStep: "Run scripts/test.sh", Log: "Missing phone label\n"})
				round += "/next/round"
				rounds++
			}
			id := round + "/" + stage
			o.Until(id, "typed quota refusal", func(t *taskv1.Task) bool {
				return len(t.Attempts) == 1 && t.Attempts[0].PlanRetryAt != nil
			})
			claude.Stop()
			claude.Wait()
			// Start a fresh worker after release and lose its first Finish reply.
			answer := phoneAnswer{&answerer{answer: `{"title":"Describe phone alerts","explanation":"Name the action.","edits":[{"path":"internal/pages/phone.html","contents":"Enable phone alerts\n"}]}`}}
			alternate := develop.Writer{Answerer: answer, Quota: codex.PlanName, LocalRepositories: hub.Repositories}
			other := alternate.Implementations()
			for i := range other {
				other[i] = other[i].Registered()
			}
			worker := o.Worker("codex", other...)
			lost := &worktest.Faulty{TaskServiceClient: o.Tasks}
			lost.Next("Finish", worktest.AnswerLost)
			worker.Tasks = lost
			worker.Start()
			o.Until(round+"/publish", tt.Succeeded.String(), func(t *taskv1.Task) bool { return t.State == tt.Succeeded })
			eventually.Within(t, worktest.Limit, "a replayed finish", func() error {
				if lost.Calls("Finish") < 2 {
					return fmt.Errorf("one reply was lost")
				}
				return nil
			})
			worker.Stop()
			worker.Wait()
			if stage == "fix" && !strings.Contains(answer.question, "Missing phone label") {
				t.Fatal("missing repair evidence")
			}
			attempts := o.ExpectAttempts(id, tt.AttemptPostponed, tt.AttemptSucceeded)
			if attempts[0].Quota != "claude-plan" || attempts[1].Quota != codex.PlanName {
				t.Fatalf("unexpected handoff %v", attempts)
			}
			result := &changev1.Head{}
			if err := o.Task(round + "/publish").Outcome.GetValue().UnmarshalTo(result); err != nil {
				t.Fatal(err)
			}
			head := result.Repository.Commit
			if runs := hub.Runs(); len(runs) != rounds {
				t.Fatalf("published %v, want one check per head", runs)
			}
			hub.Finish(result.Branch, "success")
			codexReviews := phoneReviewer{"codex", head}
			o.Worker("codex-review", append(review.Implementations(codexReviews, codex.PlanName, review.Repositories{Local: hub.Repositories}),
				review.Available(codexReviews, codex.PlanName))...).Start()
			o.Worker("claude-search", review.Simplifications(phoneReviewer{"claude-code", head}, "claude-plan").Registered()).Start()
			o.Until(round+"/next/review", tt.Succeeded.String(), func(t *taskv1.Task) bool { return t.State == tt.Succeeded })
			o.Until(round+"/next/second-opinion", tt.Ready.String(), func(t *taskv1.Task) bool { return t.State == tt.Ready })
			if pulls, _ := hub.Pulls(); len(pulls) != 0 || hub.Branches()["main"] != hub.Base {
				t.Fatal("one review let the change through")
			}
			var claudeReviews model.Model = phoneReviewer{"claude-code", head}
			standsIn, onClaude, onCodex := stage == "write", 2*5, 5
			if standsIn {
				claudeReviews, onClaude, onCodex = usedUp{phoneReviewer{"claude-code", head}}, 5, 2*5
			}
			o.Worker("claude-review", review.Available(claudeReviews, "claude-plan")).Start()
			end, err := worktest.Await(o, h)
			if err != nil || end.GetLanding().GetCommit() != head || hub.Branches()["main"] != head || int(end.GetRounds()) != rounds {
				t.Fatalf("result %v, error %v, want checked commit %s after %d rounds", end, err, head, rounds)
			}
			pulls, bodies := hub.Pulls()
			if len(pulls) != 1 || pulls[0].Head.SHA != head {
				t.Fatalf("pulls %v", pulls)
			}
			if body := bodies[pulls[0].Number]; strings.Contains(body, "stood in for claude-plan, which was used up") != standsIn {
				t.Errorf("stood in: %t, and the pull request says %q", standsIn, body)
			}
			listed, err := o.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Root: h.ID}))
			if err != nil {
				t.Fatal(err)
			}
			spent := map[string]int64{}
			for _, one := range listed.Msg.Tasks {
				for _, attempt := range one.Attempts {
					if attempt.Quota != "" {
						spent[attempt.Quota] += attempt.Usage.GetMicrodollars()
					}
				}
			}
			// Each edit cost 10 on Claude or 25 on Codex, each review question 5.
			if spent["claude-plan"] != int64(rounds*10+onClaude) || spent[codex.PlanName] != int64(25+onCodex) {
				t.Fatalf("wrong plan totals: %v", spent)
			}
		})
	}
}
