package develop_test

import (
	"cmp"
	"strings"
	"testing"
	"testing/synctest"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func asksOwner(key passkeytest.Key) *decisionv1.ApproveRequest {
	return &decisionv1.ApproveRequest{
		Brief: &decisionv1.Brief{Title: "Do it", Summary: "Because.", Options: []*decisionv1.Option{{Key: decision.Yes, Label: "Yes"}, {Key: decision.No, Label: "No"}}},
		Owner: &decisionv1.Owner{Origin: passkeytest.Origin, Keys: [][]byte{key.Public()}},
	}
}

func TestWhatIsLeftToTheOwnerGoesOnWithTheirAnswer(t *testing.T) {
	later := &decisionv1.Approval{Response: &decisionv1.Response{Defer: true}}
	no := &decisionv1.Approval{Response: &decisionv1.Response{Choice: decision.No}}
	for name, test := range map[string]struct {
		// first is the first question, if it is not that of the first step.
		first string
		// then is the second question, if it is not the same one put off.
		then     string
		askAgain bool
		newer    func(*changev1.Patch) (*changev1.Patch, error)
		// answers come before a yes. Nil is that yes.
		answers  []*decisionv1.Approval
		head     string
		approved string
		reviews  int32
	}{
		"yes":                   {answers: []*decisionv1.Approval{nil}, head: "d1", approved: "change/next/approve", reviews: 1},
		"no":                    {answers: []*decisionv1.Approval{no}, head: "d1", approved: "change/next/approve", reviews: 1},
		"not now, and then yes": {answers: []*decisionv1.Approval{later, nil}, head: "d1", approved: "change/next/answered/approve", reviews: 1},
		// A change that is always put off waits for a person like any other in the end.
		"never": {
			answers: []*decisionv1.Approval{later, later, later, later, later, later, later, later, later}, head: "d1", reviews: 1,
			approved: "change/next/answered/answered/answered/answered/answered/answered/answered/answered/approve",
		},
		"no, and main has moved meanwhile": {
			newer: moving("", "", "c3"), answers: []*decisionv1.Approval{no}, head: "d1", approved: "change/next/approve", reviews: 1,
		},
		"yes, and main has moved a third time": {
			first: "change/next/next/next/approve", newer: moving("c1", "c2", "c4"), answers: []*decisionv1.Approval{nil}, head: "c4", approved: "change/next/next/next/approve", reviews: 2,
		},
		"yes, and yes again for a main that changes what it permits": {
			first: "change/next/approve", then: "change/next/answered/next/next/approve", newer: moving("", "", "c3"), askAgain: true,
			answers: []*decisionv1.Approval{nil, nil}, head: "c3", approved: "change/next/answered/next/next/approve", reviews: 2,
		},
		"yes, and main has moved meanwhile": {
			newer: moving("", "", "c3"), answers: []*decisionv1.Approval{nil}, head: "c3", approved: "change/next/approve", reviews: 2,
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				key := passkeytest.New(t)
				var landed *changev1.LandChangeRequest
				s := &team{good: "d1 c1 c2 c3 c4", newer: test.newer, question: asksOwner(key), askAgain: test.askAgain, land: func(in *changev1.LandChangeRequest) (*changev1.Landing, error) {
					landed = in
					return &changev1.Landing{Commit: in.PullRequest.Head.Repository.Commit}, nil
				}}
				w := o.Worker("w", s.implementations()...).Start()
				asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
				id := cmp.Or(test.first, "change/next/approve")
				for i, answer := range test.answers {
					if i == 0 { // Nothing stays alive while the owner thinks.
						o.Until(id, "waiting", func(t *taskv1.Task) bool { return t.State == taskv1.State_STATE_READY })
						w.Stop()
						w.Wait()
						w = o.Worker("next", s.implementations()...)
					}
					if err := o.Answer(id, decision.Approve.Version, func(t *taskv1.Task) proto.Message {
						question := &decisionv1.ApproveRequest{}
						if err := t.CompleteInput.UnmarshalTo(question); err != nil || answer != nil {
							return answer
						}
						return key.Yes(t.Id, question)
					}); err != nil {
						t.Fatal(err)
					}
					if i == 0 {
						w.Start()
					}
					id = cmp.Or(test.then, id[:len(id)-len("/approve")]+"/answered/approve")
				}
				got, err := worktest.Await(o, asked)
				if err != nil {
					t.Fatal(err)
				}
				if got.Landing.GetCommit() != full(test.head) || got.Rounds != 1 || landed.GetApproved() != test.approved {
					t.Errorf("it ended with %v, approved by %q, want %s and %q", got, landed.GetApproved(), test.head, test.approved)
				}
				if s.reviews.Load() != test.reviews || s.opens.Load() != 1 {
					t.Errorf("there were %d reviews and %d pull requests, want %d and 1", s.reviews.Load(), s.opens.Load(), test.reviews)
				}
			})
		})
	}
}

