// Package clusterwork is what workers do in the container tests. A test
// controls them from outside: an implementation that has to wait asks a person,
// and the test decides when to answer.
package clusterwork

import (
	"context"
	"strings"

	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/work"
)

// The contracts that the tests use. Study is what they ask for.
var (
	Study  = contract.Must[*testingv1.StudyRequest, *testingv1.Note]("denden.testing.v1.WritingService.Study")
	look   = contract.Must[*testingv1.LookRequest, *testingv1.Note]("denden.testing.v1.WritingService.Look")
	draft  = contract.Must[*testingv1.DraftRequest, *testingv1.Note]("denden.testing.v1.WritingService.Draft")
	Review = contract.Must[*testingv1.ReviewRequest, *testingv1.ReviewResponse]("denden.testing.v1.WritingService.Review")
)

// Gate is the key of the question that every Study asks before it finishes.
const Gate = "gate"

// Itself is the topic that makes Study return the name of its worker instead of
// handing off, so that a test can tell whose value was accepted.
const Itself = "itself"

// Implementations fulfil Study by submitting two tasks, waiting at the gate, and
// then handing off to the second. The value repeats the topic.
func Implementations() []work.Implementation {
	return []work.Implementation{
		work.Implement(Study, "gated", "v1", study),
		work.Implement(look, "echo", "v1", func(_ context.Context, _ *work.Task, in *testingv1.LookRequest) (work.Result[*testingv1.Note], error) {
			return work.Return(&testingv1.Note{Text: in.Topic})
		}),
		work.Implement(draft, "join", "v1", func(_ context.Context, _ *work.Task, in *testingv1.DraftRequest) (work.Result[*testingv1.Note], error) {
			var texts []string
			for _, source := range in.Sources {
				texts = append(texts, source.Text)
			}
			return work.Return(&testingv1.Note{Text: in.Style + " " + strings.Join(texts, ", ")})
		}),
	}
}

func study(ctx context.Context, t *work.Task, in *testingv1.StudyRequest) (work.Result[*testingv1.Note], error) {
	none := work.Result[*testingv1.Note]{}
	facts, err := work.Submit(ctx, t, "facts", look, &testingv1.LookRequest{Topic: in.Topic})
	if err != nil {
		return none, err
	}
	text, err := work.Submit(ctx, t, "text", draft, &testingv1.DraftRequest{Style: "about"}, work.Bind("sources", facts))
	if err != nil {
		return none, err
	}
	gate, err := work.Submit(ctx, t, Gate, Review, &testingv1.ReviewRequest{})
	if err != nil {
		return none, err
	}
	if _, err := work.Await(ctx, t, gate); err != nil {
		return none, err
	}
	if in.Topic == Itself {
		return work.Return(&testingv1.Note{Text: t.Worker()})
	}
	return work.HandOff(text, nil)
}
