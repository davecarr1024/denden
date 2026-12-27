package tasktest

import (
	"slices"

	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/contract"
)

const (
	writing = "denden.testing.v1.WritingService."
	review  = writing + "Review"
)

// Work is something to submit: a contract and its input.
type Work struct {
	contract string
	input    proto.Message
	bindings []*taskv1.Binding
	limit    int64
}

// Look returns a Note, may read the network, and may be reused.
func Look(topic string) Work {
	return Work{contract: writing + "Look", input: &testingv1.LookRequest{Topic: topic}}
}

// Study returns a Note, and may read the network and spend money.
func Study(topic string) Work {
	return Work{contract: writing + "Study", input: &testingv1.StudyRequest{Topic: topic}}
}

// Draft returns a Note made from others, has no effects, and may be reused.
func Draft(style string) Work { return DraftOf(&testingv1.DraftRequest{Style: style}) }

// DraftOf is Draft with any input.
func DraftOf(r *testingv1.DraftRequest) Work { return Work{contract: writing + "Draft", input: r} }

// Review asks a person for a ReviewResponse.
func Review(text string) Work {
	return Work{contract: review, input: &testingv1.ReviewRequest{Note: Note(text)}}
}

// Any is work under any contract, which may not even exist.
func Any(contract string, input proto.Message) Work { return Work{contract: contract, input: input} }

// Fill adds the value of a sibling to a field of the input.
func (w Work) Fill(field, from string) Work {
	w.bindings = append(slices.Clone(w.bindings), &taskv1.Binding{Field: field, From: from})
	return w
}

// Cap sets the most that a root task and its descendants may spend.
func (w Work) Cap(microdollars int64) Work {
	w.limit = microdollars
	return w
}

// Request returns the request to submit this work, for a test that sends it
// itself.
func (w Work) Request(key string, owner *taskv1.Lease) *taskv1.SubmitRequest {
	wanted, _ := contract.Find(w.contract) // The rules report a missing one.
	return &taskv1.SubmitRequest{
		Owner: owner, Key: key, Contract: w.contract, ContractVersion: wanted.Version, Input: Pack(w.input),
		Bindings: w.bindings, CapMicrodollars: w.limit,
	}
}

// Note returns the value that most of these contracts promise.
func Note(text string) *testingv1.Note { return &testingv1.Note{Text: text} }

// Yes and No are what a person can answer.
var (
	Yes = &testingv1.ReviewResponse{Approved: true}
	No  = &testingv1.ReviewResponse{}
)
