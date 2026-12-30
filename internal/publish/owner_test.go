package publish_test

import (
	"cmp"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
	"github.com/davecarr1024/denden/internal/work"
)

// ownedBy are the ordinary standards with an owner.
func ownedBy(key passkeytest.Key) string {
	return strings.Replace(ordinary, "{", `{"owner": {"origin": "`+passkeytest.Origin+`", "keys": ["`+base64.StdEncoding.EncodeToString(key.Public())+`"], "files": ["docs/", "cmd/"]}, `, 1)
}

// askingOwner has a change reviewed, and the owner asked for it.
func (o office) askingOwner(in *changev1.LandChangeRequest, then func(*work.Plan, *decisionv1.ApproveRequest)) {
	o.t.Helper()
	in.Review, in.SecondOpinion = "round/next/review", "round/next/second"
	o.round("round", in.PullRequest.Head.Repository.Commit, func(p *work.Plan) {
		asked, err := work.Outcome(p, work.Step(p, "ask-owner", publish.AskOwner, &changev1.AskOwnerRequest{
			Patch: in.Patch, Head: in.PullRequest.Head.Repository.Commit, Review: in.Review, SecondOpinion: in.SecondOpinion,
		}))
		if err != nil {
			o.t.Error(err)
			return
		}
		then(p, asked.Question)
	})
}

const decided = "echo b >> docs/a.md; echo e >> docs/decisions.md"

// approving is one answer about a change, and what comes of it.
type approving struct {
	key string
	// alter changes the question before it is asked.
	alter func(*decisionv1.ApproveRequest)
	// answer is a signed yes by default.
	answer func(*decisionv1.ApproveRequest) *decisionv1.Approval
	// approved replaces the task that is named to the publisher.
	approved string
	lies     func(response any)
	want     string
}

// Some cases share one change, because reviewing one takes a while. Only the last lands it.
func TestOnlyTheOwnersYesToThisChangeLandsIt(t *testing.T) {
	t.Parallel()
	const none = "no answer of the owner about this change is recorded for the work that asks"
	mine := passkeytest.New(t)
	said := func(r *decisionv1.Response) func(*decisionv1.ApproveRequest) *decisionv1.Approval {
		return func(*decisionv1.ApproveRequest) *decisionv1.Approval { return &decisionv1.Approval{Response: r} }
	}
	unsigned := func(response any) {
		got, isGet := response.(*taskv1.GetResponse)
		approval := &decisionv1.Approval{}
		if !isGet || got.Task.GetOutcome().GetValue().UnmarshalTo(approval) != nil {
			return
		}
		approval.Signature.Signature = nil
		if err := got.Task.Outcome.GetValue().MarshalFrom(approval); err != nil {
			t.Error(err)
		}
	}
	for name, cases := range map[string][]approving{
		"no yes": {
			{key: "no", answer: said(&decisionv1.Response{Choice: decision.No, Text: "Too\nearly."}), want: "the owner did not say yes. Too early."},
			{key: "not-now", answer: said(&decisionv1.Response{Defer: true}), want: "the owner did not say yes."},
		},
		"no yes of the owner": {
			{key: "other-keys", alter: func(q *decisionv1.ApproveRequest) {
				q.Owner.Keys = [][]byte{passkeytest.New(t).Public(), mine.Public()}
			}, want: "the owner's passkeys have changed since"},
			{key: "old-approval", lies: func(response any) {
				if got, ok := response.(*taskv1.GetResponse); ok && got.Task.GetContract() == decision.Approve.Name {
					got.Task.ContractVersion = 1
				}
			}, want: none},
			{key: "old-question", lies: func(response any) {
				if got, ok := response.(*taskv1.ListResponse); ok {
					for _, one := range got.Tasks {
						if one.Contract == publish.AskOwner.Name {
							one.ContractVersion = 1
						}
					}
				}
			}, want: "the owner was shown something else than this change"},
			{key: "different-reviewed-head", lies: func(response any) {
				if got, ok := response.(*taskv1.ListResponse); ok {
					for _, one := range got.Tasks {
						if one.Contract == publish.AskOwner.Name {
							in := &changev1.AskOwnerRequest{}
							if err := one.CompleteInput.UnmarshalTo(in); err != nil {
								t.Error(err)
								return
							}
							in.Head = strings.Repeat("b", 40)
							if err := one.CompleteInput.MarshalFrom(in); err != nil {
								t.Error(err)
							}
						}
					}
				}
			}, want: "the owner was shown something else than this change"},
			{key: "no-question", approved: "round/next/review", want: none},
			{key: "elsewhere", approved: "other/approve", want: none},
		},
		"a yes to something else": {
			{key: "another-change", alter: func(q *decisionv1.ApproveRequest) { q.Subject.Digest = []byte("other") }, want: "the change is no longer the one that the owner approved"},
			{key: "other-work", alter: func(q *decisionv1.ApproveRequest) { q.Subject.Request = "earlier" }, want: "the change is no longer the one that the owner approved"},
		},
		"a yes": {
			{key: "other-head", alter: func(q *decisionv1.ApproveRequest) { q.Head = strings.Repeat("a", 40) }, want: "the owner was shown something else than this change"},
			{key: "other-repository", alter: func(q *decisionv1.ApproveRequest) { q.Repository = "owner/other" }, want: "the owner was shown something else than this change"},
			{key: "other-findings", alter: func(q *decisionv1.ApproveRequest) {
				for _, section := range q.Brief.Sections {
					if section.Heading == "What the reviewers found" && len(section.Details) > 0 {
						section.Details[0].Text = "A different problem in the same file."
						return
					}
				}
				t.Error("the question has no review finding to change")
			}, want: "the owner was shown something else than this change"},
			{key: "misled", alter: func(q *decisionv1.ApproveRequest) { q.Brief.Title = "Fix a typo" }, want: "the owner was shown something else than this change"},
			{key: "less-told", alter: func(q *decisionv1.ApproveRequest) { q.Brief.Sections = nil }, want: "the change needs something else than when the owner approved it"},
			{key: "unchecked", lies: unsigned, want: "the owner's signature does not count"},
			{key: "yes"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			approveInTurn(t, mine, cases)
		})
	}
}