func TestAQuestionThatCannotBeMadeLosesNoChange(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d1", question: &decisionv1.ApproveRequest{}}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
		if err != nil || got.GetPullRequest() == nil || s.lands.Load() != 1 {
			t.Errorf("it ended with %v, %v, want an open pull request", got, err)
		}
	})
}

func TestARequestCancelledAfterTheYesDoesNotLand(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		key := passkeytest.New(t)
		s := &team{good: "d1", question: asksOwner(key)}
		w := o.Worker("w", s.implementations()...).Start()
		asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
		if err := o.Answer("change/next/approve", decision.Approve.Version, func(waiting *taskv1.Task) proto.Message {
			w.Stop()
			w.Wait()
			question := &decisionv1.ApproveRequest{}
			if err := waiting.CompleteInput.UnmarshalTo(question); err != nil {
				t.Error(err)
			}
			return key.Yes(waiting.Id, question)
		}); err != nil {
			t.Fatal(err)
		}
		o.Cancel("change")
		o.Worker("next", s.implementations()...).Start()
		if got, err := worktest.Await(o, asked); err == nil || s.lands.Load() != 0 || s.opens.Load() != 0 {
			t.Errorf("it ended with %v, %v after %d landings", got, err, s.lands.Load())
		}
		synctest.Wait()
		if s.lands.Load() != 0 {
			t.Error("a cancelled request landed")
		}
	})
}

// A repair that failed before the owner was asked is still reported after the answer.
func TestAFailedRepairIsReportedAfterTheOwnersAnswer(t *testing.T) {
	for asks, newer := range map[string]func(*changev1.Patch) (*changev1.Patch, error){
		"change/next/approve":      nil,
		"change/next/next/approve": moving("", "c2"), // Main moved after the repair.
	} {
		t.Run(asks, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				key := passkeytest.New(t)
				o.Worker("w", (&team{
					good: "d1 c2", newer: newer, question: asksOwner(key), fix: func(string) string { return "" },
					review: func(string) ([]*reviewv1.Finding, error) {
						return []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_SHOULD_FIX, File: "docs/a.md", Problem: "slow"}}, nil
					},
				}).implementations()...).Start()
				asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
				if err := o.Answer(asks, decision.Approve.Version, func(waiting *taskv1.Task) proto.Message {
					question := &decisionv1.ApproveRequest{}
					if err := waiting.CompleteInput.UnmarshalTo(question); err != nil {
						t.Error(err)
					}
					return key.Yes(waiting.Id, question)
				}); err != nil {
					t.Fatal(err)
				}
				if got, err := worktest.Await(o, asked); err != nil || !strings.HasSuffix(got.GetRepairFailed(), "refused") || got.GetRounds() != 2 {
					t.Errorf("it ended with %v, %v, want the failed repair of round 2", got, err)
				}
			})
		})
	}
}

func TestAnAnswerNeedsItsStep(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		o.Worker("w", (&team{}).implementations()...).Start()
		for name, in := range map[string]*changev1.AnsweredRequest{
			"nothing": {}, "no-request": {Step: &changev1.NextStepRequest{}},
			"root-defer": {
				Step:     &changev1.NextStepRequest{Develop: &changev1.DevelopChangeRequest{}},
				Question: asksOwner(passkeytest.New(t)),
				Approval: &decisionv1.Approval{Response: &decisionv1.Response{Defer: true}},
			},
		} {
			id, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, name, develop.Answered, in)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := worktest.Await(o, id); err == nil || !strings.Contains(err.Error(), "needs the step") {
				t.Errorf("it ended with %v, %v", got, err)
			}
		}
	})
}

func TestTheOwnerQuestionMustNameTheCheckedHead(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		q := asksOwner(passkeytest.New(t))
		q.Head = full("aa")
		s := &team{good: "d1", question: q, land: func(in *changev1.LandChangeRequest) (*changev1.Landing, error) {
			if in.Approved != "" {
				t.Errorf("a question about another head supplied approval %q", in.Approved)
			}
			return &changev1.Landing{Reasons: []string{"a person lands"}}, nil
		}}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
		if err != nil || got.GetPullRequest().GetHead().GetRepository().GetCommit() != full("d1") || got.GetLanding().GetCommit() != "" || s.lands.Load() != 1 {
			t.Fatalf("wrong head: got %v, %v, want the checked pull request left open", got, err)
		}
	})
}

