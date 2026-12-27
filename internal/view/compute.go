package view

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/contract"
)

// Implementation is one way to fulfil a contract inside this process.
type Implementation[In, Out proto.Message] struct {
	Name    string
	Version string
	Run     func(context.Context, In) (Out, error)
}

// Answer is a value and the reason it was reused or computed.
type Answer[Out proto.Message] struct {
	Value  Out
	Reused bool
	Why    string
}

// Get returns the value of a contract for an input. It reuses a stored view if
// there is one, and otherwise runs the implementation and stores its value. An
// error after "store view" with the code Aborted means that a matching view was
// retired meanwhile; it is safe to try again.
func Get[In, Out proto.Message](ctx context.Context, views viewv1connect.ViewServiceClient,
	c contract.Contract[In, Out], by Implementation[In, Out], input In,
) (Answer[Out], error) {
	fail := func(action string, err error) (Answer[Out], error) {
		return Answer[Out]{}, fmt.Errorf("%s: %s: %w", c.Name, action, err)
	}
	if !input.ProtoReflect().IsValid() {
		return fail("encode input", errors.New("there is no input"))
	}
	if by.Name == "" || by.Version == "" {
		return fail("compute", errors.New("the implementation needs a name and a version"))
	}
	packedInput, err := anypb.New(input)
	if err != nil {
		return fail("encode input", err)
	}
	found, err := views.FindView(ctx, connect.NewRequest(&viewv1.FindViewRequest{
		Contract: c.Name, ContractVersion: c.Version, Input: packedInput,
	}))
	if err != nil {
		return fail("find view", err)
	}
	if v := found.Msg.View; v != nil {
		out, err := unpack[Out](v)
		if err != nil {
			return fail("decode view", err)
		}
		return Answer[Out]{Value: out, Reused: true, Why: fmt.Sprintf("view %d matches", v.Id)}, nil
	}
	why := explain(found.Msg)

	computed, err := by.Run(ctx, proto.CloneOf(input)) // The caller may use its input again.
	if err != nil {
		return fail("compute", err)
	}
	if !computed.ProtoReflect().IsValid() {
		return fail("compute", fmt.Errorf("implementation %s returned neither a value nor an error", by.Name))
	}
	packedOutput, err := anypb.New(computed)
	if err != nil {
		return fail("encode value", err)
	}
	if packedOutput, err = c.CheckOutput(packedInput, packedOutput); err != nil {
		return fail("check value", err)
	}
	if found.Msg.Finding == viewv1.Finding_FINDING_NOT_ALLOWED {
		return Answer[Out]{Value: computed, Why: why}, nil
	}
	stored, err := views.PutView(ctx, connect.NewRequest(&viewv1.PutViewRequest{
		Contract: c.Name, ContractVersion: c.Version, Input: packedInput, Value: packedOutput,
		RetiredView: found.Msg.Retirement.GetView(),
		Producer:    &viewv1.Producer{Implementation: by.Name, Version: by.Version},
	}))
	if err != nil {
		return fail("store view", err)
	}
	// Another caller may have stored a value first. Everyone uses that one.
	out, err := unpack[Out](stored.Msg.View)
	if err != nil {
		return fail("decode view", err)
	}
	if stored.Msg.Existed {
		return Answer[Out]{Value: out, Reused: true, Why: fmt.Sprintf("view %d was stored first", stored.Msg.View.Id)}, nil
	}
	return Answer[Out]{Value: out, Why: why}, nil
}

func explain(r *viewv1.FindViewResponse) string {
	switch r.Finding {
	case viewv1.Finding_FINDING_NEVER_STORED:
		return "no view matches"
	case viewv1.Finding_FINDING_RETIRED:
		return "the matching view was retired: " + r.Retirement.GetReason()
	default:
		return "the contract does not allow reuse"
	}
}

func unpack[Out proto.Message](v *viewv1.View) (Out, error) {
	var out Out
	message, err := v.Value.UnmarshalNew()
	if err != nil {
		return out, err
	}
	out, ok := message.(Out)
	if !ok {
		return out, fmt.Errorf("view %d holds %s, not %T", v.Id, v.Value.MessageName(), out)
	}
	return out, nil
}