func approveInTurn(t *testing.T, mine passkeytest.Key, cases []approving) {
	t.Helper()
	// The owner's yes also covers what a person or a model would have to approve.
	o, in := opened(t, ownedBy(mine), decided+"; mkdir cmd; echo z > docs/a.md; seq 5000 > cmd/c")
	o.askingOwner(in, func(p *work.Plan, question *decisionv1.ApproveRequest) {
		if question == nil {
			t.Error("the owner was not asked")
			return
		}
		if err := decision.Complete(question.Brief); err != nil {
			t.Errorf("the question is not complete: %v", err)
		}
		if permits := question.Brief.Sections[2].Details; len(permits) != 3 || !strings.HasPrefix(permits[1].Title, "cmd/c: ") || permits[1].Text != "This is left to a person." {
			t.Errorf("the owner is told that a yes permits %v", permits)
		}
		if yes := question.Brief.Options[0].Label; yes != "Yes, also to what is not on this page" {
			t.Errorf("a yes to a page that does not show everything is called %q", yes)
		}
		for _, test := range cases {
			put := proto.CloneOf(question)
			if test.alter != nil {
				test.alter(put)
			}
			approve := work.Step(p, "approve-"+test.key, decision.Approve, put)
			if err := o.Answer(approve.ID, decision.Approve.Version, func(*taskv1.Task) proto.Message {
				if test.answer != nil {
					return test.answer(put)
				}
				return mine.Yes(approve.ID, put)
			}); err != nil {
				t.Errorf("%s: %v", test.key, err)
				continue
			}
			land := proto.CloneOf(in)
			land.Approved = cmp.Or(test.approved, approve.ID)
			o.Tasks.Alter(test.lies)
			got, err := landing(p, "land-"+test.key, land)
			o.Tasks.Alter(nil)
			reasons := strings.Join(got.GetReasons(), "; ")
			refused := strings.HasPrefix(reasons, test.want) && strings.Contains(reasons, "the owner has to approve it: docs/decisions.md: ")
			if err != nil || test.want != "" && !refused || test.want == "" && got.Commit != in.PullRequest.Head.Repository.Commit {
				t.Errorf("%s: got %v, %v, want %q", test.key, got, err, test.want)
			}
		}
	})
}