func TestDeferredQuestionRequiresANewSignature(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		key := passkeytest.New(t)
		s := &team{good: "d1", question: asksOwner(key)}
		o.Worker("planner", s.implementations()...).Start()
		asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
		const first = "change/next/approve"
		const next = "change/next/answered/approve"
		question := new(decisionv1.ApproveRequest)
		if err := o.Answer(first, decision.Approve.Version, func(waiting *taskv1.Task) proto.Message {
			if err := waiting.CompleteInput.UnmarshalTo(question); err != nil {
				t.Fatal(err)
			}
			return &decisionv1.Approval{Response: &decisionv1.Response{Defer: true}}
		}); err != nil {
			t.Fatal(err)
		}
		sign := func(id string) error {
			return o.Answer(next, decision.Approve.Version, func(waiting *taskv1.Task) proto.Message {
				current := new(decisionv1.ApproveRequest)
				if err := waiting.CompleteInput.UnmarshalTo(current); err != nil || !proto.Equal(question, current) {
					t.Fatal("the question changed on deferral")
				}
				return key.Yes(id, question)
			})
		}
		if err := sign(first); err == nil || !strings.Contains(err.Error(), "something else was signed") {
			t.Fatalf("moved answer: %v", err)
		}
		if err := sign(next); err != nil {
			t.Fatal(err)
		}
		if _, err := worktest.Await(o, asked); err != nil {
			t.Fatal(err)
		}
	})
}

func TestTheOwnerIsAskedOnlyOnceTheChangeWasExplained(t *testing.T) {
	for name, fails := range map[string]error{"explained": nil, "not": &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "too large"}} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				key := passkeytest.New(t)
				s := &team{good: "d1", question: asksOwner(key), explain: func() error { return fails }}
				o.Worker("w", s.implementations()...).Start()
				asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
				if fails == nil {
					if err := o.Answer("change/next/approve", decision.Approve.Version, func(*taskv1.Task) proto.Message {
						return &decisionv1.Approval{Response: &decisionv1.Response{Choice: decision.No}}
					}); err != nil {
						t.Fatal(err)
					}
					again := &changev1.AskOwnerRequest{}
					if err := o.Task("change/next/ask-explained").Input.UnmarshalTo(again); err != nil || again.Explained != "change/next/explain" {
						t.Errorf("it was asked again with %v, %v", again, err)
					}
				}
				if got, err := worktest.Await(o, asked); err != nil || got.GetPullRequest() == nil || s.opens.Load() != 1 {
					t.Errorf("it ended with %v, %v, want an open pull request", got, err)
				}
			})
		})
	}
}

// The owner is asked only if a model that did not write the change does not clear it.
func TestTheOwnerIsAskedOnlyAboutWhatAModelDoesNotClear(t *testing.T) {
	for name, test := range map[string]struct {
		answer changev1.Judgment_Answer
		fails  error
		older  bool // An older program began the step.
		asked  bool
		judged bool
	}{
		"it may land":     {answer: changev1.Judgment_ANSWER_YES, judged: true},
		"it may not":      {answer: changev1.Judgment_ANSWER_NO, asked: true, judged: true},
		"it is not sure":  {answer: changev1.Judgment_ANSWER_UNSURE, asked: true, judged: true},
		"the judge fails": {fails: &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "out"}, asked: true, judged: true},
		"an older step":   {answer: changev1.Judgment_ANSWER_YES, older: true, asked: true},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				key := passkeytest.New(t)
				s := &team{good: "d1", question: asksOwner(key), writers: []string{"change/write"}}
				if test.older {
					o.Tasks.Alter(func(response any) {
						if got, ok := response.(*taskv1.GetResponse); ok && got.Task.GetId() == "change/next" {
							got.Task.Attempts[0].ImplementationVersion = "v16"
						}
					})
				}
				o.Worker("w", s.implementations()...).Start()
				o.Worker("other", answering("other/judge", test.answer, test.fails)).Start()
				asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
				if test.asked {
					if err := o.Answer("change/next/approve", decision.Approve.Version, func(waiting *taskv1.Task) proto.Message {
						question := &decisionv1.ApproveRequest{}
						if err := waiting.CompleteInput.UnmarshalTo(question); err != nil {
							t.Error(err)
						}
						return key.Yes(waiting.Id, question)
					}); err != nil {
						t.Fatal(err)
					}
				}
				if got, err := worktest.Await(o, asked); err != nil || got.GetPullRequest() == nil {
					t.Errorf("it ended with %v, %v", got, err)
				}
				look := func(id string) bool {
					_, err := o.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
					return err == nil
				}
				if look("change/next/ask-owner") != test.asked || look("change/next/judge") != test.judged {
					t.Errorf("the owner was asked: %t, and a model: %t", look("change/next/ask-owner"), look("change/next/judge"))
				}
			})
		})
	}
}

