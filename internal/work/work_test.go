package work_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func expectError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error is %v, want it to contain %q", err, want)
	}
}

func TestSubmitExplainsWhatWentWrong(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		_, err := submitLook(t.Context(), o.Client(), "Not A Key")
		expectError(t, err, `submit Not A Key: invalid_argument: "Not A Key" is not a key`)

		_, err = work.Submit(t.Context(), o.Client(), "key", worktest.Look, &testingv1.LookRequest{Topic: "\xff"})
		expectError(t, err, "submit key: encode input: ")
		if calls := o.Tasks.Calls("Submit"); calls != 1 {
			t.Errorf("submitted %d times, want only the first to be sent", calls)
		}
	})
}

func TestAClientSaysWhereItsRequestsComeFrom(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		client := o.Client()
		client.Origin = &taskv1.Origin{Kind: "box"}
		asked, err := submitLook(t.Context(), client, "asked")
		if err != nil {
			t.Fatal(err)
		}
		got, err := o.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: asked.ID}))
		if err != nil {
			t.Fatal(err)
		}
		if kind := got.Msg.Task.Origin.GetKind(); kind != "box" {
			t.Errorf("the origin is %q", kind)
		}
	})
}

func TestAClientReportsThatItCouldNotSubmit(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		o.Tasks.Next("Submit", worktest.Unavailable)
		_, err := submitLook(t.Context(), o.Client(), "asked")
		if connect.CodeOf(err) != connect.CodeUnavailable {
			t.Errorf("error is %v, want unavailable", err)
		}
	})
}

func TestARootTaskHasItsClientsCap(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		client := o.Client()
		client.CapMicrodollars = 5
		if _, err := submitLook(t.Context(), client, "capped"); err != nil {
			t.Fatal(err)
		}
		if got := o.Task("capped").CapMicrodollars; got != 5 {
			t.Errorf("cap is %d, want 5", got)
		}
	})
}

func TestAwaitExplainsWhatWentWrong(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		_, err := worktest.Await(o, noteHandle{ID: "missing"})
		expectError(t, err, "await missing: not_found")

		asked := askLook(o, "asked")
		o.Worker("w", echo()).Start()
		_, err = worktest.Await(o, work.Handle[*testingv1.RollResponse](asked))
		expectError(t, err, "await asked: the value is *testingv1.Note, not *testingv1.RollResponse")

		o.Tasks.Alter(func(response any) {
			if got, ok := response.(*taskv1.GetResponse); ok {
				got.Task.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: &anypb.Any{TypeUrl: "x/unknown.Type"}}}
			}
		})
		_, err = worktest.Await(o, asked)
		expectError(t, err, "await asked: decode value: ")
	})
}

func TestAwaitEndsWithItsContext(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		_, err := worktest.Await(o, asked)
		expectError(t, err, "await asked: context deadline exceeded")
	})
}

func TestAnUnusableResultBreaksTheAttempt(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func() (noteResult, error)
		want string
	}{
		{"nothing", func() (noteResult, error) { return noteResult{}, nil }, "the implementation returned neither a value nor an error"},
		{"a nil value", func() (noteResult, error) { return work.Return[note](nil) }, "the implementation returned neither a value nor an error"},
		{"text that is not UTF-8", func() (noteResult, error) { return work.Return(worktest.Note("\xff")) }, "encode value: "},
		{"an unknown child", func() (noteResult, error) { return work.HandOff(noteHandle{ID: "asked/missing"}, nil) }, `has no child "missing" to hand off to`},
		{"a failure without an explanation", func() (noteResult, error) {
			return noteResult{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE}
		}, "a failure needs an explanation"},
		{"a cause that is not text", func() (noteResult, error) {
			return noteResult{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no", Task: "\xff"}
		}, "the scheduler refused the result: internal: "},
		{"a postponement without a delay", func() (noteResult, error) {
			return noteResult{}, &work.Postponement{WaitingFor: "nothing"}
		}, "postponing needs a delay and a reason"},
	} {
		t.Run(test.name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				asked := askLook(o, "asked")
				o.Worker("w", look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
					return test.run()
				})).Start()

				_, err := worktest.Await(o, asked)

				expectError(t, err, test.want)
				o.ExpectAttempts(asked.ID, failed, failed, failed)
			})
		})
	}
}

func TestErrorsReadWell(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err  error
		want string
	}{
		{&work.Failure{Explanation: "no such place"}, "no such place"},
		{&work.Failure{Explanation: "no such place", Task: "trip/map"}, "trip/map failed: no such place"},
		{&work.Postponement{Delay: 90e9, WaitingFor: "the limit to reset"}, "waiting 1m30s for the limit to reset"},
	} {
		if got := test.err.Error(); got != test.want {
			t.Errorf("error reads %q, want %q", got, test.want)
		}
	}
}

// A handle names one task. Its key alone could name another one here.
func TestAHandleFromElsewhereIsRefused(t *testing.T) {
	for name, use := range map[string]func(context.Context, *work.Task, noteHandle) (noteResult, error){
		"hand off": func(_ context.Context, _ *work.Task, foreign noteHandle) (noteResult, error) {
			return work.HandOff(foreign, nil)
		},
		"bind": func(ctx context.Context, task *work.Task, foreign noteHandle) (noteResult, error) {
			return work.HandOff(work.Submit(ctx, task, "draft", worktest.Draft, &testingv1.DraftRequest{}, work.Bind("sources", foreign)))
		},
		"await": func(ctx context.Context, task *work.Task, foreign noteHandle) (noteResult, error) {
			_, err := work.Await(ctx, task, foreign)
			return noteResult{}, err
		},
	} {
		for _, foreign := range []string{"other", "other/look", "parent", "parent/look/look"} {
			t.Run(name+" "+foreign, func(t *testing.T) {
				simulate(t, func(t *testing.T, o *worktest.Office) {
					askLook(o, "other")
					parent := askStudy(o, "parent")
					o.Worker("w", echo(), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
						for _, key := range []string{"look", "other", "parent"} {
							if _, err := submitLook(ctx, task, key); err != nil {
								return noteResult{}, err
							}
						}
						return use(ctx, task, noteHandle{ID: foreign})
					})).Start()

					_, err := worktest.Await(o, parent)

					expectError(t, err, `"`+foreign+`" is not a child of "parent"`)
				})
			})
		}
	}
}

func TestARootTaskCannotUseTheValueOfAChild(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		_, err := work.Submit(t.Context(), o.Client(), "draft", worktest.Draft, &testingv1.DraftRequest{},
			work.Bind("sources", noteHandle{ID: "other/look"}))
		expectError(t, err, `submit draft: fill sources: "other/look" is not a child of ""`)
	})
}