func TestTheOwnerIsAskedOnlyWhenThatIsAllThatIsMissing(t *testing.T) {
	t.Parallel()
	owned := ownedBy(passkeytest.New(t))
	for name, test := range map[string]struct {
		setting, command string
		asked            bool
		// before happens between the reviews and the question.
		before func(office, *changev1.Head)
	}{
		"it is":                  {setting: owned, command: decided, asked: true},
		"a file beyond a yes":    {setting: owned, command: decided + "; echo b > internal/b"},
		"a rule will do":         {setting: owned, command: "echo b >> docs/a.md"},
		"a person will do":       {setting: owned, command: "echo b >> docs/a.md; mkdir cmd; echo b > cmd/b"},
		"no owner is known":      {setting: ordinary, command: decided},
		"a person lands":         {setting: strings.Replace(owned, `"denden"`, `"person"`, 1), command: decided},
		"a review is against it": {setting: owned, command: decided + "; echo bad codex/a >> docs/a.md"},
		"another check failed": {setting: owned, command: decided, before: func(o office, head *changev1.Head) {
			o.hub.Finish(head.Branch, "failure")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, test.setting, test.command)
			if test.before != nil {
				test.before(o, in.PullRequest.Head)
			}
			o.askingOwner(in, func(p *work.Plan, question *decisionv1.ApproveRequest) {
				if (question != nil) != test.asked {
					t.Errorf("the owner is asked %v", question)
				}
				if !test.asked {
					return
				}
				if question.Repository != githubtest.Name || question.Head != in.PullRequest.Head.Repository.Commit {
					t.Errorf("the question is for %s at %s, want %v", question.Repository, question.Head, in.PullRequest.Head.Repository)
				}
				facts := question.Brief.Facts
				if facts[0].Value != "2" || facts[1].Value != "2 added, 0 removed" || facts[2].Value != "codex and claude-code" || facts[3].Value != "3" || question.Brief.Options[0].Label != "Yes, let it go live" {
					t.Errorf("the brief is %v", question.Brief)
				}
				o.hub.Commit("docs/a.md", "z\n")
				moved, err := work.Outcome(p, work.Step(p, "ask-moved", publish.AskOwner, &changev1.AskOwnerRequest{Patch: in.Patch, Head: in.PullRequest.Head.Repository.Commit, Review: in.Review, SecondOpinion: in.SecondOpinion}))
				if err != nil || moved.Question != nil {
					t.Errorf("after main moved away, the owner is asked %v, %v", moved, err)
				}
			})
		})
	}
}

func TestAYesHoldsWhereverTheSameChangeIs(t *testing.T) {
	t.Parallel()
	patch := func(diff string) *changev1.Patch {
		return &changev1.Patch{
			Request: &changev1.ChangeRequest{Repository: &changev1.Repository{Name: "o/r", Commit: "a"}, Text: "do", MayChange: []string{"b"}},
			Title:   "Do it", Explanation: "Because.", Diff: diff,
		}
	}
	const diff = "diff --git a/a b/a\nindex 1..2 100644\n--- a/a\n+++ b/a\n@@ -1 +1 @@ f\n-a\n index of\n+b\n"
	want := publish.Subject("work", patch(diff))
	moved := patch(strings.NewReplacer("1..2", "3..4", "@@ -1 +1 @@ f", "@@ -9 +9 @@ g").Replace(diff))
	moved.Request.Repository.Commit = "b"
	if got := publish.Subject("work", moved); !proto.Equal(got, want) {
		t.Errorf("elsewhere it is %v, want %v", got, want)
	}
	for name, change := range map[string]func(*changev1.Patch){
		"the text":        func(p *changev1.Patch) { p.Request.Text = "undo" },
		"the title":       func(p *changev1.Patch) { p.Title = "Other" },
		"the explanation": func(p *changev1.Patch) { p.Explanation = "Other" },
		"the permission":  func(p *changev1.Patch) { p.Request.MayChange = nil },
		"the project":     func(p *changev1.Patch) { p.Request.Repository.Name = "o/s" },
		"a line":          func(p *changev1.Patch) { p.Diff = strings.Replace(diff, "+b", "+c", 1) },
		"a line around":   func(p *changev1.Patch) { p.Diff = strings.Replace(diff, "index of", "index to", 1) },
	} {
		other := patch(diff)
		change(other)
		if proto.Equal(publish.Subject("work", other), want) {
			t.Errorf("%s may change after a yes", name)
		}
	}
}