// Words alone send a change back to its writer, and the owner is asked about what comes of it.
func TestWhatTheOwnerWantsDifferentIsRepaired(t *testing.T) {
	const words = "Say it in one line."
	for name, test := range map[string]struct {
		good   string
		rounds int32
		fix    func(string) string
		// then says yes to the repair at that question.
		then, head string
		fixes      int32
		wantRounds int32
		failed     string
	}{
		"a repair":               {good: "d1 d2", then: "change/next/answered/round/next/approve", head: "d2", fixes: 1, wantRounds: 2},
		"after the last round":   {good: "d1 d2", rounds: 2, then: "change/next/answered/round/next/approve", head: "d2", fixes: 1, wantRounds: 2},
		"nothing is different":   {good: "d1", fix: func(string) string { return "d1" }, head: "d1", fixes: 1, wantRounds: 2},
		"the repair is refused":  {good: "d1", fix: func(string) string { return "" }, head: "d1", fixes: 1, wantRounds: 1, failed: "refused"},
		"the repair fails":       {good: "d1", rounds: 2, head: "d1", fixes: 1, wantRounds: 1},
		"no round is ever there": {good: "d1", rounds: 1, head: "d1", wantRounds: 1},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				key := passkeytest.New(t)
				s := &team{good: test.good, question: asksOwner(key), askAgain: true, fix: test.fix}
				o.Worker("w", s.implementations()...).Start()
				asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: test.rounds})
				if err := o.Answer("change/next/approve", decision.Approve.Version, func(*taskv1.Task) proto.Message {
					return &decisionv1.Approval{Response: &decisionv1.Response{Text: words}}
				}); err != nil {
					t.Fatal(err)
				}
				if test.then != "" {
					if err := o.Answer(test.then, decision.Approve.Version, func(waiting *taskv1.Task) proto.Message {
						question := &decisionv1.ApproveRequest{}
						if err := waiting.CompleteInput.UnmarshalTo(question); err != nil {
							t.Error(err)
						}
						return key.Yes(waiting.Id, question)
					}); err != nil {
						t.Fatal(err)
					}
				}
				got, err := worktest.Await(o, asked)
				if err != nil {
					t.Fatal(err)
				}
				if got.GetPullRequest().GetHead().GetRepository().GetCommit() != full(test.head) || got.Rounds != test.wantRounds || s.fixes.Load() != test.fixes || !strings.Contains(got.RepairFailed, test.failed) {
					t.Errorf("it ended with %v after %d repairs, want %s", got, s.fixes.Load(), test.head)
				}
				if test.fixes == 0 {
					return
				}
				wish := &changev1.FixChangeRequest{}
				if err := o.Task("change/next/answered/round/fix").Input.UnmarshalTo(wish); err != nil || len(wish.Findings) != 1 || wish.Findings[0].Problem != words || wish.Findings[0].Source != "the person who decides" {
					t.Errorf("the writer was told %v, %v", wish.Findings, err)
				}
			})
		})
	}
}

func TestARepairThatCouldNotBeAskedForIsAskedForAgain(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d1", question: asksOwner(passkeytest.New(t)), fix: func(string) string { return "d1" }}
		o.Worker("w", s.implementations()...).Start()
		asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
		if err := o.Answer("change/next/approve", decision.Approve.Version, func(*taskv1.Task) proto.Message {
			// The step that asked submits this one after the question. The refusal is for a later one.
			o.Until("change/next/answered", "submitted", func(*taskv1.Task) bool { return true })
			o.Tasks.Next("Submit", worktest.Refused(connect.CodeInvalidArgument))
			return &decisionv1.Approval{Response: &decisionv1.Response{Text: "Shorter."}}
		}); err != nil {
			t.Fatal(err)
		}
		if got, err := worktest.Await(o, asked); err != nil || s.fixes.Load() != 1 || s.opens.Load() != 1 {
			t.Errorf("it ended with %v, %v after %d repairs", got, err, s.fixes.Load())
		}
	})
}