func TestAQuestionAboutAnotherChangeIsRefused(t *testing.T) {
	t.Parallel()
	in, inErr := anypb.New(&changev1.AskOwnerRequest{Patch: &changev1.Patch{Title: "a"}})
	other, otherErr := anypb.New(&changev1.Asked{Question: &decisionv1.ApproveRequest{Subject: publish.Subject("work", &changev1.Patch{Title: "b"})}})
	if err := errors.Join(inErr, otherErr); err != nil {
		t.Fatal(err)
	}
	if _, err := publish.AskOwner.CheckOutput(in, other); err == nil || !strings.Contains(err.Error(), "about another change") {
		t.Errorf("got %v", err)
	}
}

func TestTheQuestionNamesTheRepositoryAndHead(t *testing.T) {
	t.Parallel()
	patch := &changev1.Patch{Request: &changev1.ChangeRequest{Repository: &changev1.Repository{Name: "Owner/Project"}}}
	head := strings.Repeat("a", 40)
	for _, test := range []struct {
		repository, reviewed, commit string
		valid                        bool
	}{
		{"owner/project", head, head, true},
		{"other/project", head, head, false},
		{"Owner/Project", head, head, false},
		{"owner/project", head, strings.Repeat("b", 40), false},
		{"owner/project", head[:12], head[:12], false},
		{"owner/project", "", head, false},
	} {
		in, err := anypb.New(&changev1.AskOwnerRequest{Patch: patch, Head: test.reviewed})
		if err != nil {
			t.Fatal(err)
		}
		q := &decisionv1.ApproveRequest{Subject: publish.Subject("work", patch), Repository: test.repository, Head: test.commit}
		out, err := anypb.New(&changev1.Asked{Question: q})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := publish.AskOwner.CheckOutput(in, out); (err == nil) != test.valid {
			t.Errorf("question for %s at %s after reviewing %s gave %v", q.Repository, q.Head, test.reviewed, err)
		}
	}
}

func TestAskingAndLandingFailIfTheyCannotLook(t *testing.T) {
	t.Parallel()
	for name, blind := range map[string]bool{"a base that is not there": false, "the tasks": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, ownedBy(passkeytest.New(t)), decided)
			client, tasks := o.hub.Client(), taskv1connect.TaskServiceClient(o.Tasks)
			if blind {
				tasks = forgetful{tasks}
			}
			o.replace(client, tasks)
			in.Review, in.SecondOpinion, in.Approved = "round/next/review", "round/next/second", "round/next/approve"
			if !blind {
				in.Patch.Request.Repository.Commit = strings.Repeat("0", 40)
			}
			o.round("round", in.PullRequest.Head.Repository.Commit, func(p *work.Plan) {
				asked, err := work.Outcome(p, work.Step(p, "ask-owner", publish.AskOwner, &changev1.AskOwnerRequest{Patch: in.Patch, Head: in.PullRequest.Head.Repository.Commit, Review: in.Review, SecondOpinion: in.SecondOpinion}))
				if err == nil {
					t.Errorf("the owner is asked %v", asked)
				}
				if got, err := landing(p, "land", in); err == nil {
					t.Errorf("landing gave %v", got)
				}
			})
		})
	}
}

func TestAYesHoldsOnceMainHasMovedUnlessItWouldPermitMore(t *testing.T) {
	t.Parallel()
	mine := passkeytest.New(t)
	owned := ownedBy(mine)
	for name, test := range map[string]struct {
		file, text, want string
		again            bool
	}{
		"the same is permitted": {"docs/roadmap.md", "n\n", "", false},
		"a policy has changed":  {".denden/project.json", strings.Replace(owned, `"rule", "files"`, `"rule", "files": ["none"]}, {"effect": "all", "step": "model", "files"`, 1), "the change needs something else than when the owner approved it", true},
		"a yes covers less now": {".denden/project.json", strings.Replace(owned, `["docs/", "cmd/"]`, `["docs/decisions.md"]`, 1), "unauthorized: no signed yes may cover docs/a.md", false},
		"the key was replaced":  {".denden/project.json", ownedBy(passkeytest.New(t)), "the owner's passkeys have changed since", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			yesThenMoved(t, mine, test.file, test.text, test.want, test.again)
		})
	}
}

// yesThenMoved has the owner approve a change, and then moves main. The owner may be asked again.
func yesThenMoved(t *testing.T, mine passkeytest.Key, file, text, want string, again bool) {
	t.Helper()
	o, in := opened(t, ownedBy(mine), decided)
	o.askingOwner(in, func(p *work.Plan, question *decisionv1.ApproveRequest) {
		approve := work.Step(p, "approve", decision.Approve, question)
		if err := o.Answer(approve.ID, decision.Approve.Version, func(*taskv1.Task) proto.Message { return mine.Yes(approve.ID, question) }); err != nil {
			t.Error(err)
			return
		}
		o.hub.Commit(file, text)
		newer, err := work.Outcome(p, work.Step(p, "update", publish.UpdateChange, &changev1.UpdateChangeRequest{Patch: in.Patch}))
		if err != nil {
			t.Error(err)
			return
		}
		head, err := work.Outcome(p, work.Step(p, "publish", publish.PublishChange, &changev1.PublishChangeRequest{Patch: newer}))
		if err != nil {
			t.Error(err)
			return
		}
		o.hub.Finish(head.Branch, "success")
		change := &reviewv1.Change{Repository: githubtest.Name, Base: head.Base, Head: head.Repository.Commit}
		material := work.Step(p, "prepare-again", review.Prepare, &reviewv1.PrepareReviewRequest{Change: change})
		first := work.Step(p, "review-again", review.ReviewChange, &reviewv1.ReviewChangeRequest{Change: change})
		second := work.Step(p, "second-again", review.SecondOpinion, &reviewv1.SecondOpinionRequest{}, work.Bind("material", material))
		pull := work.Step(p, "open", publish.OpenChange, &changev1.OpenChangeRequest{Patch: newer, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}})
		_, firstErr := work.Outcome(p, first)
		_, secondErr := work.Outcome(p, second)
		opened, pullErr := work.Outcome(p, pull)
		if err := errors.Join(firstErr, secondErr, pullErr); err != nil {
			t.Error(err)
			return
		}
		askAgain := work.Step(p, "ask-again", publish.AskOwner, &changev1.AskOwnerRequest{Patch: newer, Head: opened.Head.Repository.Commit, Review: first.ID, SecondOpinion: second.ID, Approved: approve.ID})
		if asked, err := work.Outcome(p, askAgain); err != nil || (asked.Question != nil) != again {
			t.Errorf("the owner is asked %v, %v", asked, err)
		}
		got, err := landing(p, "land", &changev1.LandChangeRequest{
			Patch: newer, PullRequest: opened, Review: first.ID, SecondOpinion: second.ID, Approved: approve.ID,
		})
		if err != nil || !strings.HasPrefix(strings.Join(got.Reasons, "; "), want) || (got.Commit != "") != (want == "") {
			t.Errorf("got %v, %v, want %q", got, err, want)
		}
	})
}
